package instagram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultAPIVersion is the Graph API version requests are pinned to,
	// matching internal/sources/metaads.
	DefaultAPIVersion = "v27.0"
	// DefaultGraphBaseURL is the Meta Graph API host used with Facebook Login
	// and Business System User tokens (recommended for self-hosted servers).
	DefaultGraphBaseURL = "https://graph.facebook.com"
	// DefaultInstagramBaseURL is the Instagram Platform host used with
	// Instagram Login tokens (tokens beginning with "IG").
	DefaultInstagramBaseURL = "https://graph.instagram.com"

	// maxPages bounds paginated /media reads so a runaway cursor cannot exhaust
	// the account's hourly rate limit.
	maxPages = 10
)

// ErrTokenExpired is wrapped by every error caused by Meta rejecting the
// access token (Graph error code 190).
var ErrTokenExpired = errors.New("access token expired or invalid")

// APIError is a structured error returned by the Meta / Instagram Graph API.
type APIError struct {
	Code    int
	Subcode int
	Msg     string
}

func (e *APIError) Error() string { return e.Msg }

type rateLimitError struct {
	Until time.Time
}

func (e rateLimitError) Error() string {
	return fmt.Sprintf("instagram rate limit exhausted until %s", e.Until.UTC().Format(time.RFC3339))
}

type graphError struct {
	Message      string `json:"message"`
	Type         string `json:"type"`
	Code         int    `json:"code"`
	Subcode      int    `json:"error_subcode"`
	UserMessage  string `json:"error_user_msg"`
	HTTPStatus   int    `json:"-"`
	RequestLabel string `json:"-"`
}

func (g graphError) toError(now time.Time) error {
	msg := g.Message
	if g.UserMessage != "" && g.UserMessage != g.Message {
		msg += " (" + g.UserMessage + ")"
	}
	switch {
	case g.Code == 190:
		return fmt.Errorf("instagram: %s: %w: %s — refresh or regenerate the token (see docs/sources/instagram.md)",
			g.RequestLabel, ErrTokenExpired, msg)
	case isRateLimitCode(g.Code):
		return rateLimitError{Until: now.UTC().Add(15 * time.Minute)}
	case isPermissionCode(g.Code):
		return &APIError{
			Code:    g.Code,
			Subcode: g.Subcode,
			Msg: fmt.Sprintf(
				"instagram: %s: permission denied (code %d): %s; the token needs instagram_basic and instagram_manage_insights (or instagram_business_basic / instagram_business_manage_insights)",
				g.RequestLabel, g.Code, msg,
			),
		}
	default:
		return &APIError{
			Code:    g.Code,
			Subcode: g.Subcode,
			Msg: fmt.Sprintf(
				"instagram: %s: graph error %d/%d (HTTP %d): %s",
				g.RequestLabel, g.Code, g.Subcode, g.HTTPStatus, msg,
			),
		}
	}
}

// isRateLimitCode reports whether code is one of Graph's throttling codes:
// 4/17 (app and user call limits), 32 (page), 613 (custom limits), and
// 80000-80014 (business-use-case limits).
func isRateLimitCode(code int) bool {
	return code == 4 || code == 17 || code == 32 || code == 613 || (code >= 80000 && code <= 80014)
}

func isPermissionCode(code int) bool {
	return code == 10 || (code >= 200 && code < 300)
}

func isPermissionError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && isPermissionCode(apiErr.Code)
}

// isInvalidMetricError reports Graph error code 100 (unsupported metric or
// parameter for a particular media type / API version).
func isInvalidMetricError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == 100
}

// isPreBusinessConversionError reports Meta's OAuthException subcode 2108006,
// returned when querying insights on media posted before the account switched
// to a Professional (Business/Creator) account.
func isPreBusinessConversionError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Subcode == 2108006
}

var tokenParam = regexp.MustCompile(`(?i)(access_token=)[^&\s"']*`)

type redactedError struct {
	msg string
	err error
}

func (e redactedError) Error() string { return e.msg }
func (e redactedError) Unwrap() error { return e.err }

type client struct {
	baseURL    string
	apiVersion string
	token      string
	http       *http.Client
	now        func() time.Time
}

