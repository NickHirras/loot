package tiktok

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the TikTok Display API v2 host.
	DefaultBaseURL = "https://open.tiktokapis.com"

	// maxVideosPerPage is TikTok /v2/video/list/'s hard per-request cap.
	maxVideosPerPage = 20
	// maxPages bounds paginated /v2/video/list/ reads so a runaway cursor
	// cannot exhaust the account's rate limit.
	maxPages = 10
)

// ErrTokenExpired is wrapped when TikTok rejects an access or refresh token
// (HTTP 401, error.code "access_token_invalid", or OAuth "invalid_grant").
var ErrTokenExpired = errors.New("access or refresh token expired or invalid")

// APIError is a structured error returned by the TikTok Display API v2.
type APIError struct {
	Code       string
	HTTPStatus int
	LogID      string
	Msg        string
}

func (e *APIError) Error() string { return e.Msg }

type rateLimitError struct {
	Until time.Time
}

func (e rateLimitError) Error() string {
	return fmt.Sprintf("tiktok rate limit exhausted until %s", e.Until.UTC().Format(time.RFC3339))
}

func isTokenExpiredCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "access_token_invalid", "invalid_grant", "invalid_token":
		return true
	}
	return false
}

func isScopeError(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch strings.ToLower(apiErr.Code) {
	case "scope_not_authorized", "scope_permission_missed":
		return true
	}
	return false
}

func isInvalidParamsError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && strings.EqualFold(apiErr.Code, "invalid_params")
}

func isRateLimitCode(code string) bool {
	return strings.EqualFold(strings.TrimSpace(code), "rate_limit_exceeded")
}

type redactedError struct {
	msg string
	err error
}

func (e redactedError) Error() string { return e.msg }
func (e redactedError) Unwrap() error { return e.err }

type client struct {
	baseURL string
	http    *http.Client
	now     func() time.Time
}

func (c *client) redact(text string, secrets ...string) string {
	for _, s := range secrets {
		if s == "" {
			continue
		}
		text = strings.ReplaceAll(text, s, "REDACTED")
		if esc := url.QueryEscape(s); esc != s {
			text = strings.ReplaceAll(text, esc, "REDACTED")
		}
	}
	return text
}

func (c *client) redactErr(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	clean := c.redact(err.Error(), secrets...)
	if clean == err.Error() {
		return err
	}
	return redactedError{msg: clean, err: err}
}

type apiErrorObj struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	LogID   string `json:"log_id"`
}

