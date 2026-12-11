package youtube

import (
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

	"golang.org/x/oauth2"

	"github.com/nickhirras/loot/internal/core"
)

const (
	// DefaultDataBaseURL is the YouTube Data API v3 base URL.
	DefaultDataBaseURL = "https://www.googleapis.com/youtube/v3"
	// DefaultAnalyticsBaseURL is the YouTube Analytics API v2 base URL.
	DefaultAnalyticsBaseURL = "https://youtubeanalytics.googleapis.com/v2"
	// DefaultReportingBaseURL is the YouTube Reporting API v1 base URL (used
	// for bulk thumbnail reach CSV jobs: impressions & CTR).
	DefaultReportingBaseURL = "https://youtubereporting.googleapis.com/v1"
	// DefaultTokenURL is Google's OAuth 2.0 token endpoint.
	DefaultTokenURL = "https://oauth2.googleapis.com/token"
)

// OAuthScopes are the read-only scopes requested by `loot auth youtube`:
// channel/video metadata, daily Analytics (views, watch time, subs), and
// optional YPP monetary metrics (revenue, CPM, monetized playbacks).
var OAuthScopes = []string{
	"https://www.googleapis.com/auth/youtube.readonly",
	"https://www.googleapis.com/auth/yt-analytics.readonly",
	"https://www.googleapis.com/auth/yt-analytics-monetary.readonly",
}

// apiError represents a structured HTTP error from Google/YouTube APIs.
type apiError struct {
	StatusCode int
	Reason     string
	Message    string
}

func (e *apiError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("youtube api %d (%s): %s", e.StatusCode, e.Reason, e.Message)
	}
	return fmt.Sprintf("youtube api %d: %s", e.StatusCode, e.Message)
}

func isForbiddenOrUnauthorized(err error) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.StatusCode == http.StatusForbidden || ae.StatusCode == http.StatusUnauthorized
	}
	return false
}

func isBadRequest(err error) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.StatusCode == http.StatusBadRequest
	}
	return false
}

// client wraps YouTube Data API v3, YouTube Analytics API v2, and YouTube
// Reporting API v1 for one credential set (either an OAuth2 TokenSource or a
// public Data API key).
type client struct {
	httpClient       *http.Client
	dataBaseURL      string
	analyticsBaseURL string
	reportingBaseURL string
	apiKey           string
	tokenSource      oauth2.TokenSource
}

func newClient(httpClient *http.Client, dataBaseURL, analyticsBaseURL, reportingBaseURL, apiKey string, ts oauth2.TokenSource) *client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if dataBaseURL == "" {
		dataBaseURL = DefaultDataBaseURL
	}
	if analyticsBaseURL == "" {
		analyticsBaseURL = DefaultAnalyticsBaseURL
	}
	if reportingBaseURL == "" {
		reportingBaseURL = DefaultReportingBaseURL
	}
	return &client{
		httpClient:       httpClient,
		dataBaseURL:      strings.TrimRight(dataBaseURL, "/"),
		analyticsBaseURL: strings.TrimRight(analyticsBaseURL, "/"),
		reportingBaseURL: strings.TrimRight(reportingBaseURL, "/"),
		apiKey:           strings.TrimSpace(apiKey),
		tokenSource:      ts,
	}
}

func (c *client) hasOAuth() bool {
	return c.tokenSource != nil
}

