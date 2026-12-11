package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// Personal brand & social metrics: shared, platform-agnostic event types so X
// is the first plug-in and YouTube, TikTok and Instagram drop into the same
// store queries, rarity rules, and Brand dashboard.
//
// Like audience and funnel sources, social metrics split cleanly into two
// shapes:
//
//   - Snapshots ("how things stand"): KindSocialProfile (current followers,
//     following, lifetime posts, listed count) and KindSocialPost (a post's
//     current impressions, bookmarks, likes, replies, reposts and quotes).
//     These are always Silent, never IsLedger, and readers always take the
//     newest snapshot rather than summing across polls.
//   - News ("what happened"): KindFollowersMilestone, KindPostBreakout, and
//     KindSocialDay. These run through the rarity rules and become drops.
const (
	// KindSocialProfile is a silent snapshot of a social account's standing
	// counts on a given day. Payload is a SocialProfile.
	KindSocialProfile = "social_profile"

	// KindSocialPost is a silent snapshot of a single post/video's public
	// metrics. Day is the post's publish day (UTC). Payload is a SocialPost.
	KindSocialPost = "social_post"

	// KindFollowersMilestone is minted when an account crosses a rung of
	// SocialFollowerMilestones. Quantity is the rung.
	KindFollowersMilestone = "followers_milestone"

	// KindPostBreakout is minted once per post when it crosses a breakout
	// threshold (impressions or bookmarks). Quantity is the post's impressions;
	// Payload is a SocialPost (carrying URL so the drop clicks through).
	KindPostBreakout = "post_breakout"

	// KindSocialDay is one summary per (source, account, completed day) held
	// for the daily chest. Quantity is max(net_followers, 0) so `record_high`
	// fires on the account's best follower-growth day.
	KindSocialDay = "social_day"

	// KindAdRevenue is a silent daily ledger row (IsLedger: true, Silent: true,
	// Quantity: 0) recording settled creator monetization revenue such as
	// YouTube Partner Program ad & Premium earnings. Because IsLedger is true
	// and Kind is not "sales_day", Vault and Hearth revenue aggregates pick it
	// up automatically without inflating paid app sales units or population,
	// while the Brand tab rolls it up into channel revenue & RPM.
	KindAdRevenue = "ad_revenue"

	// KindSocialReach is a silent daily snapshot of thumbnail reach metrics
	// (impressions and clicks/CTR, channel-wide and per video) delivered by
	// bulk reach reports such as the YouTube Reporting API
	// (`channel_reach_basic_a1`).
	KindSocialReach = "social_reach"
)

// SocialFollowerMilestones are the follower rungs worth a drop. Dense at the
// bottom so early personal-brand growth feels rewarding.
var SocialFollowerMilestones = []int{
	50, 100, 250, 500, 1_000, 2_500, 5_000, 10_000, 25_000, 50_000,
	100_000, 250_000, 500_000, 1_000_000,
}

// SocialFollowerMilestone returns the highest rung reached by followers, or 0
// before the first rung.
func SocialFollowerMilestone(followers int) int {
	best := 0
	for _, m := range SocialFollowerMilestones {
		if followers >= m {
			best = m
		}
	}
	return best
}

