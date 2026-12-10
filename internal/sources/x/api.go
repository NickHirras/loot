package x

import (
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

const defaultBaseURL = "https://api.x.com"

type rateLimitError struct {
	Until time.Time
}

func (e rateLimitError) Error() string {
	return fmt.Sprintf("x rate limit exhausted until %s", e.Until.UTC().Format(time.RFC3339))
}

type apiUser struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Username      string            `json:"username"`
	PublicMetrics userPublicMetrics `json:"public_metrics"`
}

type userPublicMetrics struct {
	FollowersCount int `json:"followers_count"`
	FollowingCount int `json:"following_count"`
	TweetCount     int `json:"tweet_count"`
	ListedCount    int `json:"listed_count"`
	LikeCount      int `json:"like_count"`
}

type apiTweet struct {
	ID            string             `json:"id"`
	Text          string             `json:"text"`
	CreatedAt     time.Time          `json:"created_at"`
	PublicMetrics tweetPublicMetrics `json:"public_metrics"`
}

type tweetPublicMetrics struct {
	ImpressionCount int `json:"impression_count"`
	LikeCount       int `json:"like_count"`
	ReplyCount      int `json:"reply_count"`
	RetweetCount    int `json:"retweet_count"`
	QuoteCount      int `json:"quote_count"`
	BookmarkCount   int `json:"bookmark_count"`
}

type apiError struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Type   string `json:"type"`
}

type userResponse struct {
	Data   *apiUser   `json:"data"`
	Errors []apiError `json:"errors"`
}

type tweetsResponse struct {
	Data   []apiTweet `json:"data"`
	Errors []apiError `json:"errors"`
}

type client struct {
	baseURL string
	token   string
	http    *http.Client
}

func (c *client) get(ctx context.Context, path string, query url.Values, out any) error {
	endpoint := strings.TrimRight(c.baseURL, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build x request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("x request %s: %w", path, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read x response %s: %w", path, err)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		until := time.Now().UTC().Add(15 * time.Minute)
		if raw := strings.TrimSpace(resp.Header.Get("x-rate-limit-reset")); raw != "" {
			if sec, err := strconv.ParseInt(raw, 10, 64); err == nil && sec > 0 {
				until = time.Unix(sec, 0).UTC()
			}
		}
		return rateLimitError{Until: until}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		var apiErr struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		}
		if json.Unmarshal(body, &apiErr) == nil && (apiErr.Detail != "" || apiErr.Title != "") {
			msg = strings.TrimSpace(apiErr.Title + ": " + apiErr.Detail)
		}
		if len(msg) > 240 {
			msg = msg[:240] + "…"
		}
		return fmt.Errorf("x api %s returned %d: %s", path, resp.StatusCode, msg)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode x response %s: %w", path, err)
	}
	return nil
}

func (c *client) fetchUserByUsername(ctx context.Context, username string) (apiUser, error) {
	handle := strings.TrimPrefix(strings.TrimSpace(username), "@")
	if handle == "" {
		return apiUser{}, errors.New("empty x username")
	}
	q := url.Values{}
	q.Set("user.fields", "public_metrics,name,username")
	var resp userResponse
	if err := c.get(ctx, "/2/users/by/username/"+url.PathEscape(handle), q, &resp); err != nil {
		return apiUser{}, err
	}
	if resp.Data == nil {
		if len(resp.Errors) > 0 {
			return apiUser{}, fmt.Errorf("x user @%s: %s", handle, resp.Errors[0].Detail)
		}
		return apiUser{}, fmt.Errorf("x user @%s not found", handle)
	}
	return *resp.Data, nil
}

func (c *client) fetchUserByID(ctx context.Context, id string) (apiUser, error) {
	q := url.Values{}
	q.Set("user.fields", "public_metrics,name,username")
	var resp userResponse
	if err := c.get(ctx, "/2/users/"+url.PathEscape(id), q, &resp); err != nil {
		return apiUser{}, err
	}
	if resp.Data == nil {
		if len(resp.Errors) > 0 {
			return apiUser{}, fmt.Errorf("x user %s: %s", id, resp.Errors[0].Detail)
		}
		return apiUser{}, fmt.Errorf("x user %s not found", id)
	}
	return *resp.Data, nil
}

func (c *client) fetchUserTweets(ctx context.Context, userID string, since time.Time, maxResults int) ([]apiTweet, error) {
	if maxResults < 5 {
		maxResults = 5
	}
	if maxResults > 100 {
		maxResults = 100
	}
	q := url.Values{}
	q.Set("exclude", "retweets")
	q.Set("max_results", strconv.Itoa(maxResults))
	q.Set("tweet.fields", "created_at,public_metrics")
	if !since.IsZero() {
		q.Set("start_time", since.UTC().Format(time.RFC3339))
	}
	var resp tweetsResponse
	if err := c.get(ctx, "/2/users/"+url.PathEscape(userID)+"/tweets", q, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}
