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
	Account     string `json:"account"`
	AccountID   string `json:"account_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	URL         string `json:"url,omitempty"`
	Followers   int    `json:"followers"`
	Following   int    `json:"following"`
	Posts       int    `json:"posts"`
	Listed      int    `json:"listed,omitempty"`
}

// SocialPost is the payload of a KindSocialPost snapshot and a
// KindPostBreakout drop.
type SocialPost struct {
	PostID      string    `json:"post_id"`
	Account     string    `json:"account"`
	Text        string    `json:"text,omitempty"`
	URL         string    `json:"url,omitempty"`
	PublishedAt time.Time `json:"published_at"`
	Impressions int       `json:"impressions"`
	Likes       int       `json:"likes"`
	Replies     int       `json:"replies"`
	Reposts     int       `json:"reposts"`
	Quotes      int       `json:"quotes,omitempty"`
	Bookmarks   int       `json:"bookmarks,omitempty"`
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
	Account      string `json:"account"`
	URL          string `json:"url,omitempty"`
	Followers    int    `json:"followers"`
	NetFollowers int    `json:"net_followers"`
	Following    int    `json:"following"`
	Posts        int    `json:"posts"`
	Impressions  int    `json:"impressions"`
	Engagements  int    `json:"engagements"`
	Bookmarks    int    `json:"bookmarks"`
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
	Enabled  bool             `json:"enabled"`
	Product  string           `json:"product,omitempty"`
	From     string           `json:"from"`
	To       string           `json:"to"`
	Totals   SocialTotals     `json:"totals"`
	Accounts []SocialAccount  `json:"accounts"`
	Days     []SocialDayPoint `json:"days"`
	Posts    []SocialPostRow  `json:"posts"`
	Goals    []SocialGoal     `json:"goals"`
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
	Impressions90d   int     `json:"impressions_90d"`
	Engagements      int     `json:"engagements"`
	EngagementRate   float64 `json:"engagement_rate"`
	Likes            int     `json:"likes"`
	Replies          int     `json:"replies"`
	Reposts          int     `json:"reposts"`
	Quotes           int     `json:"quotes"`
	Bookmarks        int     `json:"bookmarks"`
	BreakoutPosts    int     `json:"breakout_posts"`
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
	NetFollowers   int     `json:"net_followers"`
	PostsInRange   int     `json:"posts_in_range"`
	Impressions    int     `json:"impressions"`
	Impressions90d int     `json:"impressions_90d"`
	Engagements    int     `json:"engagements"`
	Bookmarks      int     `json:"bookmarks"`
	EngagementRate float64 `json:"engagement_rate"`
	LastDay        string  `json:"last_day,omitempty"`
}

// SocialDayPoint is one calendar day in the Brand trend series.
type SocialDayPoint struct {
	Day            string  `json:"day"`
	Followers      *int    `json:"followers"`
	NetFollowers   int     `json:"net_followers"`
	Following      *int    `json:"following"`
	Posts          int     `json:"posts"`
	Impressions    int     `json:"impressions"`
	Engagements    int     `json:"engagements"`
	Bookmarks      int     `json:"bookmarks"`
	Likes          int     `json:"likes"`
	Replies        int     `json:"replies"`
	Reposts        int     `json:"reposts"`
	EngagementRate float64 `json:"engagement_rate"`
}

// SocialPostRow is one post shown in the top/recent posts list.
type SocialPostRow struct {
	Source         string    `json:"source"`
	SourceName     string    `json:"source_name"`
	PostID         string    `json:"post_id"`
	Account        string    `json:"account"`
	Text           string    `json:"text,omitempty"`
	URL            string    `json:"url,omitempty"`
	Day            string    `json:"day"`
	PublishedAt    time.Time `json:"published_at"`
	Impressions    int       `json:"impressions"`
	Likes          int       `json:"likes"`
	Replies        int       `json:"replies"`
	Reposts        int       `json:"reposts"`
	Quotes         int       `json:"quotes"`
	Bookmarks      int       `json:"bookmarks"`
	Engagements    int       `json:"engagements"`
	EngagementRate float64   `json:"engagement_rate"`
	Breakout       bool      `json:"breakout"`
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