// SocialProfile is the payload of a KindSocialProfile snapshot.
type SocialProfile struct {
	Account        string  `json:"account"`
	AccountID      string  `json:"account_id,omitempty"`
	DisplayName    string  `json:"display_name,omitempty"`
	URL            string  `json:"url,omitempty"`
	Followers      int     `json:"followers"`
	Following      int     `json:"following"`
	Posts          int     `json:"posts"`
	Listed         int     `json:"listed,omitempty"`
	LifetimeViews  int     `json:"lifetime_views,omitempty"`
	WatchHours365d float64 `json:"watch_hours_365d,omitempty"`
	ShortsViews90d int     `json:"shorts_views_90d,omitempty"`
	// DayViews and DayWatchHours carry channel-wide daily totals when a source
	// (such as YouTube Analytics) reports views and watch time across the whole
	// catalog rather than only newly published posts.
	DayViews      int     `json:"day_views,omitempty"`
	DayWatchHours float64 `json:"day_watch_hours,omitempty"`
	// AvgViewDurationSec and AvgViewPercentage (0..100) carry daily channel
	// retention metrics from YouTube Analytics.
	AvgViewDurationSec float64 `json:"avg_view_duration_sec,omitempty"`
	AvgViewPercentage  float64 `json:"avg_view_percentage,omitempty"`
	// TrafficSources breaks down daily channel views and watch hours by
	// discovery surface (browse, suggested, search, shorts, external, other).
	TrafficSources []SocialTrafficPoint `json:"traffic_sources,omitempty"`
	// Subscriber vs. non-subscriber daily view and watch-hour split
	// (YouTube Analytics `subscribedStatus` dimension).
	SubscriberViews         int     `json:"subscriber_views,omitempty"`
	NonSubscriberViews      int     `json:"non_subscriber_views,omitempty"`
	SubscriberWatchHours    float64 `json:"subscriber_watch_hours,omitempty"`
	NonSubscriberWatchHours float64 `json:"non_subscriber_watch_hours,omitempty"`
	// Monetized reports whether the channel has monetization enabled (e.g.
	// YouTube Partner Program). Nil means unknown / not applicable.
	Monetized *bool `json:"monetized,omitempty"`
}

// SocialTrafficPoint is one discovery surface's share of views and watch time.
type SocialTrafficPoint struct {
	Source     string  `json:"source"`
	Views      int     `json:"views"`
	WatchHours float64 `json:"watch_hours,omitempty"`
	Share      float64 `json:"share,omitempty"`
}

// SocialPost is the payload of a KindSocialPost snapshot and a
// KindPostBreakout drop.
type SocialPost struct {
	PostID               string    `json:"post_id"`
	Account              string    `json:"account"`
	Text                 string    `json:"text,omitempty"`
	URL                  string    `json:"url,omitempty"`
	PublishedAt          time.Time `json:"published_at"`
	Impressions          int       `json:"impressions"`
	Likes                int       `json:"likes"`
	Replies              int       `json:"replies"`
	Reposts              int       `json:"reposts"`
	Quotes               int       `json:"quotes,omitempty"`
	Bookmarks            int       `json:"bookmarks,omitempty"`
	DurationSeconds      int       `json:"duration_seconds,omitempty"`
	WatchHours           float64   `json:"watch_hours,omitempty"`
	AvgViewDurationSec   float64   `json:"avg_view_duration_sec,omitempty"`
	AvgViewPercentage    float64   `json:"avg_view_percentage,omitempty"`
	SubscribersGained    int       `json:"subscribers_gained,omitempty"`
	SubscribersLost      int       `json:"subscribers_lost,omitempty"`
	ThumbnailImpressions int       `json:"thumbnail_impressions,omitempty"`
	ThumbnailCTR         float64   `json:"thumbnail_ctr,omitempty"`
}

// SocialReach is the payload of a KindSocialReach daily snapshot (e.g. from
// YouTube Reporting API `channel_reach_basic_a1`). Clicks are stored alongside
// impressions so CTR can be weighted accurately across arbitrary date windows.
type SocialReach struct {
	Account              string                      `json:"account"`
	AccountID            string                      `json:"account_id,omitempty"`
	ThumbnailImpressions int                         `json:"thumbnail_impressions"`
	ThumbnailClicks      float64                     `json:"thumbnail_clicks"`
	ByVideo              map[string]SocialVideoReach `json:"by_video,omitempty"`
}

// SocialVideoReach stores one video's thumbnail impressions and weighted clicks
// on a single calendar day.
type SocialVideoReach struct {
	Impressions int     `json:"impressions"`
	Clicks      float64 `json:"clicks"`
}

// Engagements returns total public interactions on the post.
func (p SocialPost) Engagements() int {
	return p.Likes + p.Replies + p.Reposts + p.Quotes + p.Bookmarks
}

