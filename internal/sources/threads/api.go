package threads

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
	// DefaultAPIVersion is the Threads Graph API version requests are pinned to.
	DefaultAPIVersion = "v1.0"
	// DefaultBaseURL is the Meta Threads Graph API host.
	DefaultBaseURL = "https://graph.threads.net"

	// maxPages bounds paginated /threads reads so a runaway cursor cannot
	// exhaust the account's hourly rate limit.
	maxPages = 10
)

// ErrTokenExpired is wrapped by every error caused by Meta rejecting the
// Threads access token (Graph error code 190).
var ErrTokenExpired = errors.New("access token expired or invalid")

// APIError is a structured error returned by the Threads Graph API.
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
	return fmt.Sprintf("threads rate limit exhausted until %s", e.Until.UTC().Format(time.RFC3339))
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
		return fmt.Errorf("threads: %s: %w: %s — refresh or regenerate the token (see docs/sources/threads.md)",
			g.RequestLabel, ErrTokenExpired, msg)
	case isRateLimitCode(g.Code):
		return rateLimitError{Until: now.UTC().Add(15 * time.Minute)}
	case isPermissionCode(g.Code):
		return &APIError{
			Code:    g.Code,
			Subcode: g.Subcode,
			Msg: fmt.Sprintf(
				"threads: %s: permission denied (code %d): %s; the token needs threads_basic and threads_manage_insights",
				g.RequestLabel, g.Code, msg,
			),
		}
	default:
		return &APIError{
			Code:    g.Code,
			Subcode: g.Subcode,
			Msg: fmt.Sprintf(
				"threads: %s: graph error %d/%d (HTTP %d): %s",
				g.RequestLabel, g.Code, g.Subcode, g.HTTPStatus, msg,
			),
		}
	}
}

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
// parameter for a particular post type / API version).
func isInvalidMetricError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == 100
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

// rootEndpoint builds an unversioned Threads Graph URL (used by OAuth utility
// endpoints such as /refresh_access_token).
func (c *client) rootEndpoint(path string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	q.Set("access_token", c.token)
	return strings.TrimRight(c.baseURL, "/") + "/" + strings.TrimLeft(path, "/") + "?" + q.Encode()
}

type refreshTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

// refreshAccessToken exchanges a valid long-lived Threads user token (at least
// 24 hours old, not yet expired) for a fresh ~60-day token via
// GET /refresh_access_token?grant_type=th_refresh_token.
func (c *client) refreshAccessToken(ctx context.Context) (string, int, error) {
	q := url.Values{
		"grant_type": {"th_refresh_token"},
	}
	var resp refreshTokenResponse
	if err := c.getJSON(ctx, "refresh token", c.rootEndpoint("refresh_access_token", q), &resp); err != nil {
		return "", 0, err
	}
	tok := strings.TrimSpace(resp.AccessToken)
	if tok == "" {
		return "", 0, errors.New("threads: refresh token returned an empty access_token")
	}
	return tok, resp.ExpiresIn, nil
}

// rebase rewrites a Graph paging.next URL onto our own BaseURL and token so a
// server-supplied link can never send our token to another host.
func (c *client) rebase(next string) (string, error) {
	u, err := url.Parse(next)
	if err != nil {
		return "", errors.New("threads: unparsable paging link")
	}
	q := u.Query()
	q.Set("access_token", c.token)
	return strings.TrimRight(c.baseURL, "/") + u.EscapedPath() + "?" + q.Encode(), nil
}