func (c *client) redact(text string) string {
	text = tokenParam.ReplaceAllString(text, "${1}REDACTED")
	if c.token != "" {
		text = strings.ReplaceAll(text, c.token, "REDACTED")
		if esc := url.QueryEscape(c.token); esc != c.token {
			text = strings.ReplaceAll(text, esc, "REDACTED")
		}
	}
	return text
}

func (c *client) redactErr(err error) error {
	if err == nil {
		return nil
	}
	clean := c.redact(err.Error())
	if clean == err.Error() {
		return err
	}
	return redactedError{msg: clean, err: err}
}

func (c *client) endpoint(path string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	q.Set("access_token", c.token)
	return strings.TrimRight(c.baseURL, "/") + "/" + c.apiVersion + "/" + strings.TrimLeft(path, "/") + "?" + q.Encode()
}

// rebase rewrites a Graph paging.next URL onto our own BaseURL and token so a
// server-supplied link can never send our token to another host.
func (c *client) rebase(next string) (string, error) {
	u, err := url.Parse(next)
	if err != nil {
		return "", errors.New("instagram: unparsable paging link")
	}
	q := u.Query()
	q.Set("access_token", c.token)
	return strings.TrimRight(c.baseURL, "/") + u.EscapedPath() + "?" + q.Encode(), nil
}