// EngagementRate returns engagements / impressions in [0, 1], or 0 when there
// are no impressions.
func (p SocialPost) EngagementRate() float64 {
	if p.Impressions <= 0 {
		return 0
	}
	return float64(p.Engagements()) / float64(p.Impressions)
}

// SocialDaySummary is the payload of a KindSocialDay chest drop.
type SocialDaySummary struct {
	Account      string  `json:"account"`
	URL          string  `json:"url,omitempty"`
	Followers    int     `json:"followers"`
	NetFollowers int     `json:"net_followers"`
	Following    int     `json:"following"`
	Posts        int     `json:"posts"`
	Impressions  int     `json:"impressions"`
	Engagements  int     `json:"engagements"`
	Bookmarks    int     `json:"bookmarks"`
	WatchHours   float64 `json:"watch_hours,omitempty"`
	Revenue      float64 `json:"revenue,omitempty"`
	Currency     string  `json:"currency,omitempty"`
}

// SocialRevenue is the payload of a KindAdRevenue daily ledger event.
type SocialRevenue struct {
	Account            string  `json:"account"`
	AccountID          string  `json:"account_id,omitempty"`
	URL                string  `json:"url,omitempty"`
	Currency           string  `json:"currency"`
	EstimatedRevenue   float64 `json:"estimated_revenue"`
	AdRevenue          float64 `json:"ad_revenue,omitempty"`
	PremiumRevenue     float64 `json:"premium_revenue,omitempty"`
	GrossRevenue       float64 `json:"gross_revenue,omitempty"`
	MonetizedPlaybacks int     `json:"monetized_playbacks,omitempty"`
	AdImpressions      int     `json:"ad_impressions,omitempty"`
	CPM                float64 `json:"cpm,omitempty"`
	PlaybackCPM        float64 `json:"playback_cpm,omitempty"`
	Views              int     `json:"views,omitempty"`
	WatchHours         float64 `json:"watch_hours,omitempty"`
	RPM                float64 `json:"rpm,omitempty"`
}

// SocialSnapshotKey builds a stable dedupe key for a social snapshot:
//
//	<source>:<kind>:<entity>:<day>:<fingerprint>
//
// Unchanged polls dedupe away; revised numbers store a newer snapshot.
func SocialSnapshotKey(source, kind, entity, day string, parts ...any) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%v\x1f", p)
	}
	fp := hex.EncodeToString(h.Sum(nil))[:12]
	return source + ":" + kind + ":" + entity + ":" + day + ":" + fp
}

// ------------------------------------------------------------------ report

// SocialReport is the response of GET /api/social.
type SocialReport struct {
	// Enabled is true once any social snapshot exists in the database (or
	// scope). The UI keeps the Brand tab hidden while Enabled is false.
	Enabled         bool                   `json:"enabled"`
	Product         string                 `json:"product,omitempty"`
	DisplayCurrency string                 `json:"display_currency,omitempty"`
	From            string                 `json:"from"`
	To              string                 `json:"to"`
	Totals          SocialTotals           `json:"totals"`
	Accounts        []SocialAccount        `json:"accounts"`
	Days            []SocialDayPoint       `json:"days"`
	Posts           []SocialPostRow        `json:"posts"`
	Goals           []SocialGoal           `json:"goals"`
	YouTube         *SocialYouTubeInsights `json:"youtube,omitempty"`
}