func (c *client) apiErr(label string, status int, e apiErrorObj, now time.Time) error {
	code := strings.TrimSpace(e.Code)
	msg := strings.TrimSpace(e.Message)
	switch {
	case isRateLimitCode(code):
		return rateLimitError{Until: now.Add(15 * time.Minute)}
	case status == http.StatusUnauthorized || isTokenExpiredCode(code):
		return fmt.Errorf("tiktok: %s: %w (%s): %s — re-authorize or check refresh token (see docs/sources/tiktok.md)",
			label, ErrTokenExpired, code, msg)
	default:
		return &APIError{
			Code:       code,
			HTTPStatus: status,
			LogID:      e.LogID,
			Msg:        fmt.Sprintf("tiktok: %s: api error %q (HTTP %d): %s", label, code, status, msg),
		}
	}
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	ExpiresIn        int    `json:"expires_in"`
	OpenID           string `json:"open_id"`
	RefreshExpiresIn int    `json:"refresh_expires_in"`
	RefreshToken     string `json:"refresh_token"`
	Scope            string `json:"scope"`
	TokenType        string `json:"token_type"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
	LogID            string `json:"log_id"`
}

// refreshAccessToken exchanges a refresh token for a fresh access token (and
// TikTok's newly rotated refresh token) via POST /v2/oauth/token/.
func (c *client) refreshAccessToken(ctx context.Context, clientKey, clientSecret, refreshToken string) (tokenResponse, error) {
	form := url.Values{
		"client_key":    {clientKey},
		"client_secret": {clientSecret},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	}
	rawURL := strings.TrimRight(c.baseURL, "/") + "/v2/oauth/token/"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, c.redactErr(fmt.Errorf("tiktok: oauth refresh: build request: %w", err), clientSecret, refreshToken)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "loot/0.1 (+https://github.com/nickhirras/loot)")

	resp, err := c.http.Do(req)
	if err != nil {
		return tokenResponse{}, c.redactErr(fmt.Errorf("tiktok: oauth refresh: %w", err), clientSecret, refreshToken)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return tokenResponse{}, c.redactErr(fmt.Errorf("tiktok: oauth refresh: read body: %w", err), clientSecret, refreshToken)
	}

	now := c.now().UTC()
	if resp.StatusCode == http.StatusTooManyRequests {
		return tokenResponse{}, rateLimitError{Until: retryAfter(resp, now)}
	}

	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		snippet := bytes.TrimSpace(body)
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return tokenResponse{}, c.redactErr(fmt.Errorf("tiktok: oauth refresh: HTTP %s: %s", resp.Status, snippet), clientSecret, refreshToken)
	}
	if tr.Error != "" {
		return tokenResponse{}, c.redactErr(
			c.apiErr("oauth refresh", resp.StatusCode, apiErrorObj{
				Code:    tr.Error,
				Message: tr.ErrorDescription,
				LogID:   tr.LogID,
			}, now),
			clientSecret, refreshToken, tr.AccessToken, tr.RefreshToken,
		)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := bytes.TrimSpace(body)
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return tokenResponse{}, c.redactErr(fmt.Errorf("tiktok: oauth refresh: HTTP %s: %s", resp.Status, snippet), clientSecret, refreshToken)
	}
	if strings.TrimSpace(tr.AccessToken) == "" {
		return tokenResponse{}, errors.New("tiktok: oauth refresh returned an empty access_token")
	}
	return tr, nil
}

func (c *client) doJSON(ctx context.Context, label, method, rawURL, accessToken string, reqBody any, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("tiktok: %s: encode request: %w", label, err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return c.redactErr(fmt.Errorf("tiktok: %s: build request: %w", label, err), accessToken)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "loot/0.1 (+https://github.com/nickhirras/loot)")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return c.redactErr(fmt.Errorf("tiktok: %s: %w", label, err), accessToken)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return c.redactErr(fmt.Errorf("tiktok: %s: read body: %w", label, err), accessToken)
	}

	now := c.now().UTC()
	if resp.StatusCode == http.StatusTooManyRequests {
		return rateLimitError{Until: retryAfter(resp, now)}
	}

	var envelope struct {
		Error *apiErrorObj `json:"error"`
	}
	if json.Unmarshal(body, &envelope) == nil && envelope.Error != nil {
		code := strings.TrimSpace(envelope.Error.Code)
		if code != "" && !strings.EqualFold(code, "ok") {
			return c.redactErr(c.apiErr(label, resp.StatusCode, *envelope.Error, now), accessToken)
		}
	}

	if resp.StatusCode == http.StatusUnauthorized {
		return c.redactErr(c.apiErr(label, resp.StatusCode, apiErrorObj{
			Code:    "access_token_invalid",
			Message: "unauthorized",
		}, now), accessToken)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := bytes.TrimSpace(body)
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return c.redactErr(fmt.Errorf("tiktok: %s: HTTP %s: %s", label, resp.Status, snippet), accessToken)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return c.redactErr(fmt.Errorf("tiktok: %s: decode: %w", label, err), accessToken)
	}
	return nil
}

func retryAfter(resp *http.Response, now time.Time) time.Time {
	until := now.Add(15 * time.Minute)
	if raw := strings.TrimSpace(resp.Header.Get("Retry-After")); raw != "" {
		if sec, err := strconv.ParseInt(raw, 10, 64); err == nil && sec > 0 {
			until = now.Add(time.Duration(sec) * time.Second)
		}
	}
	return until
}

// apiUser is the `data.user` object returned by GET /v2/user/info/.
type apiUser struct {
	OpenID          string `json:"open_id"`
	UnionID         string `json:"union_id"`
	DisplayName     string `json:"display_name"`
	Username        string `json:"username"`
	ProfileDeepLink string `json:"profile_deep_link"`
	FollowerCount   int    `json:"follower_count"`
	FollowingCount  int    `json:"following_count"`
	LikesCount      int    `json:"likes_count"`
	VideoCount      int    `json:"video_count"`
}

// userInfoFieldFallbacks tries the richest field set first (basic + profile +
// stats) and steps down if the user granted a partial scope subset.
var userInfoFieldFallbacks = []string{
	"open_id,display_name,username,profile_deep_link,follower_count,following_count,likes_count,video_count",
	"open_id,display_name,username,follower_count,following_count,video_count",
	"open_id,display_name,follower_count,following_count,video_count",
	"open_id,display_name,username",
}

func (c *client) fetchUserInfo(ctx context.Context, accessToken string) (apiUser, error) {
	var lastErr error
	for _, fields := range userInfoFieldFallbacks {
		u, err := c.fetchUserInfoFields(ctx, accessToken, fields)
		if err == nil {
			return u, nil
		}
		if isScopeError(err) || isInvalidParamsError(err) {
			lastErr = err
			continue
		}
		return apiUser{}, err
	}
	return apiUser{}, lastErr
}

func (c *client) fetchUserInfoFields(ctx context.Context, accessToken, fields string) (apiUser, error) {
	q := url.Values{"fields": {fields}}
	rawURL := strings.TrimRight(c.baseURL, "/") + "/v2/user/info/?" + q.Encode()
	var resp struct {
		Data struct {
			User apiUser `json:"user"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, "user info", http.MethodGet, rawURL, accessToken, nil, &resp); err != nil {
		return apiUser{}, err
	}
	u := resp.Data.User
	if u.OpenID == "" && u.Username == "" && u.DisplayName == "" {
		return apiUser{}, errors.New("tiktok: user info returned an empty profile")
	}
	return u, nil
}