func (c *client) getJSON(ctx context.Context, label, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return c.redactErr(fmt.Errorf("instagram: %s: build request: %w", label, err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "loot/0.1 (+https://github.com/nickhirras/loot)")

	resp, err := c.http.Do(req)
	if err != nil {
		return c.redactErr(fmt.Errorf("instagram: %s: %w", label, err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return c.redactErr(fmt.Errorf("instagram: %s: read body: %w", label, err))
	}

	now := c.now().UTC()
	if resp.StatusCode == http.StatusTooManyRequests {
		until := now.Add(15 * time.Minute)
		if raw := strings.TrimSpace(resp.Header.Get("Retry-After")); raw != "" {
			if sec, err := strconv.ParseInt(raw, 10, 64); err == nil && sec > 0 {
				until = now.Add(time.Duration(sec) * time.Second)
			}
		}
		return rateLimitError{Until: until}
	}

	var envelope struct {
		Error *graphError `json:"error"`
	}
	if json.Unmarshal(body, &envelope) == nil && envelope.Error != nil && (envelope.Error.Message != "" || envelope.Error.Code != 0) {
		envelope.Error.HTTPStatus = resp.StatusCode
		envelope.Error.RequestLabel = label
		return c.redactErr(envelope.Error.toError(now))
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := bytes.TrimSpace(body)
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return c.redactErr(fmt.Errorf("instagram: %s: HTTP %s: %s", label, resp.Status, snippet))
	}

	if err := json.Unmarshal(body, out); err != nil {
		return c.redactErr(fmt.Errorf("instagram: %s: decode: %w", label, err))
	}
	return nil
}

// apiAccount is the response of GET /{ig-user-id}?fields=...
type apiAccount struct {
	ID             string `json:"id"`
	UserID         string `json:"user_id"`
	Username       string `json:"username"`
	Name           string `json:"name"`
	FollowersCount int    `json:"followers_count"`
	FollowsCount   int    `json:"follows_count"`
	MediaCount     int    `json:"media_count"`
}

func (c *client) fetchAccount(ctx context.Context, accountID string) (apiAccount, error) {
	q := url.Values{
		"fields": {"id,username,name,followers_count,follows_count,media_count"},
	}
	var acct apiAccount
	if err := c.getJSON(ctx, "account "+accountID, c.endpoint(url.PathEscape(accountID), q), &acct); err != nil {
		return apiAccount{}, err
	}
	if acct.ID == "" && acct.Username == "" {
		return apiAccount{}, fmt.Errorf("instagram: account %s returned an empty profile", accountID)
	}
	return acct, nil
}

// apiMedia is one item of GET /{ig-user-id}/media.
type apiMedia struct {
	ID               string `json:"id"`
	Caption          string `json:"caption"`
	MediaType        string `json:"media_type"`
	MediaProductType string `json:"media_product_type"`
	Permalink        string `json:"permalink"`
	Timestamp        string `json:"timestamp"`
	LikeCount        int    `json:"like_count"`
	CommentsCount    int    `json:"comments_count"`
}

type mediaPage struct {
	Data   []apiMedia `json:"data"`
	Paging struct {
		Next string `json:"next"`
	} `json:"paging"`
}

// fetchRecentMedia reads the account's recent posts (newest first), keeping
// items published on or after `since` up to `maxPosts`.
func (c *client) fetchRecentMedia(ctx context.Context, accountID string, since time.Time, maxPosts int) ([]apiMedia, error) {
	if maxPosts < 1 {
		maxPosts = 1
	}
	if maxPosts > 100 {
		maxPosts = 100
	}
	q := url.Values{
		"fields": {"id,caption,media_type,media_product_type,permalink,timestamp,like_count,comments_count"},
		"limit":  {strconv.Itoa(maxPosts)},
	}
	next := c.endpoint(url.PathEscape(accountID)+"/media", q)

	var out []apiMedia
	for page := 0; next != "" && page < maxPages; page++ {
		var p mediaPage
		if err := c.getJSON(ctx, "media", next, &p); err != nil {
			return out, err
		}
		stopEarly := false
		for _, item := range p.Data {
			ts := parseTimestamp(item.Timestamp)
			if !since.IsZero() && !ts.IsZero() && ts.Before(since) {
				stopEarly = true
				break
			}
			out = append(out, item)
			if len(out) >= maxPosts {
				stopEarly = true
				break
			}
		}
		if stopEarly || p.Paging.Next == "" {
			break
		}
		var err error
		next, err = c.rebase(p.Paging.Next)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

type mediaInsights struct {
	Views       int
	Impressions int
	Reach       int
	Saved       int
	Shares      int
}

// flexInt decodes a JSON integer, float, or numeric string into an int.
type flexInt int

func (n *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" || s == `""` {
		return nil
	}
	s = strings.Trim(s, `"`)
	if i, err := strconv.Atoi(s); err == nil {
		*n = flexInt(i)
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("not a number: %q", s)
	}
	*n = flexInt(int(f + 0.5))
	return nil
}

type insightsResponse struct {
	Data []struct {
		Name   string `json:"name"`
		Values []struct {
			Value flexInt `json:"value"`
		} `json:"values"`
		TotalValue *struct {
			Value flexInt `json:"value"`
		} `json:"total_value"`
	} `json:"data"`
}

// insightMetricFallbacks orders the media insight metric bundles from modern
// Graph API v22+ (`views`, `saved`, `shares`, `reach`) down to smaller / older
// subsets when a media type or older pinned API version rejects a metric with
// Graph error code 100.
var insightMetricFallbacks = []string{
	"views,saved,shares,reach",
	"views,saved,reach",
	"impressions,saved,reach",
	"reach,saved",
}

func (c *client) fetchMediaInsights(ctx context.Context, mediaID string) (mediaInsights, error) {
	var lastErr error
	for _, metrics := range insightMetricFallbacks {
		ins, err := c.fetchMediaInsightsMetrics(ctx, mediaID, metrics)
		if err == nil {
			return ins, nil
		}
		if isPreBusinessConversionError(err) {
			return mediaInsights{}, nil
		}
		if isInvalidMetricError(err) {
			lastErr = err
			continue
		}
		return mediaInsights{}, err
	}
	return mediaInsights{}, lastErr
}

func (c *client) fetchMediaInsightsMetrics(ctx context.Context, mediaID, metrics string) (mediaInsights, error) {
	q := url.Values{"metric": {metrics}}
	var resp insightsResponse
	if err := c.getJSON(ctx, "media insights", c.endpoint(url.PathEscape(mediaID)+"/insights", q), &resp); err != nil {
		return mediaInsights{}, err
	}
	var out mediaInsights
	for _, entry := range resp.Data {
		var v int
		switch {
		case len(entry.Values) > 0:
			v = int(entry.Values[0].Value)
		case entry.TotalValue != nil:
			v = int(entry.TotalValue.Value)
		}
		switch entry.Name {
		case "views":
			out.Views = v
		case "impressions":
			out.Impressions = v
		case "reach":
			out.Reach = v
		case "saved":
			out.Saved = v
		case "shares":
			out.Shares = v
		}
	}
	return out, nil
}

// parseTimestamp parses Meta's ISO 8601 timestamps ("2026-12-09T14:00:00+0000"
// as well as RFC 3339).
func parseTimestamp(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		"2006-01-02T15:04:05-0700",
		time.RFC3339,
		time.RFC3339Nano,
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