func (c *client) getJSON(ctx context.Context, label, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return c.redactErr(fmt.Errorf("threads: %s: build request: %w", label, err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "loot/0.1 (+https://github.com/nickhirras/loot)")

	resp, err := c.http.Do(req)
	if err != nil {
		return c.redactErr(fmt.Errorf("threads: %s: %w", label, err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return c.redactErr(fmt.Errorf("threads: %s: read body: %w", label, err))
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
		return c.redactErr(fmt.Errorf("threads: %s: HTTP %s: %s", label, resp.Status, snippet))
	}

	if err := json.Unmarshal(body, out); err != nil {
		return c.redactErr(fmt.Errorf("threads: %s: decode: %w", label, err))
	}
	return nil
}

// apiProfile is the response of GET /{threads-user-id}?fields=id,username,name.
type apiProfile struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

func (c *client) fetchProfile(ctx context.Context, accountID string) (apiProfile, error) {
	q := url.Values{
		"fields": {"id,username,name"},
	}
	var prof apiProfile
	if err := c.getJSON(ctx, "profile "+accountID, c.endpoint(url.PathEscape(accountID), q), &prof); err != nil {
		return apiProfile{}, err
	}
	if prof.ID == "" && prof.Username == "" {
		return apiProfile{}, fmt.Errorf("threads: account %s returned an empty profile", accountID)
	}
	return prof, nil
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

// fetchFollowers reads the account's current follower count from
// GET /{threads-user-id}/threads_insights?metric=followers_count.
// Meta exposes Threads follower count through user insights rather than on the
// basic profile node.
func (c *client) fetchFollowers(ctx context.Context, accountID string) (int, error) {
	q := url.Values{"metric": {"followers_count"}}
	var resp insightsResponse
	if err := c.getJSON(ctx, "user insights", c.endpoint(url.PathEscape(accountID)+"/threads_insights", q), &resp); err != nil {
		return 0, err
	}
	for _, entry := range resp.Data {
		if entry.Name != "followers_count" {
			continue
		}
		if entry.TotalValue != nil {
			return int(entry.TotalValue.Value), nil
		}
		if len(entry.Values) > 0 {
			return int(entry.Values[len(entry.Values)-1].Value), nil
		}
	}
	return 0, nil
}

// apiThread is one item of GET /{threads-user-id}/threads.
type apiThread struct {
	ID          string `json:"id"`
	Text        string `json:"text"`
	MediaType   string `json:"media_type"`
	Permalink   string `json:"permalink"`
	Timestamp   string `json:"timestamp"`
	Username    string `json:"username"`
	IsQuotePost bool   `json:"is_quote_post"`
}

type threadsPage struct {
	Data   []apiThread `json:"data"`
	Paging struct {
		Next string `json:"next"`
	} `json:"paging"`
}

// fetchRecentThreads reads the account's recent Threads posts (newest first),
// skipping pure repost facades (REPOST_FACADE) and keeping posts published on
// or after `since` up to `maxPosts`.
func (c *client) fetchRecentThreads(ctx context.Context, accountID string, since time.Time, maxPosts int) ([]apiThread, error) {
	if maxPosts < 1 {
		maxPosts = 1
	}
	if maxPosts > 100 {
		maxPosts = 100
	}
	q := url.Values{
		"fields": {"id,text,media_type,permalink,timestamp,username,is_quote_post"},
		"limit":  {strconv.Itoa(maxPosts)},
	}
	next := c.endpoint(url.PathEscape(accountID)+"/threads", q)

	var out []apiThread
	for page := 0; next != "" && page < maxPages; page++ {
		var p threadsPage
		if err := c.getJSON(ctx, "threads", next, &p); err != nil {
			return out, err
		}
		stopEarly := false
		for _, item := range p.Data {
			ts := parseTimestamp(item.Timestamp)
			if !since.IsZero() && !ts.IsZero() && ts.Before(since) {
				stopEarly = true
				break
			}
			// REPOST_FACADE items are plain reposts of someone else's post;
			// Meta returns empty insights for them and they are not the
			// author's own posts.
			if strings.EqualFold(item.MediaType, "REPOST_FACADE") {
				continue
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

type postInsights struct {
	Views   int
	Likes   int
	Replies int
	Reposts int
	Quotes  int
	Shares  int
}

// insightMetricFallbacks starts with the full Threads media insights set and
// steps down if Meta rejects `shares` or `views` (code 100) for a given post.
var insightMetricFallbacks = []string{
	"views,likes,replies,reposts,quotes,shares",
	"views,likes,replies,reposts,quotes",
	"likes,replies,reposts,quotes",
}

func (c *client) fetchPostInsights(ctx context.Context, mediaID string) (postInsights, error) {
	var lastErr error
	for _, metrics := range insightMetricFallbacks {
		ins, err := c.fetchPostInsightsMetrics(ctx, mediaID, metrics)
		if err == nil {
			return ins, nil
		}
		if isInvalidMetricError(err) {
			lastErr = err
			continue
		}
		return postInsights{}, err
	}
	return postInsights{}, lastErr
}

func (c *client) fetchPostInsightsMetrics(ctx context.Context, mediaID, metrics string) (postInsights, error) {
	q := url.Values{"metric": {metrics}}
	var resp insightsResponse
	if err := c.getJSON(ctx, "post insights", c.endpoint(url.PathEscape(mediaID)+"/insights", q), &resp); err != nil {
		return postInsights{}, err
	}
	var out postInsights
	for _, entry := range resp.Data {
		var v int
		switch {
		case entry.TotalValue != nil:
			v = int(entry.TotalValue.Value)
		case len(entry.Values) > 0:
			v = int(entry.Values[0].Value)
		}
		switch entry.Name {
		case "views":
			out.Views = v
		case "likes":
			out.Likes = v
		case "replies":
			out.Replies = v
		case "reposts":
			out.Reposts = v
		case "quotes":
			out.Quotes = v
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