// SocialYouTubeInsights aggregates YouTube-specific growth signals (retention,
// traffic sources, subscriber vs. non-subscriber split, thumbnail impressions
// & CTR, and per-video subscriber conversion / gateway videos) across the
// selected Brand window. Nil when no YouTube data is present in scope.
type SocialYouTubeInsights struct {
	AvgViewDurationSec       float64              `json:"avg_view_duration_sec"`
	AvgViewDurationPrev      float64              `json:"avg_view_duration_prev"`
	AvgViewPercentage        float64              `json:"avg_view_percentage"`
	AvgViewPercentagePrev    float64              `json:"avg_view_percentage_prev"`
	HasRetention             bool                 `json:"has_retention"`
	ThumbnailImpressions     int                  `json:"thumbnail_impressions"`
	ThumbnailImpressionsPrev int                  `json:"thumbnail_impressions_prev"`
	ThumbnailCTR             float64              `json:"thumbnail_ctr"`
	ThumbnailCTRPrev         float64              `json:"thumbnail_ctr_prev"`
	HasReach                 bool                 `json:"has_reach"`
	SubscriberViews          int                  `json:"subscriber_views"`
	NonSubscriberViews       int                  `json:"non_subscriber_views"`
	SubscriberWatchHours     float64              `json:"subscriber_watch_hours"`
	NonSubscriberWatchHours  float64              `json:"non_subscriber_watch_hours"`
	HasAudienceSplit         bool                 `json:"has_audience_split"`
	TrafficSources           []SocialTrafficPoint `json:"traffic_sources"`
	Videos                   []SocialYouTubeVideo `json:"videos"`
}

// SocialYouTubeVideo is one YouTube video row with retention, thumbnail CTR,
// and subscriber conversion metrics.
type SocialYouTubeVideo struct {
	PostID               string    `json:"post_id"`
	Account              string    `json:"account"`
	Title                string    `json:"title"`
	URL                  string    `json:"url,omitempty"`
	Day                  string    `json:"day"`
	PublishedAt          time.Time `json:"published_at"`
	Views                int       `json:"views"`
	WatchHours           float64   `json:"watch_hours"`
	DurationSeconds      int       `json:"duration_seconds,omitempty"`
	AvgViewDurationSec   float64   `json:"avg_view_duration_sec"`
	AvgViewPercentage    float64   `json:"avg_view_percentage"`
	Likes                int       `json:"likes"`
	Comments             int       `json:"comments"`
	Shares               int       `json:"shares"`
	SubscribersGained    int       `json:"subscribers_gained"`
	SubscriberRate       float64   `json:"subscriber_rate"` // subs gained per 1,000 views
	ThumbnailImpressions int       `json:"thumbnail_impressions,omitempty"`
	ThumbnailCTR         float64   `json:"thumbnail_ctr,omitempty"`
	Breakout             bool      `json:"breakout"`
	Gateway              bool      `json:"gateway"`
}

// SocialTotals aggregates the Brand view across all accounts in scope.
type SocialTotals struct {
	Followers        int     `json:"followers"`
	Following        int     `json:"following"`
	FollowerRatio    float64 `json:"follower_ratio"`
	Listed           int     `json:"listed"`
	LifetimePosts    int     `json:"lifetime_posts"`
	NetFollowers     int     `json:"net_followers"`
	NetFollowersPrev int     `json:"net_followers_prev"`
	PostsInRange     int     `json:"posts_in_range"`
	Impressions      int     `json:"impressions"`
	ImpressionsPrev  int     `json:"impressions_prev"`
	Impressions30d   int     `json:"impressions_30d"`
	Impressions90d   int     `json:"impressions_90d"`
	Engagements      int     `json:"engagements"`
	EngagementRate   float64 `json:"engagement_rate"`
	Likes            int     `json:"likes"`
	Replies          int     `json:"replies"`
	Reposts          int     `json:"reposts"`
	Quotes           int     `json:"quotes"`
	Bookmarks        int     `json:"bookmarks"`
	BreakoutPosts    int     `json:"breakout_posts"`
	WatchHours       float64 `json:"watch_hours"`
	WatchHoursPrev   float64 `json:"watch_hours_prev"`
	HasWatchHours    bool    `json:"has_watch_hours"`
	RevenueBase      float64 `json:"revenue_base"`
	RevenueBasePrev  float64 `json:"revenue_base_prev"`
	RPM              float64 `json:"rpm"`
	HasRevenue       bool    `json:"has_revenue"`
}

