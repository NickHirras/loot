package facebook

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
	// matching internal/sources/metaads and internal/sources/instagram.
	DefaultAPIVersion = "v27.0"
	// DefaultBaseURL is the Meta Graph API host.
	DefaultBaseURL = "https://graph.facebook.com"

	// maxPages bounds paginated /published_posts reads.
	maxPages = 10
)

// ErrTokenExpired is wrapped by every error caused by Meta rejecting the
// access token (Graph error code 190).
var ErrTokenExpired = errors.New("access token expired or invalid")

// APIError is a structured error returned by the Meta Graph API.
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
	return fmt.Sprintf("facebook rate limit exhausted until %s", e.Until.UTC().Format(time.RFC3339))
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
		return fmt.Errorf("facebook: %s: %w: %s — refresh or regenerate the token (see docs/sources/facebook.md)",
			g.RequestLabel, ErrTokenExpired, msg)
	case isRateLimitCode(g.Code):
		return rateLimitError{Until: now.UTC().Add(15 * time.Minute)}
	case isPermissionCode(g.Code):
		return &APIError{
			Code:    g.Code,
			Subcode: g.Subcode,
			Msg: fmt.Sprintf(
				"facebook: %s: permission denied (code %d): %s; the token needs pages_read_engagement, read_insights, and pages_show_list (or a Page Access Token)",
				g.RequestLabel, g.Code, msg,
			),
		}
	default:
		return &APIError{
			Code:    g.Code,
			Subcode: g.Subcode,
			Msg: fmt.Sprintf(
				"facebook: %s: graph error %d/%d (HTTP %d): %s",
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

func (c *client) redact(text string, extraTokens ...string) string {
	text = tokenParam.ReplaceAllString(text, "${1}REDACTED")
	scrub := func(tok string) {
		if tok == "" {
			return
		}
		text = strings.ReplaceAll(text, tok, "REDACTED")
		if esc := url.QueryEscape(tok); esc != tok {
			text = strings.ReplaceAll(text, esc, "REDACTED")
		}
	}
	scrub(c.token)
	for _, tok := range extraTokens {
		scrub(tok)
	}
	return text
}

func (c *client) redactErr(err error, extraTokens ...string) error {
	if err == nil {
		return nil
	}
	clean := c.redact(err.Error(), extraTokens...)
	if clean == err.Error() {
		return err
	}
	return redactedError{msg: clean, err: err}
}

func (c *client) endpoint(path, token string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	if token == "" {
		token = c.token
	}
	q.Set("access_token", token)
	return strings.TrimRight(c.baseURL, "/") + "/" + c.apiVersion + "/" + strings.TrimLeft(path, "/") + "?" + q.Encode()
}

func (c *client) rebase(next, token string) (string, error) {
	u, err := url.Parse(next)
	if err != nil {
		return "", errors.New("facebook: unparsable paging link")
	}
	if token == "" {
		token = c.token
	}
	q := u.Query()
	q.Set("access_token", token)
	return strings.TrimRight(c.baseURL, "/") + u.EscapedPath() + "?" + q.Encode(), nil
}

func (c *client) getJSON(ctx context.Context, label, rawURL, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return c.redactErr(fmt.Errorf("facebook: %s: build request: %w", label, err), token)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "loot/0.1 (+https://github.com/nickhirras/loot)")

	resp, err := c.http.Do(req)
	if err != nil {
		return c.redactErr(fmt.Errorf("facebook: %s: %w", label, err), token)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return c.redactErr(fmt.Errorf("facebook: %s: read body: %w", label, err), token)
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
		return c.redactErr(envelope.Error.toError(now), token)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := bytes.TrimSpace(body)
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return c.redactErr(fmt.Errorf("facebook: %s: HTTP %s: %s", label, resp.Status, snippet), token)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return c.redactErr(fmt.Errorf("facebook: %s: decode: %w", label, err), token)
	}
	return nil
}

// fetchPageTokens asks GET /me/accounts for per-Page Access Tokens. When the
// configured token is a System User or User Access Token, Meta requires the
// Page Access Token for /published_posts and /{post_id}/insights. When the
// caller already supplied a Page Access Token directly, /me/accounts fails and
// callers fall back to using c.token directly.
func (c *client) fetchPageTokens(ctx context.Context) map[string]string {
	q := url.Values{
		"fields": {"id,access_token"},
		"limit":  {"100"},
	}
	var resp struct {
		Data []struct {
			ID          string `json:"id"`
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := c.getJSON(ctx, "page tokens", c.endpoint("me/accounts", c.token, q), c.token, &resp); err != nil {
		return nil
	}
	out := make(map[string]string, len(resp.Data))
	for _, entry := range resp.Data {
		if entry.ID != "" && entry.AccessToken != "" {
			out[entry.ID] = entry.AccessToken
		}
	}
	return out
}

// apiPage is the response of GET /{page-id}?fields=...
type apiPage struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Username       string `json:"username"`
	Link           string `json:"link"`
	FollowersCount int    `json:"followers_count"`
	FanCount       int    `json:"fan_count"`
}

func (c *client) fetchPage(ctx context.Context, pageID, token string) (apiPage, error) {
	q := url.Values{
		"fields": {"id,name,username,link,followers_count,fan_count"},
	}
	var p apiPage
	if err := c.getJSON(ctx, "page "+pageID, c.endpoint(url.PathEscape(pageID), token, q), token, &p); err != nil {
		return apiPage{}, err
	}
	if p.ID == "" && p.Name == "" {
		return apiPage{}, fmt.Errorf("facebook: page %s returned an empty profile", pageID)
	}
	return p, nil
}

// apiPost is one item of GET /{page-id}/published_posts.
// Note: we deliberately omit reactions/comments field expansion here because
// Meta gates those edges behind `pages_read_user_content`; instead we read
// reactions, comments, shares, and views together from /{post-id}/insights
// using `read_insights`.
type apiPost struct {
	ID           string `json:"id"`
	Message      string `json:"message"`
	Story        string `json:"story"`
	PermalinkURL string `json:"permalink_url"`
	CreatedTime  string `json:"created_time"`
	Shares       *struct {
		Count int `json:"count"`
	} `json:"shares"`
}

type postsPage struct {
	Data   []apiPost `json:"data"`
	Paging struct {
		Next string `json:"next"`
	} `json:"paging"`
}

// fetchRecentPosts reads the Page's recent published posts (newest first),
// keeping items created on or after `since` up to `maxPosts`.
func (c *client) fetchRecentPosts(ctx context.Context, pageID, token string, since time.Time, maxPosts int) ([]apiPost, error) {
	if maxPosts < 1 {
		maxPosts = 1
	}
	if maxPosts > 100 {
		maxPosts = 100
	}
	q := url.Values{
		"fields": {"id,message,story,permalink_url,created_time,shares"},
		"limit":  {strconv.Itoa(maxPosts)},
	}
	next := c.endpoint(url.PathEscape(pageID)+"/published_posts", token, q)

	var out []apiPost
	for page := 0; next != "" && page < maxPages; page++ {
		var p postsPage
		if err := c.getJSON(ctx, "published posts", next, token, &p); err != nil {
			return out, err
		}
		stopEarly := false
		for _, item := range p.Data {
			ts := parseTimestamp(item.CreatedTime)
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
		next, err = c.rebase(p.Paging.Next, token)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

type postInsights struct {
	Views     int
	Reactions int
	Comments  int
	Shares    int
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
			Value json.RawMessage `json:"value"`
		} `json:"values"`
	} `json:"data"`
}

// postInsightFallbacks orders the post insight metric bundles from Meta's
// current v22+ standard (`post_media_view` + reactions/activity breakdowns)
// down to minimal / legacy fallbacks if a metric is unsupported (error 100).
var postInsightFallbacks = []string{
	"post_media_view,post_reactions_by_type_total,post_activity_by_action_type",
	"post_media_view",
	"post_total_media_view_unique",
	"post_impressions",
	"post_impressions_unique",
}

func (c *client) fetchPostInsights(ctx context.Context, postID, token string) (postInsights, error) {
	var lastErr error
	for _, metrics := range postInsightFallbacks {
		ins, err := c.fetchPostInsightsMetrics(ctx, postID, token, metrics)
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

func (c *client) fetchPostInsightsMetrics(ctx context.Context, postID, token, metrics string) (postInsights, error) {
	q := url.Values{
		"metric": {metrics},
		"period": {"lifetime"},
	}
	var resp insightsResponse
	if err := c.getJSON(ctx, "post insights", c.endpoint(url.PathEscape(postID)+"/insights", token, q), token, &resp); err != nil {
		return postInsights{}, err
	}
	var out postInsights
	for _, entry := range resp.Data {
		if len(entry.Values) == 0 || len(entry.Values[0].Value) == 0 {
			continue
		}
		raw := entry.Values[0].Value
		switch entry.Name {
		case "post_media_view", "post_total_media_view_unique", "post_impressions", "post_impressions_unique":
			var n flexInt
			if json.Unmarshal(raw, &n) == nil && int(n) > out.Views {
				out.Views = int(n)
			}
		case "post_reactions_by_type_total":
			var counts map[string]flexInt
			if json.Unmarshal(raw, &counts) == nil {
				sum := 0
				for _, v := range counts {
					sum += int(v)
				}
				if sum > out.Reactions {
					out.Reactions = sum
				}
			}
		case "post_activity_by_action_type":
			var counts map[string]flexInt
			if json.Unmarshal(raw, &counts) == nil {
				if v := int(counts["comment"]); v > out.Comments {
					out.Comments = v
				}
				if v := int(counts["share"]); v > out.Shares {
					out.Shares = v
				}
				if v := int(counts["like"]); v > out.Reactions {
					out.Reactions = v
				}
			}
		}
	}
	return out, nil
}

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