func (c *client) getJSON(ctx context.Context, rawURL string, out any) error {
	reqURL := rawURL
	if c.tokenSource == nil && c.apiKey != "" {
		sep := "?"
		if strings.Contains(reqURL, "?") {
			sep = "&"
		}
		reqURL += sep + "key=" + url.QueryEscape(c.apiKey)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return scrubSecrets(err, c.apiKey)
	}
	req.Header.Set("Accept", "application/json")

	if c.tokenSource != nil {
		tok, err := c.tokenSource.Token()
		if err != nil {
			return fmt.Errorf("youtube oauth token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return scrubSecrets(err, c.apiKey)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read youtube response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		ae := &apiError{StatusCode: resp.StatusCode}
		var errBody struct {
			Error struct {
				Message string `json:"message"`
				Errors  []struct {
					Reason  string `json:"reason"`
					Message string `json:"message"`
				} `json:"errors"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &errBody) == nil && errBody.Error.Message != "" {
			ae.Message = errBody.Error.Message
			if len(errBody.Error.Errors) > 0 {
				ae.Reason = errBody.Error.Errors[0].Reason
			}
		} else {
			ae.Message = strings.TrimSpace(string(body))
			if len(ae.Message) > 240 {
				ae.Message = ae.Message[:240]
			}
		}
		return ae
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode youtube response: %w", err)
	}
	return nil
}

func scrubSecrets(err error, apiKey string) error {
	if err == nil || apiKey == "" {
		return err
	}
	msg := err.Error()
	if strings.Contains(msg, apiKey) {
		msg = strings.ReplaceAll(msg, apiKey, "[REDACTED]")
		return errors.New(msg)
	}
	escaped := url.QueryEscape(apiKey)
	if strings.Contains(msg, escaped) {
		msg = strings.ReplaceAll(msg, escaped, "[REDACTED]")
		return errors.New(msg)
	}
	return err
}

// ------------------------------------------------------------ Data API v3

type channelInfo struct {
	ID                string
	Title             string
	Handle            string // e.g. "@mira_builds", or "" if no custom URL
	URL               string
	Subscribers       int
	HiddenSubscribers bool
	LifetimeViews     int
	VideoCount        int
	UploadsPlaylistID string
}

// AccountName returns the preferred Loot account identifier: "@handle" when
// available, otherwise the UC... channel ID.
func (ch channelInfo) AccountName() string {
	if ch.Handle != "" {
		return ch.Handle
	}
	return ch.ID
}

// GetChannel fetches channel metadata and standing statistics. Target may be
// "mine" (OAuth only), "@handle", or a channel ID ("UC...").
func (c *client) GetChannel(ctx context.Context, target string) (channelInfo, error) {
	q := url.Values{}
	q.Set("part", "snippet,statistics,contentDetails")

	t := strings.TrimSpace(target)
	switch {
	case strings.EqualFold(t, "mine"):
		if !c.hasOAuth() {
			return channelInfo{}, fmt.Errorf("youtube: channel \"mine\" requires OAuth credentials")
		}
		q.Set("mine", "true")
	case strings.HasPrefix(t, "@"):
		q.Set("forHandle", strings.TrimPrefix(t, "@"))
	default:
		q.Set("id", t)
	}

	var resp struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title     string `json:"title"`
				CustomURL string `json:"customUrl"`
			} `json:"snippet"`
			Statistics struct {
				ViewCount             string `json:"viewCount"`
				SubscriberCount       string `json:"subscriberCount"`
				HiddenSubscriberCount bool   `json:"hiddenSubscriberCount"`
				VideoCount            string `json:"videoCount"`
			} `json:"statistics"`
			ContentDetails struct {
				RelatedPlaylists struct {
					Uploads string `json:"uploads"`
				} `json:"relatedPlaylists"`
			} `json:"contentDetails"`
		} `json:"items"`
	}

	endpoint := c.dataBaseURL + "/channels?" + q.Encode()
	if err := c.getJSON(ctx, endpoint, &resp); err != nil {
		return channelInfo{}, err
	}
	if len(resp.Items) == 0 {
		return channelInfo{}, fmt.Errorf("youtube: channel %q not found", target)
	}

	item := resp.Items[0]
	handle := normalizeHandle(item.Snippet.CustomURL)
	chURL := "https://www.youtube.com/channel/" + url.PathEscape(item.ID)
	if handle != "" {
		chURL = "https://www.youtube.com/" + url.PathEscape(handle)
	}

	return channelInfo{
		ID:                item.ID,
		Title:             strings.TrimSpace(item.Snippet.Title),
		Handle:            handle,
		URL:               chURL,
		Subscribers:       parseIntString(item.Statistics.SubscriberCount),
		HiddenSubscribers: item.Statistics.HiddenSubscriberCount,
		LifetimeViews:     parseIntString(item.Statistics.ViewCount),
		VideoCount:        parseIntString(item.Statistics.VideoCount),
		UploadsPlaylistID: strings.TrimSpace(item.ContentDetails.RelatedPlaylists.Uploads),
	}, nil
}

type videoInfo struct {
	ID              string
	Title           string
	URL             string
	PublishedAt     time.Time
	Views           int
	Likes           int
	Comments        int
	DurationSeconds int
}

// ListRecentVideos fetches up to maxResults videos from a channel's uploads
// playlist published on or after since, then hydrates views/likes/comments and
// durations via videos.list (2 quota units total for up to 50 videos).
func (c *client) ListRecentVideos(ctx context.Context, uploadsPlaylistID string, since time.Time, maxResults int) ([]videoInfo, error) {
	if uploadsPlaylistID == "" {
		return nil, nil
	}
	if maxResults <= 0 {
		maxResults = 25
	}
	if maxResults > 50 {
		maxResults = 50
	}

	q := url.Values{}
	q.Set("part", "snippet,contentDetails")
	q.Set("playlistId", uploadsPlaylistID)
	q.Set("maxResults", strconv.Itoa(maxResults))

	var plResp struct {
		Items []struct {
			Snippet struct {
				PublishedAt string `json:"publishedAt"`
				ResourceID  struct {
					VideoID string `json:"videoId"`
				} `json:"resourceId"`
			} `json:"snippet"`
			ContentDetails struct {
				VideoID          string `json:"videoId"`
				VideoPublishedAt string `json:"videoPublishedAt"`
			} `json:"contentDetails"`
		} `json:"items"`
	}

	if err := c.getJSON(ctx, c.dataBaseURL+"/playlistItems?"+q.Encode(), &plResp); err != nil {
		return nil, err
	}

	var ids []string
	for _, it := range plResp.Items {
		vid := strings.TrimSpace(it.ContentDetails.VideoID)
		if vid == "" {
			vid = strings.TrimSpace(it.Snippet.ResourceID.VideoID)
		}
		if vid == "" {
			continue
		}
		pubRaw := it.ContentDetails.VideoPublishedAt
		if pubRaw == "" {
			pubRaw = it.Snippet.PublishedAt
		}
		if pub, err := time.Parse(time.RFC3339, pubRaw); err == nil && !since.IsZero() && pub.Before(since) {
			continue
		}
		ids = append(ids, vid)
	}
	if len(ids) == 0 {
		return nil, nil
	}

	vq := url.Values{}
	vq.Set("part", "snippet,statistics,contentDetails")
	vq.Set("id", strings.Join(ids, ","))

	var vResp struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title       string `json:"title"`
				PublishedAt string `json:"publishedAt"`
			} `json:"snippet"`
			Statistics struct {
				ViewCount    string `json:"viewCount"`
				LikeCount    string `json:"likeCount"`
				CommentCount string `json:"commentCount"`
			} `json:"statistics"`
			ContentDetails struct {
				Duration string `json:"duration"`
			} `json:"contentDetails"`
		} `json:"items"`
	}

	if err := c.getJSON(ctx, c.dataBaseURL+"/videos?"+vq.Encode(), &vResp); err != nil {
		return nil, err
	}

	out := make([]videoInfo, 0, len(vResp.Items))
	for _, it := range vResp.Items {
		pub, _ := time.Parse(time.RFC3339, it.Snippet.PublishedAt)
		if !since.IsZero() && !pub.IsZero() && pub.Before(since) {
			continue
		}
		out = append(out, videoInfo{
			ID:              it.ID,
			Title:           strings.TrimSpace(it.Snippet.Title),
			URL:             "https://www.youtube.com/watch?v=" + url.QueryEscape(it.ID),
			PublishedAt:     pub.UTC(),
			Views:           parseIntString(it.Statistics.ViewCount),
			Likes:           parseIntString(it.Statistics.LikeCount),
			Comments:        parseIntString(it.Statistics.CommentCount),
			DurationSeconds: parseISO8601Duration(it.ContentDetails.Duration),
		})
	}
	return out, nil
}

// -------------------------------------------------------- Analytics API v2

type analyticsTable struct {
	ColumnHeaders []struct {
		Name       string `json:"name"`
		ColumnType string `json:"columnType"`
		DataType   string `json:"dataType"`
	} `json:"columnHeaders"`
	Rows [][]any `json:"rows"`
}

func (t analyticsTable) colIndex() map[string]int {
	idx := make(map[string]int, len(t.ColumnHeaders))
	for i, h := range t.ColumnHeaders {
		idx[h.Name] = i
	}
	return idx
}

func cellString(row []any, idx map[string]int, name string) string {
	i, ok := idx[name]
	if !ok || i >= len(row) {
		return ""
	}
	s, _ := row[i].(string)
	return s
}

func cellFloat(row []any, idx map[string]int, name string) float64 {
	i, ok := idx[name]
	if !ok || i >= len(row) {
		return 0
	}
	switch v := row[i].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	default:
		return 0
	}
}

func cellInt(row []any, idx map[string]int, name string) int {
	return int(cellFloat(row, idx, name) + 0.5)
}

func (c *client) analyticsReport(ctx context.Context, params url.Values) (analyticsTable, error) {
	if !c.hasOAuth() {
		return analyticsTable{}, fmt.Errorf("youtube analytics requires OAuth credentials")
	}
	var tbl analyticsTable
	endpoint := c.analyticsBaseURL + "/reports?" + params.Encode()
	if err := c.getJSON(ctx, endpoint, &tbl); err != nil {
		return analyticsTable{}, err
	}
	return tbl, nil
}

type dailyAnalytics struct {
	Day                string
	Views              int
	WatchMinutes       float64
	AvgViewDurationSec float64
	AvgViewPercentage  float64
	SubscribersGained  int
	SubscribersLost    int
	Likes              int
	Comments           int
	Shares             int
}

func (d dailyAnalytics) WatchHours() float64 {
	return d.WatchMinutes / 60.0
}

func (d dailyAnalytics) NetSubscribers() int {
	return d.SubscribersGained - d.SubscribersLost
}

// QueryDailyAnalytics fetches daily views, watch minutes, average view
// duration & retention %, subscriber gains and losses, and engagement metrics
// over [startDay, endDay] (YYYY-MM-DD).
func (c *client) QueryDailyAnalytics(ctx context.Context, ids, startDay, endDay string) ([]dailyAnalytics, error) {
	q := url.Values{}
	q.Set("ids", ids)
	q.Set("startDate", startDay)
	q.Set("endDate", endDay)
	q.Set("dimensions", "day")
	q.Set("metrics", "views,estimatedMinutesWatched,averageViewDuration,averageViewPercentage,subscribersGained,subscribersLost,likes,comments,shares")
	q.Set("sort", "day")

	tbl, err := c.analyticsReport(ctx, q)
	if err != nil {
		return nil, err
	}
	idx := tbl.colIndex()
	out := make([]dailyAnalytics, 0, len(tbl.Rows))
	for _, row := range tbl.Rows {
		day := cellString(row, idx, "day")
		if day == "" {
			continue
		}
		out = append(out, dailyAnalytics{
			Day:                day,
			Views:              cellInt(row, idx, "views"),
			WatchMinutes:       cellFloat(row, idx, "estimatedMinutesWatched"),
			AvgViewDurationSec: cellFloat(row, idx, "averageViewDuration"),
			AvgViewPercentage:  cellFloat(row, idx, "averageViewPercentage"),
			SubscribersGained:  cellInt(row, idx, "subscribersGained"),
			SubscribersLost:    cellInt(row, idx, "subscribersLost"),
			Likes:              cellInt(row, idx, "likes"),
			Comments:           cellInt(row, idx, "comments"),
			Shares:             cellInt(row, idx, "shares"),
		})
	}
	return out, nil
}

// QueryDailyTrafficSources fetches daily views and watch hours grouped by
// YouTube discovery surface (`insightTrafficSourceType`) over [startDay, endDay].
func (c *client) QueryDailyTrafficSources(ctx context.Context, ids, startDay, endDay string) (map[string][]core.SocialTrafficPoint, error) {
	q := url.Values{}
	q.Set("ids", ids)
	q.Set("startDate", startDay)
	q.Set("endDate", endDay)
	q.Set("dimensions", "day,insightTrafficSourceType")
	q.Set("metrics", "views,estimatedMinutesWatched")
	q.Set("sort", "day")

	tbl, err := c.analyticsReport(ctx, q)
	if err != nil {
		return nil, err
	}
	idx := tbl.colIndex()
	byDay := make(map[string]map[string]*core.SocialTrafficPoint)
	for _, row := range tbl.Rows {
		day := cellString(row, idx, "day")
		rawSrc := cellString(row, idx, "insightTrafficSourceType")
		if day == "" || rawSrc == "" {
			continue
		}
		bucket := normalizeTrafficSource(rawSrc)
		views := cellInt(row, idx, "views")
		watchHrs := cellFloat(row, idx, "estimatedMinutesWatched") / 60.0
		if views <= 0 && watchHrs <= 0 {
			continue
		}
		m := byDay[day]
		if m == nil {
			m = make(map[string]*core.SocialTrafficPoint)
			byDay[day] = m
		}
		pt := m[bucket]
		if pt == nil {
			pt = &core.SocialTrafficPoint{Source: bucket}
			m[bucket] = pt
		}
		pt.Views += views
		pt.WatchHours = round2(pt.WatchHours + watchHrs)
	}

	out := make(map[string][]core.SocialTrafficPoint, len(byDay))
	for day, m := range byDay {
		pts := make([]core.SocialTrafficPoint, 0, len(m))
		for _, pt := range m {
			pts = append(pts, *pt)
		}
		out[day] = pts
	}
	return out, nil
}

func normalizeTrafficSource(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "SUBSCRIBER", "YT_HOME", "BROWSE":
		return "browse"
	case "RELATED_VIDEO":
		return "suggested"
	case "YT_SEARCH":
		return "search"
	case "SHORTS":
		return "shorts"
	case "EXT_URL":
		return "external"
	default:
		return "other"
	}
}

type dailyAudienceSplit struct {
	SubscriberViews         int
	NonSubscriberViews      int
	SubscriberWatchHours    float64
	NonSubscriberWatchHours float64
}

// QueryDailySubscribedStatus fetches daily views and watch hours split by
// `subscribedStatus` (`SUBSCRIBER` vs. `NON_SUBSCRIBER`), the closest public
// YouTube Analytics API proxy for audience loyalty vs. new viewer discovery.
func (c *client) QueryDailySubscribedStatus(ctx context.Context, ids, startDay, endDay string) (map[string]dailyAudienceSplit, error) {
	q := url.Values{}
	q.Set("ids", ids)
	q.Set("startDate", startDay)
	q.Set("endDate", endDay)
	q.Set("dimensions", "day,subscribedStatus")
	q.Set("metrics", "views,estimatedMinutesWatched")
	q.Set("sort", "day")

	tbl, err := c.analyticsReport(ctx, q)
	if err != nil {
		return nil, err
	}
	idx := tbl.colIndex()
	out := make(map[string]dailyAudienceSplit)
	for _, row := range tbl.Rows {
		day := cellString(row, idx, "day")
		status := strings.ToUpper(strings.TrimSpace(cellString(row, idx, "subscribedStatus")))
		if day == "" || status == "" {
			continue
		}
		sp := out[day]
		views := cellInt(row, idx, "views")
		watchHrs := round2(cellFloat(row, idx, "estimatedMinutesWatched") / 60.0)
		switch status {
		case "SUBSCRIBER":
			sp.SubscriberViews += views
			sp.SubscriberWatchHours = round2(sp.SubscriberWatchHours + watchHrs)
		case "NON_SUBSCRIBER", "UNSUBSCRIBED":
			sp.NonSubscriberViews += views
			sp.NonSubscriberWatchHours = round2(sp.NonSubscriberWatchHours + watchHrs)
		}
		out[day] = sp
	}
	return out, nil
}

type videoAnalytics struct {
	VideoID            string
	Views              int
	WatchHours         float64
	AvgViewDurationSec float64
	AvgViewPercentage  float64
	SubscribersGained  int
	SubscribersLost    int
	Shares             int
}

// QueryVideoAnalytics fetches per-video retention, watch hours, shares, and
// subscriber conversion metrics for up to 50 video IDs over [startDay, endDay].
func (c *client) QueryVideoAnalytics(ctx context.Context, ids, startDay, endDay string, videoIDs []string) (map[string]videoAnalytics, error) {
	if len(videoIDs) == 0 {
		return nil, nil
	}
	if len(videoIDs) > 50 {
		videoIDs = videoIDs[:50]
	}
	q := url.Values{}
	q.Set("ids", ids)
	q.Set("startDate", startDay)
	q.Set("endDate", endDay)
	q.Set("dimensions", "video")
	q.Set("filters", "video=="+strings.Join(videoIDs, ","))
	q.Set("metrics", "views,estimatedMinutesWatched,averageViewDuration,averageViewPercentage,subscribersGained,subscribersLost,shares")
	q.Set("maxResults", strconv.Itoa(len(videoIDs)))
	q.Set("sort", "-views")

	tbl, err := c.analyticsReport(ctx, q)
	if err != nil {
		return nil, err
	}
	idx := tbl.colIndex()
	out := make(map[string]videoAnalytics, len(tbl.Rows))
	for _, row := range tbl.Rows {
		vid := cellString(row, idx, "video")
		if vid == "" {
			continue
		}
		out[vid] = videoAnalytics{
			VideoID:            vid,
			Views:              cellInt(row, idx, "views"),
			WatchHours:         round2(cellFloat(row, idx, "estimatedMinutesWatched") / 60.0),
			AvgViewDurationSec: round2(cellFloat(row, idx, "averageViewDuration")),
			AvgViewPercentage:  round2(cellFloat(row, idx, "averageViewPercentage")),
			SubscribersGained:  cellInt(row, idx, "subscribersGained"),
			SubscribersLost:    cellInt(row, idx, "subscribersLost"),
			Shares:             cellInt(row, idx, "shares"),
		}
	}
	return out, nil
}

type yppStanding struct {
	WatchHours365d float64
	ShortsViews90d int
}

// QueryYPPStanding computes the two rolling eligibility metrics for the
// YouTube Partner Program:
//   - 365-day public watch hours (excluding Shorts watch time when the
//     creatorContentType dimension is available)
//   - 90-day Shorts views
func (c *client) QueryYPPStanding(ctx context.Context, ids, start365, start90, endDay string) (yppStanding, error) {
	var st yppStanding

	// 365-day watch hours split by content type so Shorts watch time doesn't
	// inflate the 4,000h long-form YPP requirement.
	q365 := url.Values{}
	q365.Set("ids", ids)
	q365.Set("startDate", start365)
	q365.Set("endDate", endDay)
	q365.Set("dimensions", "creatorContentType")
	q365.Set("metrics", "estimatedMinutesWatched,views")

	tbl, err := c.analyticsReport(ctx, q365)
	if err != nil && isBadRequest(err) {
		// Some channels/older views reject creatorContentType; fall back to total watch time.
		qFallback := url.Values{}
		qFallback.Set("ids", ids)
		qFallback.Set("startDate", start365)
		qFallback.Set("endDate", endDay)
		qFallback.Set("metrics", "estimatedMinutesWatched")
		tbl, err = c.analyticsReport(ctx, qFallback)
		if err != nil {
			return st, err
		}
		idx := tbl.colIndex()
		for _, row := range tbl.Rows {
			st.WatchHours365d += cellFloat(row, idx, "estimatedMinutesWatched") / 60.0
		}
		return st, nil
	}
	if err != nil {
		return st, err
	}

	idx := tbl.colIndex()
	for _, row := range tbl.Rows {
		ctype := strings.ToUpper(cellString(row, idx, "creatorContentType"))
		if ctype == "SHORTS" {
			continue
		}
		st.WatchHours365d += cellFloat(row, idx, "estimatedMinutesWatched") / 60.0
	}

	// 90-day Shorts views for the 3M / 10M Shorts YPP path.
	q90 := url.Values{}
	q90.Set("ids", ids)
	q90.Set("startDate", start90)
	q90.Set("endDate", endDay)
	q90.Set("dimensions", "creatorContentType")
	q90.Set("metrics", "views")
	tbl90, err := c.analyticsReport(ctx, q90)
	if err == nil {
		idx90 := tbl90.colIndex()
		for _, row := range tbl90.Rows {
			if strings.ToUpper(cellString(row, idx90, "creatorContentType")) == "SHORTS" {
				st.ShortsViews90d += cellInt(row, idx90, "views")
			}
		}
	}

	return st, nil
}

type dailyRevenue struct {
	Day                string
	EstimatedRevenue   float64
	AdRevenue          float64
	PremiumRevenue     float64
	GrossRevenue       float64
	CPM                float64
	PlaybackCPM        float64
	MonetizedPlaybacks int
	AdImpressions      int
}

// QueryDailyRevenue fetches daily monetization metrics from YouTube Analytics
// Monetary API over [startDay, endDay]. Requires yt-analytics-monetary.readonly
// and a YPP-monetized channel; returns an apiError with 401/403 otherwise.
func (c *client) QueryDailyRevenue(ctx context.Context, ids, startDay, endDay, currency string) ([]dailyRevenue, error) {
	q := url.Values{}
	q.Set("ids", ids)
	q.Set("startDate", startDay)
	q.Set("endDate", endDay)
	q.Set("dimensions", "day")
	q.Set("metrics", "estimatedRevenue,estimatedAdRevenue,estimatedRedPartnerRevenue,grossRevenue,cpm,playbackBasedCpm,monetizedPlaybacks,adImpressions")
	q.Set("sort", "day")
	if strings.TrimSpace(currency) != "" {
		q.Set("currency", strings.ToUpper(strings.TrimSpace(currency)))
	}

	tbl, err := c.analyticsReport(ctx, q)
	if err != nil {
		return nil, err
	}
	idx := tbl.colIndex()
	out := make([]dailyRevenue, 0, len(tbl.Rows))
	for _, row := range tbl.Rows {
		day := cellString(row, idx, "day")
		if day == "" {
			continue
		}
		out = append(out, dailyRevenue{
			Day:                day,
			EstimatedRevenue:   cellFloat(row, idx, "estimatedRevenue"),
			AdRevenue:          cellFloat(row, idx, "estimatedAdRevenue"),
			PremiumRevenue:     cellFloat(row, idx, "estimatedRedPartnerRevenue"),
			GrossRevenue:       cellFloat(row, idx, "grossRevenue"),
			CPM:                cellFloat(row, idx, "cpm"),
			PlaybackCPM:        cellFloat(row, idx, "playbackBasedCpm"),
			MonetizedPlaybacks: cellInt(row, idx, "monetizedPlaybacks"),
			AdImpressions:      cellInt(row, idx, "adImpressions"),
		})
	}
	return out, nil
}

// ------------------------------------------------------------------ helpers

func normalizeHandle(raw string) string {
	h := strings.TrimSpace(raw)
	if h == "" {
		return ""
	}
	if !strings.HasPrefix(h, "@") {
		h = "@" + h
	}
	return h
}

func parseIntString(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

var isoDurationRE = regexp.MustCompile(`^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// parseISO8601Duration parses YouTube's contentDetails.duration strings such as
// "PT45S", "PT12M34S", or "PT1H2M3S" into total seconds.
func parseISO8601Duration(s string) int {
	m := isoDurationRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	days, _ := strconv.Atoi(m[1])
	hours, _ := strconv.Atoi(m[2])
	mins, _ := strconv.Atoi(m[3])
	secs, _ := strconv.Atoi(m[4])
	return days*86400 + hours*3600 + mins*60 + secs
}