// SocialAccount is one tracked social profile's current standing and window
// performance.
type SocialAccount struct {
	Source         string  `json:"source"`
	SourceName     string  `json:"source_name"`
	Account        string  `json:"account"`
	DisplayName    string  `json:"display_name,omitempty"`
	URL            string  `json:"url,omitempty"`
	Followers      int     `json:"followers"`
	Following      int     `json:"following"`
	FollowerRatio  float64 `json:"follower_ratio"`
	Listed         int     `json:"listed"`
	LifetimePosts  int     `json:"lifetime_posts"`
	LifetimeViews  int     `json:"lifetime_views,omitempty"`
	NetFollowers   int     `json:"net_followers"`
	PostsInRange   int     `json:"posts_in_range"`
	Impressions    int     `json:"impressions"`
	Impressions30d int     `json:"impressions_30d"`
	Impressions90d int     `json:"impressions_90d"`
	Engagements    int     `json:"engagements"`
	Bookmarks      int     `json:"bookmarks"`
	EngagementRate float64 `json:"engagement_rate"`
	WatchHours     float64 `json:"watch_hours,omitempty"`
	WatchHours365d float64 `json:"watch_hours_365d,omitempty"`
	ShortsViews90d int     `json:"shorts_views_90d,omitempty"`
	RevenueBase    float64 `json:"revenue_base,omitempty"`
	RPM            float64 `json:"rpm,omitempty"`
	Monetized      *bool   `json:"monetized,omitempty"`
	LastDay        string  `json:"last_day,omitempty"`
}

// SocialDayPoint is one calendar day in the Brand trend series.
type SocialDayPoint struct {
	Day                  string             `json:"day"`
	Followers            *int               `json:"followers"`
	FollowersBySource    map[string]int     `json:"followers_by_source,omitempty"`
	NetFollowers         int                `json:"net_followers"`
	NetFollowersBySource map[string]int     `json:"net_followers_by_source,omitempty"`
	Following            *int               `json:"following"`
	Posts                int                `json:"posts"`
	Impressions          int                `json:"impressions"`
	ImpressionsBySource  map[string]int     `json:"impressions_by_source,omitempty"`
	Engagements          int                `json:"engagements"`
	Bookmarks            int                `json:"bookmarks"`
	Likes                int                `json:"likes"`
	Replies              int                `json:"replies"`
	Reposts              int                `json:"reposts"`
	EngagementRate       float64            `json:"engagement_rate"`
	WatchHours           float64            `json:"watch_hours"`
	WatchHoursBySource   map[string]float64 `json:"watch_hours_by_source,omitempty"`
	RevenueBase          float64            `json:"revenue_base"`
	RevenueBaseBySource  map[string]float64 `json:"revenue_base_by_source,omitempty"`
	ThumbnailImpressions int                `json:"thumbnail_impressions,omitempty"`
	ThumbnailCTR         float64            `json:"thumbnail_ctr,omitempty"`
}

// SocialPostRow is one post shown in the top/recent posts list.
type SocialPostRow struct {
	Source          string    `json:"source"`
	SourceName      string    `json:"source_name"`
	PostID          string    `json:"post_id"`
	Account         string    `json:"account"`
	Text            string    `json:"text,omitempty"`
	URL             string    `json:"url,omitempty"`
	Day             string    `json:"day"`
	PublishedAt     time.Time `json:"published_at"`
	Impressions     int       `json:"impressions"`
	Likes           int       `json:"likes"`
	Replies         int       `json:"replies"`
	Reposts         int       `json:"reposts"`
	Quotes          int       `json:"quotes"`
	Bookmarks       int       `json:"bookmarks"`
	Engagements     int       `json:"engagements"`
	EngagementRate  float64   `json:"engagement_rate"`
	DurationSeconds int       `json:"duration_seconds,omitempty"`
	WatchHours      float64   `json:"watch_hours,omitempty"`
	Breakout        bool      `json:"breakout"`
}

// SocialGoal tracks progress toward a platform's monetization eligibility gate.
type SocialGoal struct {
	Source     string  `json:"source"`
	SourceName string  `json:"source_name"`
	Account    string  `json:"account"`
	Program    string  `json:"program"`
	Metric     string  `json:"metric"` // "followers", "impressions_90d", etc.
	Current    int     `json:"current"`
	Target     int     `json:"target"`
	Progress   float64 `json:"progress"` // 0..1
	Met        bool    `json:"met"`
}