// apiVideo is one item in `data.videos` from POST /v2/video/list/.
type apiVideo struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	VideoDescription string `json:"video_description"`
	CreateTime       int64  `json:"create_time"`
	ShareURL         string `json:"share_url"`
	ViewCount        int    `json:"view_count"`
	LikeCount        int    `json:"like_count"`
	CommentCount     int    `json:"comment_count"`
	ShareCount       int    `json:"share_count"`
}

// fetchRecentVideos paginates POST /v2/video/list/ (newest first), keeping
// videos published on or after `since` up to `maxPosts`.
func (c *client) fetchRecentVideos(ctx context.Context, accessToken string, since time.Time, maxPosts int) ([]apiVideo, error) {
	if maxPosts < 1 {
		maxPosts = 1
	}
	if maxPosts > 100 {
		maxPosts = 100
	}
	q := url.Values{
		"fields": {"id,title,video_description,create_time,share_url,view_count,like_count,comment_count,share_count"},
	}
	rawURL := strings.TrimRight(c.baseURL, "/") + "/v2/video/list/?" + q.Encode()

	var out []apiVideo
	var cursor int64
	for page := 0; page < maxPages; page++ {
		want := maxPosts - len(out)
		if want <= 0 {
			break
		}
		if want > maxVideosPerPage {
			want = maxVideosPerPage
		}
		reqBody := map[string]any{"max_count": want}
		if page > 0 && cursor > 0 {
			reqBody["cursor"] = cursor
		}

		var resp struct {
			Data struct {
				Videos  []apiVideo `json:"videos"`
				Cursor  int64      `json:"cursor"`
				HasMore bool       `json:"has_more"`
			} `json:"data"`
		}
		if err := c.doJSON(ctx, "video list", http.MethodPost, rawURL, accessToken, reqBody, &resp); err != nil {
			return out, err
		}

		stopEarly := false
		for _, v := range resp.Data.Videos {
			if v.ID == "" {
				continue
			}
			pub := videoTime(v.CreateTime)
			if !since.IsZero() && !pub.IsZero() && pub.Before(since) {
				stopEarly = true
				break
			}
			out = append(out, v)
			if len(out) >= maxPosts {
				stopEarly = true
				break
			}
		}
		if stopEarly || !resp.Data.HasMore || resp.Data.Cursor == 0 || resp.Data.Cursor == cursor {
			break
		}
		cursor = resp.Data.Cursor
	}
	return out, nil
}

func videoTime(unixSec int64) time.Time {
	if unixSec <= 0 {
		return time.Time{}
	}
	return time.Unix(unixSec, 0).UTC()
}
