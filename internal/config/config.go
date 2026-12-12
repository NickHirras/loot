// Package config loads Loot's YAML configuration and applies LOOT_* env
// overrides on top of it.
package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

// DefaultPath is the config file used when --config is not given.
const DefaultPath = "loot.yaml"

// DefaultDisplayCurrency is the currency the vault reports in when none is set.
const DefaultDisplayCurrency = "USD"

// DefaultChestAutoOpenHours is how old a chest's day must be before Loot opens
// it without being asked.
const DefaultChestAutoOpenHours = 36

// DefaultSessionTTL is how long a built-in browser login cookie lasts.
const DefaultSessionTTL = 30 * 24 * time.Hour

// Demo mode defaults: a fixed seed so screenshots reproduce, real-time pace,
// and four months of history.
const (
	DefaultDemoSeed = 20260818
	DefaultDemoDays = 120
	DefaultDemoPace = 1.0
)

// Config is the whole of Loot's configuration.
type Config struct {
	// Listen is the HTTP bind address, e.g. ":8080".
	Listen string `yaml:"listen"`
	// DataDir holds the SQLite database (loot.db).
	DataDir string `yaml:"data_dir"`
	// RulesPath overrides the embedded rarity rules when non-empty.
	RulesPath string `yaml:"rules_path"`
	// DisplayCurrency is the currency every vault figure is converted into
	// (ISO 4217, e.g. "USD"). Events keep their original amount and currency;
	// amount_base is the converted copy.
	DisplayCurrency string `yaml:"display_currency"`
	// Language is the language the dashboard is served in: a BCP-47 tag
	// ("de", "pt-BR"), or empty — equivalently "auto" — to let each reader's
	// own browser decide. Only the tags Loot ships translations for are
	// honoured; anything else falls back to English, so this is not validated
	// here and a typo costs nothing but the language you asked for.
	Language string `yaml:"language"`
	// HomeCountry is where you are: the ISO 3166-1 alpha-2 code of the
	// Hearth's capital, the settlement every live drop arcs towards. Empty
	// means "the biggest settlement", which needs no configuring and is right
	// for most people.
	HomeCountry string `yaml:"home_country"`
	// Apps is the app scope: the canonical products you ship, and the raw app
	// names each source calls them. Every view can be narrowed to one of them.
	// Unmapped apps still appear, under whatever name their source reported.
	Apps Products `yaml:"apps"`

	FX      FX      `yaml:"fx"`
	Chest   Chest   `yaml:"chest"`
	Funnel  Funnel  `yaml:"funnel"`
	Auth    Auth    `yaml:"auth"`
	API     API     `yaml:"api"`
	AI      AI      `yaml:"ai"`
	Sources Sources `yaml:"sources"`
	Dev     Dev     `yaml:"dev"`
	Demo    Demo    `yaml:"demo"`

	// Since optionally overrides the first-run backfill floor for polling
	// sources (YYYY-MM-DD). Set from `loot serve --since`, not from YAML.
	Since string `yaml:"-"`
}

// FX configures currency conversion.
type FX struct {
	// Enabled defaults to true. False pins Loot to the exchange-rate snapshot
	// embedded in the binary and never calls out to the network.
	Enabled *bool `yaml:"enabled"`
}

// Chest configures the daily chest: the pile of drops a ledger day produces,
// held back so the morning arrives as one event instead of a hundred.
type Chest struct {
	// Enabled defaults to true. False publishes every drop immediately, chest
	// hint or not.
	Enabled *bool `yaml:"enabled"`
	// AutoOpenAfterHours opens a chest by itself once its day is that many
	// hours old, measured from midnight UTC of the chest's own day. Defaults
	// to 36 (so yesterday's chest springs open around noon today). 0 disables
	// auto-opening and waits for a click.
	AutoOpenAfterHours *int `yaml:"auto_open_after_hours"`
}

// Funnel configures the acquisition funnel: how the page names its stages and
// when it points something out. It has nothing to switch on; the page appears
// by itself once a funnel source has reported anything.
type Funnel struct {
	// ConversionLabel is your own name for the conversion the ad platform
	// counts ("Store button tap"). Empty uses the generic word.
	ConversionLabel string `yaml:"conversion_label"`
	// SiteEvent is the name of the website event, as your site analytics
	// reports it, to show as its own stage. Empty leaves the stage out.
	SiteEvent string      `yaml:"site_event"`
	Notes     FunnelNotes `yaml:"notes"`
}

// FunnelNotes are the thresholds behind the funnel's notes. Every note is a
// plain observation about the numbers; these only decide when one is worth
// saying.
type FunnelNotes struct {
	// SpendWithoutConversion is how much (display currency) a tracked ad may
	// spend with no conversion before the page mentions it. Defaults to 20.
	SpendWithoutConversion float64 `yaml:"spend_without_conversion"`
	// ConcentrationPct is the share of spend (percent) one ad must take, out
	// of three or more, before the page says so. Defaults to 80.
	ConcentrationPct float64 `yaml:"concentration_pct"`
	// CheckpointSpend is a total spend in the range at which the page
	// compares the conversion rate against MinConversionsPer100Views.
	// 0 (the default) leaves that check off.
	CheckpointSpend float64 `yaml:"checkpoint_spend"`
	// MinConversionsPer100Views is the conversion rate the checkpoint
	// compares against. Defaults to 2.
	MinConversionsPer100Views float64 `yaml:"min_conversions_per_100_views"`
}

// Funnel defaults. They are deliberately quiet: a note that fires every day
// stops being read.
const (
	DefaultFunnelSpendWithoutConversion    = 20
	DefaultFunnelConcentrationPct          = 80
	DefaultFunnelMinConversionsPer100Views = 2
)

// Sources holds per-source configuration.
type Sources struct {
	RevenueCat RevenueCat `yaml:"revenuecat"`
	Flathub    Flathub    `yaml:"flathub"`
	AppStore   AppStore   `yaml:"appstore"`
	GooglePlay GooglePlay `yaml:"googleplay"`
	// Quest 7 sources.
	MicrosoftStore MicrosoftStore `yaml:"microsoftstore"`
	Snapcraft      Snapcraft      `yaml:"snapcraft"`
	GitHub         GitHub         `yaml:"github"`
	Webhook        Webhook        `yaml:"webhook"`
	// Quest 3 sources: the three ways crashes reach Loot and become bosses.
	PlayVitals PlayVitals `yaml:"playvitals"`
	Sentry     Sentry     `yaml:"sentry"`
	Crash      Crash      `yaml:"crash"`
	// The acquisition funnel's sources: what ads cost and how far people got.
	MetaAds             MetaAds             `yaml:"metaads"`
	CloudflareAnalytics CloudflareAnalytics `yaml:"cloudflareanalytics"`
	// Active-user analytics (Firebase / GA4 Data API).
	GoogleAnalytics GoogleAnalytics `yaml:"googleanalytics"`
	// Personal brand & social platforms.
	X         X         `yaml:"x"`
	Instagram Instagram `yaml:"instagram"`
	Facebook  Facebook  `yaml:"facebook"`
	YouTube   YouTube   `yaml:"youtube"`
	Threads   Threads   `yaml:"threads"`
	TikTok    TikTok    `yaml:"tiktok"`
}

// GoogleAnalytics configures the Google Analytics 4 (Firebase Analytics) Data
// API source: rolling active users per app, platform, and country.
type GoogleAnalytics struct {
	// ServiceAccountJSONPath points at a Google service-account key file
	// granted Viewer access to each GA4 property. When empty, falls back to
	// sources.googleplay.service_account_json_path so one key can serve Play,
	// Vitals and GA4.
	ServiceAccountJSONPath string `yaml:"service_account_json_path"`
	// Properties lists the GA4 properties to poll.
	Properties []GoogleAnalyticsProperty `yaml:"properties"`
	// WindowDays selects the rolling active-user metric: 7 (active7DayUsers)
	// or 28 (active28DayUsers, the default).
	WindowDays int `yaml:"window_days"`
	// BackfillDays limits how far back the first run reads. Defaults to 30.
	BackfillDays int `yaml:"backfill_days"`
	// PollInterval overrides the default 6h polling interval.
	PollInterval time.Duration `yaml:"poll_interval"`
}

// GoogleAnalyticsProperty maps one GA4 property to a Loot app.
type GoogleAnalyticsProperty struct {
	// PropertyID is the numeric GA4 property ID (e.g. "456789012"). A leading
	// "properties/" prefix is accepted and stripped.
	PropertyID string `yaml:"property_id"`
	// App is the app name emitted on audience events (resolved through `apps:`).
	App string `yaml:"app"`
	// Platforms optionally restricts which GA4 platforms count (e.g. ["iOS"]
	// or ["iOS", "Android"]). Empty reads all platforms on the property.
	Platforms []string `yaml:"platforms"`
	// FeatureEvents optionally tracks daily active users by GA4 event name.
	FeatureEvents []string `yaml:"feature_events"`
	// MetaAttribution reads opt-in Android acquisition data for Meta ad IDs.
	MetaAttribution bool `yaml:"meta_attribution"`
}

// MetaAds configures the Meta (Facebook and Instagram) ads source: per-ad
// daily delivery from the Marketing API. See docs/sources/metaads.md.
type MetaAds struct {
	// AccessToken is a token with the ads_read permission. Prefer
	// AccessTokenPath so the secret stays out of the config file.
	AccessToken string `yaml:"access_token"`
	// AccessTokenPath is a file holding the token and nothing else. It wins
	// over AccessToken when both are set.
	AccessTokenPath string `yaml:"access_token_path"`
	// AdAccountID is the ad account to read, with or without the act_ prefix.
	AdAccountID string `yaml:"ad_account_id"`
	// App is the app these ads sell: the name their events are filed under,
	// resolved through `apps:` like every other source's.
	App string `yaml:"app"`
	// PixelID turns on per-event daily counts from that pixel. Optional.
	PixelID string `yaml:"pixel_id"`
	// ConversionActions are the insights action types that count as "the
	// conversion" on the funnel. Empty means conversions are not credited.
	ConversionActions []string `yaml:"conversion_actions"`
	// APIVersion pins the Graph API version. Empty uses the source's default.
	APIVersion   string        `yaml:"api_version"`
	BackfillDays int           `yaml:"backfill_days"`
	LookbackDays int           `yaml:"lookback_days"`
	PollInterval time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the source has enough to start.
func (m MetaAds) Configured() bool {
	return (m.AccessToken != "" || m.AccessTokenPath != "") && m.AdAccountID != "" && m.App != ""
}

// CloudflareAnalytics configures the tracked-link source: one SQL query
// against the Workers Analytics Engine. See
// docs/sources/cloudflareanalytics.md.
type CloudflareAnalytics struct {
	// APIToken needs Account Analytics: Read and nothing else. Prefer
	// APITokenPath so the secret stays out of the config file.
	APIToken string `yaml:"api_token"`
	// APITokenPath is a file holding the token and nothing else. It wins over
	// APIToken when both are set.
	APITokenPath string `yaml:"api_token_path"`
	AccountID    string `yaml:"account_id"`
	// App is the app the links lead to.
	App string `yaml:"app"`
	// SQL must return three columns: day, label and n. It may return a
	// fourth, event.
	SQL string `yaml:"sql"`
	// VisitEvent names the event that is the visit itself, for a query whose
	// every row carries an event ("view", say).
	VisitEvent   string        `yaml:"visit_event"`
	PollInterval time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the source has enough to start.
func (c CloudflareAnalytics) Configured() bool {
	return (c.APIToken != "" || c.APITokenPath != "") && c.AccountID != "" && c.App != "" && strings.TrimSpace(c.SQL) != ""
}

// X configures the X (Twitter) API v2 personal-brand source: profile metrics
// (followers, following, post count, listed) and recent posts' public metrics
// (impressions, bookmarks, likes, replies, reposts).
type X struct {
	// BearerToken is an App-level Bearer Token from the X Developer Console.
	// Prefer BearerTokenPath so the secret stays out of loot.yaml.
	BearerToken     string `yaml:"bearer_token"`
	BearerTokenPath string `yaml:"bearer_token_path"`
	// Accounts lists the X handles to watch (with or without leading @).
	Accounts []string `yaml:"accounts"`
	// TrackPosts controls whether recent posts' metrics (impressions,
	// bookmarks, breakouts) are fetched alongside profile counts. Defaults to true.
	TrackPosts *bool `yaml:"track_posts"`
	// PostWindowDays is how many trailing days of posts to refresh on each poll.
	// Defaults to 14.
	PostWindowDays int `yaml:"post_window_days"`
	// MaxPostsPerPoll caps how many posts are fetched per account per poll
	// (5..100, default 25) to keep pay-per-use API costs tiny.
	MaxPostsPerPoll int `yaml:"max_posts_per_poll"`
	// BreakoutImpressions and BreakoutBookmarks set the thresholds for minting
	// a post_breakout drop. Zero uses the defaults (10,000 impressions / 50 bookmarks).
	BreakoutImpressions int           `yaml:"breakout_impressions"`
	BreakoutBookmarks   int           `yaml:"breakout_bookmarks"`
	PollInterval        time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the X source has enough to start.
func (x X) Configured() bool {
	return (x.BearerToken != "" || x.BearerTokenPath != "") && len(x.Accounts) > 0
}

// SocialTarget is one account or page entry under sources.instagram.accounts
// or sources.facebook.pages. In YAML it can be written as a plain string
// ("17841400123456789" or "me") or as a mapping with per-account credentials
// so personal and business accounts with different tokens live side by side.
type SocialTarget struct {
	ID              string `yaml:"id"`
	AccessToken     string `yaml:"access_token,omitempty"`
	AccessTokenPath string `yaml:"access_token_path,omitempty"`
	BaseURL         string `yaml:"base_url,omitempty"`
}

// UnmarshalYAML accepts either a bare scalar ID or a full SocialTarget mapping.
func (t *SocialTarget) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var s string
		if err := value.Decode(&s); err != nil {
			return err
		}
		t.ID = strings.TrimSpace(s)
		return nil
	}
	type plain SocialTarget
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*t = SocialTarget(p)
	t.ID = strings.TrimSpace(t.ID)
	t.AccessToken = strings.TrimSpace(t.AccessToken)
	t.AccessTokenPath = strings.TrimSpace(t.AccessTokenPath)
	t.BaseURL = strings.TrimSpace(t.BaseURL)
	return nil
}

// HasOwnToken reports whether this target specifies its own access token.
func (t SocialTarget) HasOwnToken() bool {
	return strings.TrimSpace(t.AccessToken) != "" || strings.TrimSpace(t.AccessTokenPath) != ""
}

// Instagram configures the Instagram Graph API personal-brand source: profile
// counts (followers, following, posts) and recent posts/Reels performance
// (views, saves, likes, comments, shares). See docs/sources/instagram.md.
type Instagram struct {
	// AccessToken is the default Meta Business System User / Page token
	// (graph.facebook.com) or Instagram Login token starting with "IG"
	// (graph.instagram.com). Prefer AccessTokenPath so the secret stays out of
	// loot.yaml. When both AccessToken and AccessTokenPath are empty, Loot
	// falls back to sources.metaads.access_token(_path) so one Meta Business
	// system user token can serve Meta Ads, Instagram, and Facebook together.
	// Individual entries in Accounts may also set their own token.
	AccessToken     string `yaml:"access_token"`
	AccessTokenPath string `yaml:"access_token_path"`
	// Accounts lists the Instagram Professional Accounts to watch: either bare
	// numeric Account IDs / "me", or objects with per-account access_token(_path).
	Accounts []SocialTarget `yaml:"accounts"`
	// APIVersion pins the Graph API version (e.g. "v27.0"). Empty uses the
	// source's default.
	APIVersion string `yaml:"api_version"`
	// BaseURL optionally overrides the Graph API host. Empty picks
	// graph.instagram.com for "IG"-prefixed tokens and graph.facebook.com
	// otherwise.
	BaseURL string `yaml:"base_url"`
	// TrackPosts controls whether recent posts/Reels metrics (views, saves,
	// shares, breakouts) are fetched alongside profile counts. Defaults to true.
	TrackPosts *bool `yaml:"track_posts"`
	// PostWindowDays is how many trailing days of posts to refresh on each poll.
	// Defaults to 14.
	PostWindowDays int `yaml:"post_window_days"`
	// MaxPostsPerPoll caps how many posts are fetched per account per poll
	// (1..100, default 25).
	MaxPostsPerPoll int `yaml:"max_posts_per_poll"`
	// BreakoutImpressions and BreakoutBookmarks set the thresholds for minting
	// a post_breakout drop (views and saves). Zero uses the defaults (10,000 / 50).
	BreakoutImpressions int           `yaml:"breakout_impressions"`
	BreakoutBookmarks   int           `yaml:"breakout_bookmarks"`
	PollInterval        time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the Instagram source itself has credentials and
// accounts configured. Use Config.InstagramConfigured to also allow reusing
// sources.metaads's access token.
func (ig Instagram) Configured() bool {
	if len(ig.Accounts) == 0 {
		return false
	}
	if ig.AccessToken != "" || ig.AccessTokenPath != "" {
		return true
	}
	for _, a := range ig.Accounts {
		if a.HasOwnToken() {
			return true
		}
	}
	return false
}

// Facebook configures the Facebook Pages Graph API personal-brand source:
// Page follower counts and recent published posts' performance (views via
// post_media_view, reactions, comments, shares). See docs/sources/facebook.md.
type Facebook struct {
	// AccessToken is the default Meta Business System User token (Loot resolves
	// per-Page tokens via /me/accounts automatically) or Page Access Token.
	// Prefer AccessTokenPath so the secret stays out of loot.yaml. When empty,
	// falls back to sources.metaads.access_token(_path). Individual entries in
	// Pages may also set their own token.
	AccessToken     string `yaml:"access_token"`
	AccessTokenPath string `yaml:"access_token_path"`
	// Pages lists the Facebook Pages to watch: either bare numeric Page IDs or
	// objects with per-page access_token(_path).
	Pages []SocialTarget `yaml:"pages"`
	// APIVersion pins the Graph API version (e.g. "v27.0"). Empty uses the
	// source's default.
	APIVersion string `yaml:"api_version"`
	// BaseURL optionally overrides graph.facebook.com.
	BaseURL string `yaml:"base_url"`
	// TrackPosts controls whether recent published posts and their views are
	// fetched alongside Page follower counts. Defaults to true.
	TrackPosts *bool `yaml:"track_posts"`
	// PostWindowDays is how many trailing days of posts to refresh on each poll.
	// Defaults to 14.
	PostWindowDays int `yaml:"post_window_days"`
	// MaxPostsPerPoll caps how many posts are fetched per Page per poll
	// (1..100, default 25).
	MaxPostsPerPoll int `yaml:"max_posts_per_poll"`
	// BreakoutImpressions sets the views threshold for minting a post_breakout
	// drop. Zero uses the default (10,000 views).
	BreakoutImpressions int           `yaml:"breakout_impressions"`
	PollInterval        time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the Facebook source itself has credentials and
// pages configured. Use Config.FacebookConfigured to also allow reusing
// sources.metaads's access token.
func (fb Facebook) Configured() bool {
	if len(fb.Pages) == 0 {
		return false
	}
	if fb.AccessToken != "" || fb.AccessTokenPath != "" {
		return true
	}
	for _, p := range fb.Pages {
		if p.HasOwnToken() {
			return true
		}
	}
	return false
}

// YouTubeChannel is one channel entry under sources.youtube.channels. In YAML
// it can be written as a plain string ("mine", "@handle", or "UC...") or as a
// mapping with per-channel OAuth refresh token or API key credentials so
// multiple Google accounts / Brand Accounts live side by side.
type YouTubeChannel struct {
	ID               string `yaml:"id"`
	RefreshToken     string `yaml:"refresh_token,omitempty"`
	RefreshTokenPath string `yaml:"refresh_token_path,omitempty"`
	APIKey           string `yaml:"api_key,omitempty"`
	APIKeyPath       string `yaml:"api_key_path,omitempty"`
	TrackRevenue     *bool  `yaml:"track_revenue,omitempty"`
	TrackReach       *bool  `yaml:"track_reach,omitempty"`
}

// UnmarshalYAML accepts either a bare scalar channel identifier or a full
// YouTubeChannel mapping.
func (c *YouTubeChannel) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var s string
		if err := value.Decode(&s); err != nil {
			return err
		}
		c.ID = strings.TrimSpace(s)
		return nil
	}
	type plain YouTubeChannel
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*c = YouTubeChannel(p)
	c.ID = strings.TrimSpace(c.ID)
	c.RefreshToken = strings.TrimSpace(c.RefreshToken)
	c.RefreshTokenPath = strings.TrimSpace(c.RefreshTokenPath)
	c.APIKey = strings.TrimSpace(c.APIKey)
	c.APIKeyPath = strings.TrimSpace(c.APIKeyPath)
	return nil
}

// HasOwnRefreshToken reports whether this channel specifies its own OAuth refresh token.
func (c YouTubeChannel) HasOwnRefreshToken() bool {
	return strings.TrimSpace(c.RefreshToken) != "" || strings.TrimSpace(c.RefreshTokenPath) != ""
}

// HasOwnAPIKey reports whether this channel specifies its own public Data API key.
func (c YouTubeChannel) HasOwnAPIKey() bool {
	return strings.TrimSpace(c.APIKey) != "" || strings.TrimSpace(c.APIKeyPath) != ""
}

// YouTube configures the YouTube Data API v3 + YouTube Analytics API v2
// source: channel subscribers, daily views, watch hours, YPP eligibility
// progress (500/1k subs, 3k/4k watch hours in 365d, Shorts views in 90d),
// recent video performance & breakouts, and optional YPP monetization revenue
// (estimatedRevenue, AdSense + YouTube Premium, CPM/RPM).
// See docs/sources/youtube.md.
type YouTube struct {
	// ClientID and ClientSecret identify your Google Cloud OAuth 2.0 client
	// (Desktop app recommended). Required when using OAuth refresh tokens for
	// Analytics & monetization; unnecessary for public API-key-only channels.
	ClientID         string `yaml:"client_id"`
	ClientIDPath     string `yaml:"client_id_path"`
	ClientSecret     string `yaml:"client_secret"`
	ClientSecretPath string `yaml:"client_secret_path"`
	// RefreshToken is the default OAuth 2.0 refresh token for channels that do
	// not set their own. Generate one per Google/Brand Account with
	// `loot auth youtube`.
	RefreshToken     string `yaml:"refresh_token"`
	RefreshTokenPath string `yaml:"refresh_token_path"`
	// APIKey is an optional YouTube Data API v3 key for public-only channels
	// (subscribers, lifetime views, video count, recent uploads — no Analytics
	// watch hours or revenue).
	APIKey     string `yaml:"api_key"`
	APIKeyPath string `yaml:"api_key_path"`
	// Channels lists the YouTube channels to watch: bare strings ("mine",
	// "@handle", "UC...") or objects with per-channel refresh_token(_path) /
	// api_key(_path).
	Channels []YouTubeChannel `yaml:"channels"`
	// Currency overrides the reporting currency requested from YouTube
	// Analytics Monetary API (e.g. "USD", "EUR"). Empty defaults to "USD".
	Currency string `yaml:"currency"`
	// TrackPosts controls whether recent uploads are fetched for Top Posts and
	// breakout video drops. Defaults to true.
	TrackPosts *bool `yaml:"track_posts"`
	// TrackRevenue controls whether YouTube Analytics Monetary API is polled
	// for OAuth channels. Defaults to true (HTTP 403 on non-monetized channels
	// is handled gracefully).
	TrackRevenue *bool `yaml:"track_revenue"`
	// TrackReach controls whether the YouTube Reporting API
	// (`channel_reach_basic_a1` bulk CSV job) is polled for thumbnail
	// impressions and CTR on OAuth channels. Defaults to true (HTTP 403 when
	// the Reporting API is not enabled is handled gracefully).
	TrackReach *bool `yaml:"track_reach"`
	// PostWindowDays is how many trailing days of uploaded videos to refresh
	// each poll. Defaults to 30.
	PostWindowDays int `yaml:"post_window_days"`
	// MaxPostsPerPoll caps uploaded videos checked per channel per poll
	// (1..50, default 25).
	MaxPostsPerPoll int `yaml:"max_posts_per_poll"`
	// BreakoutViews sets the views threshold for minting a post_breakout drop.
	// Zero uses the default (10,000 views).
	BreakoutViews int `yaml:"breakout_views"`
	// BackfillDays limits how many days of Analytics history are fetched on
	// first run (1..365, default 90).
	BackfillDays int           `yaml:"backfill_days"`
	PollInterval time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the YouTube source has at least one channel and
// either OAuth credentials or a Data API key.
func (yt YouTube) Configured() bool {
	if len(yt.Channels) == 0 {
		return false
	}
	hasOAuthClient := (yt.ClientID != "" || yt.ClientIDPath != "") &&
		(yt.ClientSecret != "" || yt.ClientSecretPath != "")
	hasDefaultOAuth := hasOAuthClient && (yt.RefreshToken != "" || yt.RefreshTokenPath != "")
	hasDefaultKey := yt.APIKey != "" || yt.APIKeyPath != ""
	if hasDefaultOAuth || hasDefaultKey {
		return true
	}
	for _, ch := range yt.Channels {
		if (hasOAuthClient && ch.HasOwnRefreshToken()) || ch.HasOwnAPIKey() {
			return true
		}
	}
	return false
}

// Threads configures the Meta Threads API personal-brand source
// (graph.threads.net): daily follower counts and recent posts' insights
// (views, likes, replies, reposts, quotes, shares). See docs/sources/threads.md.
type Threads struct {
	// AccessToken is the default long-lived Threads user access token
	// (threads_basic + threads_manage_insights). Prefer AccessTokenPath so the
	// secret stays out of loot.yaml. Individual entries in Accounts may also
	// set their own token.
	AccessToken     string `yaml:"access_token"`
	AccessTokenPath string `yaml:"access_token_path"`
	// Accounts lists the Threads accounts to watch: either bare "me" / numeric
	// Threads user IDs, or objects with per-account access_token(_path).
	Accounts []SocialTarget `yaml:"accounts"`
	// APIVersion pins the Threads API version (default "v1.0").
	APIVersion string `yaml:"api_version"`
	// BaseURL optionally overrides https://graph.threads.net.
	BaseURL string `yaml:"base_url"`
	// TrackPosts controls whether recent threads and their insights are fetched
	// alongside follower counts. Defaults to true.
	TrackPosts *bool `yaml:"track_posts"`
	// PostWindowDays is how many trailing days of posts to refresh on each poll.
	// Defaults to 14.
	PostWindowDays int `yaml:"post_window_days"`
	// MaxPostsPerPoll caps how many posts are fetched per account per poll
	// (1..100, default 25).
	MaxPostsPerPoll int `yaml:"max_posts_per_poll"`
	// BreakoutImpressions sets the views threshold for minting a post_breakout
	// drop. Zero uses the default (10,000 views).
	BreakoutImpressions int           `yaml:"breakout_impressions"`
	PollInterval        time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the Threads source has at least one account and
// credentials configured.
func (th Threads) Configured() bool {
	if len(th.Accounts) == 0 {
		return false
	}
	if strings.TrimSpace(th.AccessToken) != "" || strings.TrimSpace(th.AccessTokenPath) != "" {
		return true
	}
	for _, a := range th.Accounts {
		if a.HasOwnToken() {
			return true
		}
	}
	return false
}

// TikTokAccount is one account entry under sources.tiktok.accounts. In YAML it
// can be written as a bare scalar label ("personal") or a mapping with
// per-account OAuth tokens and optional app credentials.
type TikTokAccount struct {
	ID               string `yaml:"id"`
	AccessToken      string `yaml:"access_token,omitempty"`
	AccessTokenPath  string `yaml:"access_token_path,omitempty"`
	RefreshToken     string `yaml:"refresh_token,omitempty"`
	RefreshTokenPath string `yaml:"refresh_token_path,omitempty"`
	ClientKey        string `yaml:"client_key,omitempty"`
	ClientKeyPath    string `yaml:"client_key_path,omitempty"`
	ClientSecret     string `yaml:"client_secret,omitempty"`
	ClientSecretPath string `yaml:"client_secret_path,omitempty"`
	BaseURL          string `yaml:"base_url,omitempty"`
}

// UnmarshalYAML accepts either a bare scalar ID or a full TikTokAccount mapping.
func (a *TikTokAccount) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var s string
		if err := value.Decode(&s); err != nil {
			return err
		}
		a.ID = strings.TrimSpace(s)
		return nil
	}
	type plain TikTokAccount
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*a = TikTokAccount(p)
	a.ID = strings.TrimSpace(a.ID)
	a.AccessToken = strings.TrimSpace(a.AccessToken)
	a.AccessTokenPath = strings.TrimSpace(a.AccessTokenPath)
	a.RefreshToken = strings.TrimSpace(a.RefreshToken)
	a.RefreshTokenPath = strings.TrimSpace(a.RefreshTokenPath)
	a.ClientKey = strings.TrimSpace(a.ClientKey)
	a.ClientKeyPath = strings.TrimSpace(a.ClientKeyPath)
	a.ClientSecret = strings.TrimSpace(a.ClientSecret)
	a.ClientSecretPath = strings.TrimSpace(a.ClientSecretPath)
	a.BaseURL = strings.TrimSpace(a.BaseURL)
	return nil
}

// HasOwnCredentials reports whether this account specifies its own access or
// refresh token.
func (a TikTokAccount) HasOwnCredentials() bool {
	return strings.TrimSpace(a.AccessToken) != "" ||
		strings.TrimSpace(a.AccessTokenPath) != "" ||
		strings.TrimSpace(a.RefreshToken) != "" ||
		strings.TrimSpace(a.RefreshTokenPath) != ""
}

// TikTok configures the TikTok Display API v2 personal-brand source
// (open.tiktokapis.com): profile counts (followers, following, videos) and
// recent videos' metrics (views, likes, comments, shares), with automatic
// OAuth2 refresh-token rotation persisted in SQLite. See docs/sources/tiktok.md.
type TikTok struct {
	// ClientKey and ClientSecret are your TikTok Developer Portal app
	// credentials, required when using refresh_token(_path) for automatic
	// access-token renewal (TikTok access tokens expire after 24 hours).
	ClientKey        string `yaml:"client_key"`
	ClientKeyPath    string `yaml:"client_key_path"`
	ClientSecret     string `yaml:"client_secret"`
	ClientSecretPath string `yaml:"client_secret_path"`
	// AccessToken is an optional default user access token (for single-account
	// setups or externally managed tokens).
	AccessToken     string `yaml:"access_token"`
	AccessTokenPath string `yaml:"access_token_path"`
	// RefreshToken is the default user refresh token (used with ClientKey +
	// ClientSecret so Loot renews 24h access tokens automatically and persists
	// TikTok's rotated refresh tokens).
	RefreshToken     string `yaml:"refresh_token"`
	RefreshTokenPath string `yaml:"refresh_token_path"`
	// Accounts optionally lists multiple TikTok accounts (each with its own
	// refresh_token or access_token). Leave empty when tracking a single
	// account with the top-level credentials above.
	Accounts []TikTokAccount `yaml:"accounts"`
	// BaseURL optionally overrides https://open.tiktokapis.com.
	BaseURL string `yaml:"base_url"`
	// TrackPosts controls whether recent videos and their metrics are fetched
	// alongside profile counts. Defaults to true.
	TrackPosts *bool `yaml:"track_posts"`
	// PostWindowDays is how many trailing days of videos to refresh on each poll.
	// Defaults to 14.
	PostWindowDays int `yaml:"post_window_days"`
	// MaxPostsPerPoll caps how many videos are fetched per account per poll
	// (1..100, default 25).
	MaxPostsPerPoll int `yaml:"max_posts_per_poll"`
	// BreakoutImpressions sets the views threshold for minting a post_breakout
	// drop. Zero uses the default (10,000 views).
	BreakoutImpressions int           `yaml:"breakout_impressions"`
	PollInterval        time.Duration `yaml:"poll_interval"`
}

// Configured reports whether the TikTok source has usable credentials for at
// least one account.
func (tt TikTok) Configured() bool {
	hasDefaultAccess := strings.TrimSpace(tt.AccessToken) != "" || strings.TrimSpace(tt.AccessTokenPath) != ""
	hasDefaultClient := (strings.TrimSpace(tt.ClientKey) != "" || strings.TrimSpace(tt.ClientKeyPath) != "") &&
		(strings.TrimSpace(tt.ClientSecret) != "" || strings.TrimSpace(tt.ClientSecretPath) != "")
	hasDefaultRefresh := hasDefaultClient && (strings.TrimSpace(tt.RefreshToken) != "" || strings.TrimSpace(tt.RefreshTokenPath) != "")

	if len(tt.Accounts) == 0 {
		return hasDefaultAccess || hasDefaultRefresh
	}
	if hasDefaultAccess || hasDefaultRefresh {
		return true
	}
	for _, a := range tt.Accounts {
		if strings.TrimSpace(a.AccessToken) != "" || strings.TrimSpace(a.AccessTokenPath) != "" {
			return true
		}
		hasAcctRefresh := strings.TrimSpace(a.RefreshToken) != "" || strings.TrimSpace(a.RefreshTokenPath) != ""
		hasAcctKey := strings.TrimSpace(a.ClientKey) != "" || strings.TrimSpace(a.ClientKeyPath) != "" ||
			strings.TrimSpace(tt.ClientKey) != "" || strings.TrimSpace(tt.ClientKeyPath) != ""
		hasAcctSecret := strings.TrimSpace(a.ClientSecret) != "" || strings.TrimSpace(a.ClientSecretPath) != "" ||
			strings.TrimSpace(tt.ClientSecret) != "" || strings.TrimSpace(tt.ClientSecretPath) != ""
		if hasAcctRefresh && hasAcctKey && hasAcctSecret {
			return true
		}
	}
	return false
}

// Secret returns the secret a source should use: the trimmed contents of path
// when one is set, otherwise inline. A token file exists so a secret never
// has to sit in the same file as everything else, and a trailing newline in
// it is an editor's habit, not part of the token.
func Secret(inline, path string) (string, error) {
	if path == "" {
		return strings.TrimSpace(inline), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// PlayVitals configures the Android vitals source: daily crash and ANR counts
// per app version, read from the Google Play Developer Reporting API.
//
// It deliberately has no credentials of its own. The same service-account key
// that reads the Play reporting bucket can read vitals, so pointing Loot at
// two key files for one Play Console account would be a configuration trap
// rather than a feature; sources.googleplay.service_account_json_path is the
// one place a Play credential lives.
type PlayVitals struct {
	// Enabled turns the source on. It is off by default because it needs an
	// extra API enabled in the Cloud project and an extra Play Console grant.
	Enabled bool `yaml:"enabled"`
	// Packages are the package names to watch. Empty falls back to
	// sources.googleplay.packages, which is usually the same list.
	Packages []string `yaml:"packages"`
	// BackfillDays limits how far back the first run reads. Defaults to 30 —
	// enough for a 28-day baseline to exist on the first poll.
	BackfillDays int `yaml:"backfill_days"`
}

// Sentry configures the webhook receiver at /hooks/sentry. Loot verifies the
// Sentry-Hook-Signature header against the internal integration's client
// secret, so an unset secret means an unverified endpoint.
type Sentry struct {
	// Enabled mounts the receiver. Defaults to false.
	Enabled bool `yaml:"enabled"`
	// ClientSecret is the "Client Secret" of the Sentry internal integration
	// that sends the webhooks.
	ClientSecret string `yaml:"client_secret"`
}

// Crash configures the generic crash receiver at /hooks/crash: the escape
// hatch for every crash reporter that is not Play vitals or Sentry, including
// the Firebase Cloud Function relay for Crashlytics alerts.
type Crash struct {
	// Enabled mounts the receiver. Defaults to false.
	Enabled bool `yaml:"enabled"`
	// Secret, when set, is required as `Authorization: Bearer <secret>`.
	Secret string `yaml:"secret"`
	// Apps maps RevenueCat app ids ("app1234abcd") to display names.
	Apps map[string]string `yaml:"apps"`
	// IncludeSandbox lets SANDBOX events mint drops and settlements. Default
	// false: sandbox events are stored silently so the webhook visibly works.
	IncludeSandbox bool `yaml:"include_sandbox"`
}

// MicrosoftStore configures the Partner Center analytics source (Microsoft
// Store analytics API). It authenticates as an Azure AD application that has
// been associated with the Partner Center account.
type MicrosoftStore struct {
	// TenantID is the Azure AD tenant of the app registration.
	TenantID string `yaml:"tenant_id"`
	// ClientID is the app registration's application (client) id.
	ClientID string `yaml:"client_id"`
	// ClientSecret is a client secret for the app registration.
	ClientSecret string `yaml:"client_secret"`
	// Apps optionally restricts ingest to these Store IDs (e.g. 9NBLGGH4R315).
	Apps []string `yaml:"apps"`
	// BackfillDays limits how far back the first run reads. Defaults to 30.
	BackfillDays int `yaml:"backfill_days"`
}

// Configured reports whether every field the source cannot run without is set.
func (m MicrosoftStore) Configured() bool {
	return m.TenantID != "" && m.ClientID != "" && m.ClientSecret != ""
}

// Snapcraft configures the Snap Store metrics source. Authentication uses an
// exported login (macaroon) from `snapcraft export-login`.
type Snapcraft struct {
	// Snaps lists the snap names to watch.
	Snaps []string `yaml:"snaps"`
	// LoginPath points at the file produced by `snapcraft export-login <file>`.
	LoginPath string `yaml:"login_path"`
	// BackfillDays limits how far back the first run reads. Defaults to 30.
	BackfillDays int `yaml:"backfill_days"`
}

// Configured reports whether the source can run.
func (s Snapcraft) Configured() bool { return len(s.Snaps) > 0 && s.LoginPath != "" }

// GitHub configures the GitHub source: polling stars/issues/releases for the
// listed repositories, and optionally receiving GitHub webhooks at
// /hooks/github for real-time drops.
type GitHub struct {
	// Repos lists "owner/name" repositories to watch.
	Repos []string `yaml:"repos"`
	// Token is a personal access token (public repos work without one, at a
	// lower rate limit).
	Token string `yaml:"token"`
	// WebhookSecret, when set, verifies X-Hub-Signature-256 on /hooks/github.
	WebhookSecret string `yaml:"webhook_secret"`
	// BackfillDays limits how far back the first run reads. Defaults to 30.
	BackfillDays int `yaml:"backfill_days"`
}

// Configured reports whether the source can run.
func (g GitHub) Configured() bool { return len(g.Repos) > 0 }

// Webhook configures the generic webhook receiver at /hooks/webhook, so any
// script or service can post drops.
type Webhook struct {
	// Enabled mounts the receiver. Defaults to false.
	Enabled bool `yaml:"enabled"`
	// Secret, when set, is required as `Authorization: Bearer <secret>`.
	Secret string `yaml:"secret"`
	// Apps maps RevenueCat app ids ("app1234abcd") to display names.
	Apps map[string]string `yaml:"apps"`
	// IncludeSandbox lets SANDBOX events mint drops and settlements. Default
	// false: sandbox events are stored silently so the webhook visibly works.
	IncludeSandbox bool `yaml:"include_sandbox"`
}

// AppStore configures the App Store Connect sales-report source. Loot needs an
// App Store Connect API key with the Sales and Reports role, plus the vendor
// number from App Store Connect > Payments and Financial Reports.
type AppStore struct {
	// KeyID is the API key identifier, e.g. "2X9R4HXF34".
	KeyID string `yaml:"key_id"`
	// IssuerID is the team's issuer UUID.
	IssuerID string `yaml:"issuer_id"`
	// PrivateKeyPath points at the downloaded AuthKey_<KeyID>.p8 file.
	PrivateKeyPath string `yaml:"private_key_path"`
	// VendorNumber identifies whose sales to fetch, e.g. "80123456".
	VendorNumber string `yaml:"vendor_number"`
	// Apps optionally restricts ingest to these Apple IDs (the numeric app
	// ids). Empty means every app in the report.
	Apps []string `yaml:"apps"`
	// BackfillDays limits how far back the first run reads. Defaults to 30.
	BackfillDays int `yaml:"backfill_days"`
	// Optional App Manager / Admin API key for reading customerReviews and
	// listing apps via GET /v1/apps. ReviewsIssuerID defaults to IssuerID.
	ReviewsKeyID          string `yaml:"reviews_key_id"`
	ReviewsIssuerID       string `yaml:"reviews_issuer_id"`
	ReviewsPrivateKeyPath string `yaml:"reviews_private_key_path"`
}

// ReviewsConfigured reports whether an App Manager / Admin key is configured
// for App Store Connect customer reviews.
func (a AppStore) ReviewsConfigured() bool {
	issuer := a.ReviewsIssuerID
	if issuer == "" {
		issuer = a.IssuerID
	}
	return a.ReviewsKeyID != "" && issuer != "" && a.ReviewsPrivateKeyPath != ""
}

// Configured reports whether every field the source cannot run without is set.
func (a AppStore) Configured() bool {
	return a.KeyID != "" && a.IssuerID != "" && a.PrivateKeyPath != "" && a.VendorNumber != ""
}

// GooglePlay configures the Google Play sales-report source. Play publishes
// monthly CSV reports into a private Cloud Storage bucket
// (pubsite_prod_rev_<developer id>), read with a service account.
type GooglePlay struct {
	// ServiceAccountJSONPath points at the service-account key file.
	ServiceAccountJSONPath string `yaml:"service_account_json_path"`
	// Bucket is the reporting bucket, e.g. "pubsite_prod_rev_01234567890".
	Bucket string `yaml:"bucket"`
	// Packages optionally restricts ingest to these package names.
	Packages []string `yaml:"packages"`
	// BackfillMonths limits how many monthly reports the first run reads.
	// Defaults to 2.
	BackfillMonths int `yaml:"backfill_months"`
}

// Configured reports whether every field the source cannot run without is set.
func (g GooglePlay) Configured() bool {
	return g.ServiceAccountJSONPath != "" && g.Bucket != ""
}

// RevenueCat configures the webhook receiver at /hooks/revenuecat and,
// optionally, REST API v2 polling for project overview active users (28d).
type RevenueCat struct {
	// Enabled defaults to true; set false to unmount the webhook.
	Enabled *bool `yaml:"enabled"`
	// Secret, when set, is required as `Authorization: Bearer <secret>`.
	Secret string `yaml:"secret"`
	// Apps maps RevenueCat app ids ("app1234abcd") to display names.
	Apps map[string]string `yaml:"apps"`
	// IncludeSandbox lets SANDBOX events mint drops and settlements. Default
	// false: sandbox events are stored silently so the webhook visibly works.
	IncludeSandbox bool `yaml:"include_sandbox"`
	// APIKey is a RevenueCat v2 secret API key with charts_metrics:overview:read.
	// Prefer APIKeyPath so the secret stays out of loot.yaml.
	APIKey string `yaml:"api_key"`
	// APIKeyPath is a file holding the v2 secret API key. Wins over APIKey.
	APIKeyPath string `yaml:"api_key_path"`
	// Projects lists the RevenueCat v2 projects to poll for active users.
	Projects []RevenueCatProject `yaml:"projects"`
	// PollInterval overrides the default 6h polling interval.
	PollInterval time.Duration `yaml:"poll_interval"`
}

// RevenueCatProject maps one RevenueCat v2 project ID to a Loot app name.
type RevenueCatProject struct {
	ID  string `yaml:"id"`
	App string `yaml:"app"`
}

// Flathub configures the polling source.
type Flathub struct {
	// Apps is the list of Flatpak app IDs to watch, e.g. org.gnome.Calculator.
	Apps []string `yaml:"apps"`
	// BackfillDays limits how many past days the very first poll emits, so a
	// fresh install does not fire six months of drops. 0 seeds the cursor
	// without emitting anything.
	BackfillDays int `yaml:"backfill_days"`
}

// Demo configures demo mode: a self-contained Loot, full of plausible
// synthetic data, that never reads a real store and never touches loot.db.
type Demo struct {
	// Enabled turns demo mode on. `loot serve --demo` and LOOT_DEMO=1 do the
	// same thing.
	Enabled bool `yaml:"enabled"`
	// Seed fixes the random number generator, so the same seed always
	// produces the same history and screenshots reproduce. Defaults to
	// DefaultDemoSeed.
	Seed int64 `yaml:"seed"`
	// Pace multiplies how fast the live emitter runs: 1 is real time, 5 is
	// five times faster, which is what you want when recording a video.
	// Defaults to 1.
	Pace float64 `yaml:"pace"`
	// Days is how much history the first run seeds. Defaults to
	// DefaultDemoDays.
	Days int `yaml:"days"`
}

// Dev gates the synthetic-drop endpoint and the UI's dev panel.
type Dev struct {
	Enabled bool `yaml:"enabled"`
}

// Auth configures optional built-in website login for the browser dashboard
// using a signed HttpOnly session cookie. Leave password, password_hash and
// password_hash_path empty to keep the dashboard open (e.g. localhost or
// Tailscale).
type Auth struct {
	// Username required at /login. Optional: when empty, only the password is
	// checked.
	Username string `yaml:"username"`
	// PasswordHash is a bcrypt hash (compatible with `loot auth hash` and
	// `caddy hash-password`). Prefer PasswordHashPath to keep hashes out of
	// loot.yaml.
	PasswordHash string `yaml:"password_hash"`
	// PasswordHashPath points at a file holding a bcrypt hash (one line;
	// blank lines and '#' comments ignored). Wins over PasswordHash.
	PasswordHashPath string `yaml:"password_hash_path"`
	// Password is a plaintext password for quick setups or LOOT_AUTH_PASSWORD.
	// Ignored when a bcrypt hash is configured.
	Password string `yaml:"password"`
	// SessionSecret optionally pins the HMAC-SHA256 key used to sign session
	// cookies. When omitted, a deterministic key is derived from the configured
	// credentials so sessions survive container restarts and automatically
	// invalidate when the password changes.
	SessionSecret string `yaml:"session_secret"`
	// SessionTTL is how long a browser login cookie stays valid. Defaults to
	// 720h (30 days).
	SessionTTL time.Duration `yaml:"session_ttl"`
}

// ResolvedAuth holds validated website login settings ready for the HTTP layer.
type ResolvedAuth struct {
	Enabled      bool
	Username     string
	PasswordHash string
	Password     string
	SessionKey   []byte
	SessionTTL   time.Duration
}

// Configured reports whether website login is configured.
func (a Auth) Configured() bool {
	return strings.TrimSpace(a.PasswordHash) != "" ||
		strings.TrimSpace(a.PasswordHashPath) != "" ||
		strings.TrimSpace(a.Password) != ""
}

// Resolve loads and validates website login credentials and derives the session
// signing key.
func (a Auth) Resolve() (ResolvedAuth, error) {
	if !a.Configured() {
		return ResolvedAuth{}, nil
	}
	res := ResolvedAuth{
		Enabled:    true,
		Username:   strings.TrimSpace(a.Username),
		SessionTTL: a.SessionTTL,
	}
	if res.SessionTTL <= 0 {
		res.SessionTTL = DefaultSessionTTL
	}

	if p := strings.TrimSpace(a.PasswordHashPath); p != "" {
		lines, err := loadTokenList(nil, p)
		if err != nil {
			return ResolvedAuth{}, fmt.Errorf("auth.password_hash_path: %w", err)
		}
		if len(lines) == 0 {
			return ResolvedAuth{}, fmt.Errorf("auth.password_hash_path %s is empty", p)
		}
		res.PasswordHash = lines[0]
	} else if h := strings.TrimSpace(a.PasswordHash); h != "" {
		res.PasswordHash = h
	} else {
		res.Password = strings.TrimSpace(a.Password)
	}

	if res.PasswordHash != "" {
		if _, err := bcrypt.Cost([]byte(res.PasswordHash)); err != nil {
			return ResolvedAuth{}, fmt.Errorf("auth.password_hash is not a valid bcrypt hash: %w", err)
		}
	}

	var keySeed string
	if s := strings.TrimSpace(a.SessionSecret); s != "" {
		keySeed = "loot-session-secret-v1:" + s
	} else {
		cred := res.PasswordHash
		if cred == "" {
			cred = res.Password
		}
		keySeed = "loot-session-v1:" + res.Username + "\x00" + cred
	}
	sum := sha256.Sum256([]byte(keySeed))
	res.SessionKey = sum[:]
	return res, nil
}

// API configures optional bearer / API-key authentication for /api/* and /ws.
// Leave every field empty to keep the API open (the default, for localhost or
// deployments behind an authenticating reverse proxy or Tailscale).
type API struct {
	// ReadTokens grant read-only access to GET/HEAD /api/* and GET /ws.
	// Mutating requests (POST, DELETE, …) receive 403 Forbidden.
	ReadTokens []string `yaml:"read_tokens"`
	// WriteTokens grant full read and write access to /api/* and /ws.
	WriteTokens []string `yaml:"write_tokens"`
	// ReadTokensPath optionally points at a file containing one read-only
	// token per line (blank lines and lines starting with '#' are ignored).
	ReadTokensPath string `yaml:"read_tokens_path"`
	// WriteTokensPath optionally points at a file containing one read-write
	// token per line (blank lines and lines starting with '#' are ignored).
	WriteTokensPath string `yaml:"write_tokens_path"`
}

// Configured reports whether any API token source is configured.
func (a API) Configured() bool {
	return len(a.ReadTokens) > 0 || len(a.WriteTokens) > 0 ||
		strings.TrimSpace(a.ReadTokensPath) != "" || strings.TrimSpace(a.WriteTokensPath) != ""
}

// Resolve loads and deduplicates the read-only and read-write API tokens from
// both inline config/env lists and optional token files.
func (a API) Resolve() (readTokens, writeTokens []string, err error) {
	readTokens, err = loadTokenList(a.ReadTokens, a.ReadTokensPath)
	if err != nil {
		return nil, nil, fmt.Errorf("api.read_tokens: %w", err)
	}
	writeTokens, err = loadTokenList(a.WriteTokens, a.WriteTokensPath)
	if err != nil {
		return nil, nil, fmt.Errorf("api.write_tokens: %w", err)
	}
	return readTokens, writeTokens, nil
}

func loadTokenList(inline []string, path string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(tok string) {
		tok = strings.TrimSpace(tok)
		if tok == "" || seen[tok] {
			return
		}
		seen[tok] = true
		out = append(out, tok)
	}
	for _, tok := range inline {
		add(tok)
	}
	if p := strings.TrimSpace(path); p != "" {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			add(line)
		}
	}
	return out, nil
}

// Default returns the configuration used when no file and no env are present.
func Default() Config {
	return Config{
		Listen:          ":8080",
		DataDir:         "./data",
		DisplayCurrency: DefaultDisplayCurrency,
		Funnel: Funnel{Notes: FunnelNotes{
			SpendWithoutConversion:    DefaultFunnelSpendWithoutConversion,
			ConcentrationPct:          DefaultFunnelConcentrationPct,
			MinConversionsPer100Views: DefaultFunnelMinConversionsPer100Views,
		}},
		Sources: Sources{
			Flathub:         Flathub{BackfillDays: 7},
			AppStore:        AppStore{BackfillDays: 30},
			GooglePlay:      GooglePlay{BackfillMonths: 2},
			MicrosoftStore:  MicrosoftStore{BackfillDays: 30},
			Snapcraft:       Snapcraft{BackfillDays: 30},
			GitHub:          GitHub{BackfillDays: 30},
			PlayVitals:      PlayVitals{BackfillDays: 30},
			GoogleAnalytics: GoogleAnalytics{WindowDays: 28, BackfillDays: 30},
		},
	}
}

// Load reads the YAML file at path, applies env overrides and validates the
// result. A missing file is only an error when explicit is true (that is, when
// the user actually passed --config).
func Load(path string, explicit bool) (Config, error) {
	cfg := Default()

	if path != "" {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			// Decoding into the defaulted struct leaves absent keys untouched,
			// so YAML only overrides what it actually specifies.
			if err := yaml.Unmarshal(data, &cfg); err != nil {
				return cfg, fmt.Errorf("parse config %s: %w", path, err)
			}
		case errors.Is(err, fs.ErrNotExist) && !explicit:
			// Fine: run on defaults + env.
		default:
			return cfg, fmt.Errorf("read config %s: %w", path, err)
		}
	}

	applyEnv(&cfg)
	if err := cfg.AI.normalize(); err != nil {
		return cfg, err
	}

	if cfg.Listen == "" {
		cfg.Listen = ":8080"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "./data"
	}
	if cfg.Sources.Flathub.BackfillDays < 0 {
		cfg.Sources.Flathub.BackfillDays = 0
	}
	if cfg.Sources.AppStore.BackfillDays < 0 {
		cfg.Sources.AppStore.BackfillDays = 0
	}
	if cfg.Sources.GooglePlay.BackfillMonths < 0 {
		cfg.Sources.GooglePlay.BackfillMonths = 0
	}
	if cfg.Sources.PlayVitals.BackfillDays <= 0 {
		cfg.Sources.PlayVitals.BackfillDays = 30
	}
	cfg.Language = strings.TrimSpace(cfg.Language)
	cfg.DisplayCurrency = strings.ToUpper(strings.TrimSpace(cfg.DisplayCurrency))
	if cfg.DisplayCurrency == "" {
		cfg.DisplayCurrency = DefaultDisplayCurrency
	}
	if len(cfg.DisplayCurrency) != 3 {
		return cfg, fmt.Errorf("display_currency %q is not a three letter ISO 4217 code", cfg.DisplayCurrency)
	}
	if cfg.Demo.Seed == 0 {
		cfg.Demo.Seed = DefaultDemoSeed
	}
	if cfg.Demo.Days <= 0 {
		cfg.Demo.Days = DefaultDemoDays
	}
	if cfg.Demo.Pace <= 0 {
		cfg.Demo.Pace = DefaultDemoPace
	}
	cfg.HomeCountry = strings.ToUpper(strings.TrimSpace(cfg.HomeCountry))
	if cfg.HomeCountry != "" && len(cfg.HomeCountry) != 2 {
		return cfg, fmt.Errorf("home_country %q is not a two letter ISO 3166-1 alpha-2 code", cfg.HomeCountry)
	}
	if cfg.Sources.AppStore.PrivateKeyPath != "" {
		if _, err := os.Stat(cfg.Sources.AppStore.PrivateKeyPath); err != nil {
			return cfg, fmt.Errorf("sources.appstore.private_key_path %s: %w", cfg.Sources.AppStore.PrivateKeyPath, err)
		}
	}
	if cfg.Sources.AppStore.ReviewsPrivateKeyPath != "" {
		if _, err := os.Stat(cfg.Sources.AppStore.ReviewsPrivateKeyPath); err != nil {
			return cfg, fmt.Errorf("sources.appstore.reviews_private_key_path %s: %w", cfg.Sources.AppStore.ReviewsPrivateKeyPath, err)
		}
	}
	if cfg.Sources.GooglePlay.ServiceAccountJSONPath != "" {
		if _, err := os.Stat(cfg.Sources.GooglePlay.ServiceAccountJSONPath); err != nil {
			return cfg, fmt.Errorf("sources.googleplay.service_account_json_path %s: %w", cfg.Sources.GooglePlay.ServiceAccountJSONPath, err)
		}
	}
	if p := cfg.Sources.MetaAds.AccessTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.metaads.access_token_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.CloudflareAnalytics.APITokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.cloudflareanalytics.api_token_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.X.BearerTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.x.bearer_token_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.Instagram.AccessTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.instagram.access_token_path %s: %w", p, err)
		}
	}
	for _, a := range cfg.Sources.Instagram.Accounts {
		if p := a.AccessTokenPath; p != "" {
			if _, err := os.Stat(p); err != nil {
				return cfg, fmt.Errorf("sources.instagram.accounts[%s].access_token_path %s: %w", a.ID, p, err)
			}
		}
	}
	if p := cfg.Sources.Facebook.AccessTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.facebook.access_token_path %s: %w", p, err)
		}
	}
	for _, pg := range cfg.Sources.Facebook.Pages {
		if p := pg.AccessTokenPath; p != "" {
			if _, err := os.Stat(p); err != nil {
				return cfg, fmt.Errorf("sources.facebook.pages[%s].access_token_path %s: %w", pg.ID, p, err)
			}
		}
	}
	if p := cfg.Sources.YouTube.ClientIDPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.youtube.client_id_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.YouTube.ClientSecretPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.youtube.client_secret_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.YouTube.RefreshTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.youtube.refresh_token_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.YouTube.APIKeyPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.youtube.api_key_path %s: %w", p, err)
		}
	}
	for _, ch := range cfg.Sources.YouTube.Channels {
		if p := ch.RefreshTokenPath; p != "" {
			if _, err := os.Stat(p); err != nil {
				return cfg, fmt.Errorf("sources.youtube.channels[%s].refresh_token_path %s: %w", ch.ID, p, err)
			}
		}
		if p := ch.APIKeyPath; p != "" {
			if _, err := os.Stat(p); err != nil {
				return cfg, fmt.Errorf("sources.youtube.channels[%s].api_key_path %s: %w", ch.ID, p, err)
			}
		}
	}
	if p := cfg.Sources.Threads.AccessTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.threads.access_token_path %s: %w", p, err)
		}
	}
	for _, a := range cfg.Sources.Threads.Accounts {
		if p := a.AccessTokenPath; p != "" {
			if _, err := os.Stat(p); err != nil {
				return cfg, fmt.Errorf("sources.threads.accounts[%s].access_token_path %s: %w", a.ID, p, err)
			}
		}
	}
	if p := cfg.Sources.TikTok.ClientKeyPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.tiktok.client_key_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.TikTok.ClientSecretPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.tiktok.client_secret_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.TikTok.AccessTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.tiktok.access_token_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.TikTok.RefreshTokenPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.tiktok.refresh_token_path %s: %w", p, err)
		}
	}
	for _, a := range cfg.Sources.TikTok.Accounts {
		for _, chk := range []struct{ field, path string }{
			{"access_token_path", a.AccessTokenPath},
			{"refresh_token_path", a.RefreshTokenPath},
			{"client_key_path", a.ClientKeyPath},
			{"client_secret_path", a.ClientSecretPath},
		} {
			if chk.path != "" {
				if _, err := os.Stat(chk.path); err != nil {
					return cfg, fmt.Errorf("sources.tiktok.accounts[%s].%s %s: %w", a.ID, chk.field, chk.path, err)
				}
			}
		}
	}
	if p := cfg.Sources.RevenueCat.APIKeyPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.revenuecat.api_key_path %s: %w", p, err)
		}
	}
	if p := cfg.Sources.GoogleAnalytics.ServiceAccountJSONPath; p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("sources.googleanalytics.service_account_json_path %s: %w", p, err)
		}
	}
	if cfg.Sources.GoogleAnalytics.WindowDays != 7 && cfg.Sources.GoogleAnalytics.WindowDays != 28 {
		cfg.Sources.GoogleAnalytics.WindowDays = 28
	}
	if cfg.Sources.GoogleAnalytics.BackfillDays <= 0 {
		cfg.Sources.GoogleAnalytics.BackfillDays = 30
	}
	if err := cfg.Funnel.normalize(); err != nil {
		return cfg, err
	}
	if cfg.RulesPath != "" {
		if _, err := os.Stat(cfg.RulesPath); err != nil {
			return cfg, fmt.Errorf("rules_path %s: %w", cfg.RulesPath, err)
		}
	}
	if p := strings.TrimSpace(cfg.Auth.PasswordHashPath); p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("auth.password_hash_path %s: %w", p, err)
		}
	}
	if p := strings.TrimSpace(cfg.API.ReadTokensPath); p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("api.read_tokens_path %s: %w", p, err)
		}
	}
	if p := strings.TrimSpace(cfg.API.WriteTokensPath); p != "" {
		if _, err := os.Stat(p); err != nil {
			return cfg, fmt.Errorf("api.write_tokens_path %s: %w", p, err)
		}
	}
	return cfg, nil
}

func applyEnv(cfg *Config) {
	cfg.AI.applyEnv()
	if v := os.Getenv("LOOT_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("LOOT_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("LOOT_RULES_PATH"); v != "" {
		cfg.RulesPath = v
	}
	if v := os.Getenv("LOOT_DEV_ENABLED"); v != "" {
		cfg.Dev.Enabled = truthy(v)
	}
	if v := os.Getenv("LOOT_DEMO"); v != "" {
		cfg.Demo.Enabled = truthy(v)
	}
	if v := os.Getenv("LOOT_DEMO_SEED"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			cfg.Demo.Seed = n
		}
	}
	if v := os.Getenv("LOOT_DEMO_PACE"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.Demo.Pace = f
		}
	}
	if v := os.Getenv("LOOT_DEMO_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Demo.Days = n
		}
	}
	if v := os.Getenv("LOOT_REVENUECAT_SECRET"); v != "" {
		cfg.Sources.RevenueCat.Secret = v
	}
	if v := os.Getenv("LOOT_REVENUECAT_API_KEY"); v != "" {
		cfg.Sources.RevenueCat.APIKey = v
	}
	if v := os.Getenv("LOOT_REVENUECAT_API_KEY_PATH"); v != "" {
		cfg.Sources.RevenueCat.APIKeyPath = v
	}
	if v := os.Getenv("LOOT_REVENUECAT_ENABLED"); v != "" {
		b := truthy(v)
		cfg.Sources.RevenueCat.Enabled = &b
	}
	if v := os.Getenv("LOOT_GOOGLEANALYTICS_SERVICE_ACCOUNT_JSON_PATH"); v != "" {
		cfg.Sources.GoogleAnalytics.ServiceAccountJSONPath = v
	}
	if v := os.Getenv("LOOT_FLATHUB_APPS"); v != "" {
		cfg.Sources.Flathub.Apps = splitList(v)
	}
	if v := os.Getenv("LOOT_FLATHUB_BACKFILL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Flathub.BackfillDays = n
		}
	}
	if v := os.Getenv("LOOT_DISPLAY_CURRENCY"); v != "" {
		cfg.DisplayCurrency = v
	}
	if v := os.Getenv("LOOT_HOME_COUNTRY"); v != "" {
		cfg.HomeCountry = v
	}
	if v := os.Getenv("LOOT_FX_ENABLED"); v != "" {
		b := truthy(v)
		cfg.FX.Enabled = &b
	}
	if v := os.Getenv("LOOT_CHEST_ENABLED"); v != "" {
		b := truthy(v)
		cfg.Chest.Enabled = &b
	}
	if v := os.Getenv("LOOT_CHEST_AUTO_OPEN_AFTER_HOURS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Chest.AutoOpenAfterHours = &n
		}
	}
	if v := os.Getenv("LOOT_MICROSOFTSTORE_TENANT_ID"); v != "" {
		cfg.Sources.MicrosoftStore.TenantID = v
	}
	if v := os.Getenv("LOOT_MICROSOFTSTORE_CLIENT_ID"); v != "" {
		cfg.Sources.MicrosoftStore.ClientID = v
	}
	if v := os.Getenv("LOOT_MICROSOFTSTORE_CLIENT_SECRET"); v != "" {
		cfg.Sources.MicrosoftStore.ClientSecret = v
	}
	if v := os.Getenv("LOOT_MICROSOFTSTORE_APPS"); v != "" {
		cfg.Sources.MicrosoftStore.Apps = splitList(v)
	}
	if v := os.Getenv("LOOT_MICROSOFTSTORE_BACKFILL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.MicrosoftStore.BackfillDays = n
		}
	}
	if v := os.Getenv("LOOT_SNAPCRAFT_SNAPS"); v != "" {
		cfg.Sources.Snapcraft.Snaps = splitList(v)
	}
	if v := os.Getenv("LOOT_SNAPCRAFT_LOGIN_PATH"); v != "" {
		cfg.Sources.Snapcraft.LoginPath = v
	}
	if v := os.Getenv("LOOT_SNAPCRAFT_BACKFILL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Snapcraft.BackfillDays = n
		}
	}
	if v := os.Getenv("LOOT_GITHUB_REPOS"); v != "" {
		cfg.Sources.GitHub.Repos = splitList(v)
	}
	if v := os.Getenv("LOOT_GITHUB_TOKEN"); v != "" {
		cfg.Sources.GitHub.Token = v
	}
	if v := os.Getenv("LOOT_GITHUB_WEBHOOK_SECRET"); v != "" {
		cfg.Sources.GitHub.WebhookSecret = v
	}
	if v := os.Getenv("LOOT_GITHUB_BACKFILL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.GitHub.BackfillDays = n
		}
	}
	if v := os.Getenv("LOOT_WEBHOOK_ENABLED"); v != "" {
		cfg.Sources.Webhook.Enabled = truthy(v)
	}
	if v := os.Getenv("LOOT_WEBHOOK_SECRET"); v != "" {
		cfg.Sources.Webhook.Secret = v
	}
	if v := os.Getenv("LOOT_APPSTORE_KEY_ID"); v != "" {
		cfg.Sources.AppStore.KeyID = v
	}
	if v := os.Getenv("LOOT_APPSTORE_ISSUER_ID"); v != "" {
		cfg.Sources.AppStore.IssuerID = v
	}
	if v := os.Getenv("LOOT_APPSTORE_PRIVATE_KEY_PATH"); v != "" {
		cfg.Sources.AppStore.PrivateKeyPath = v
	}
	if v := os.Getenv("LOOT_APPSTORE_VENDOR_NUMBER"); v != "" {
		cfg.Sources.AppStore.VendorNumber = v
	}
	if v := os.Getenv("LOOT_APPSTORE_APPS"); v != "" {
		cfg.Sources.AppStore.Apps = splitList(v)
	}
	if v := os.Getenv("LOOT_APPSTORE_BACKFILL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.AppStore.BackfillDays = n
		}
	}
	if v := os.Getenv("LOOT_APPSTORE_REVIEWS_KEY_ID"); v != "" {
		cfg.Sources.AppStore.ReviewsKeyID = v
	}
	if v := os.Getenv("LOOT_APPSTORE_REVIEWS_ISSUER_ID"); v != "" {
		cfg.Sources.AppStore.ReviewsIssuerID = v
	}
	if v := os.Getenv("LOOT_APPSTORE_REVIEWS_PRIVATE_KEY_PATH"); v != "" {
		cfg.Sources.AppStore.ReviewsPrivateKeyPath = v
	}
	if v := os.Getenv("LOOT_GOOGLEPLAY_SERVICE_ACCOUNT_JSON_PATH"); v != "" {
		cfg.Sources.GooglePlay.ServiceAccountJSONPath = v
	}
	if v := os.Getenv("LOOT_GOOGLEPLAY_BUCKET"); v != "" {
		cfg.Sources.GooglePlay.Bucket = v
	}
	if v := os.Getenv("LOOT_GOOGLEPLAY_PACKAGES"); v != "" {
		cfg.Sources.GooglePlay.Packages = splitList(v)
	}
	if v := os.Getenv("LOOT_GOOGLEPLAY_BACKFILL_MONTHS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.GooglePlay.BackfillMonths = n
		}
	}
	if v := os.Getenv("LOOT_PLAYVITALS_ENABLED"); v != "" {
		cfg.Sources.PlayVitals.Enabled = truthy(v)
	}
	if v := os.Getenv("LOOT_PLAYVITALS_PACKAGES"); v != "" {
		cfg.Sources.PlayVitals.Packages = splitList(v)
	}
	if v := os.Getenv("LOOT_PLAYVITALS_BACKFILL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.PlayVitals.BackfillDays = n
		}
	}
	if v := os.Getenv("LOOT_SENTRY_ENABLED"); v != "" {
		cfg.Sources.Sentry.Enabled = truthy(v)
	}
	if v := os.Getenv("LOOT_SENTRY_CLIENT_SECRET"); v != "" {
		cfg.Sources.Sentry.ClientSecret = v
	}
	if v := os.Getenv("LOOT_CRASH_ENABLED"); v != "" {
		cfg.Sources.Crash.Enabled = truthy(v)
	}
	if v := os.Getenv("LOOT_CRASH_SECRET"); v != "" {
		cfg.Sources.Crash.Secret = v
	}
	if v := os.Getenv("LOOT_X_BEARER_TOKEN"); v != "" {
		cfg.Sources.X.BearerToken = v
	}
	if v := os.Getenv("LOOT_X_BEARER_TOKEN_PATH"); v != "" {
		cfg.Sources.X.BearerTokenPath = v
	}
	if v := os.Getenv("LOOT_X_ACCOUNTS"); v != "" {
		cfg.Sources.X.Accounts = splitList(v)
	}
	if v := os.Getenv("LOOT_X_TRACK_POSTS"); v != "" {
		b := truthy(v)
		cfg.Sources.X.TrackPosts = &b
	}
	if v := os.Getenv("LOOT_X_POST_WINDOW_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.X.PostWindowDays = n
		}
	}
	if v := os.Getenv("LOOT_X_MAX_POSTS_PER_POLL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.X.MaxPostsPerPoll = n
		}
	}
	if v := os.Getenv("LOOT_X_BREAKOUT_IMPRESSIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.X.BreakoutImpressions = n
		}
	}
	if v := os.Getenv("LOOT_X_BREAKOUT_BOOKMARKS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.X.BreakoutBookmarks = n
		}
	}
	if v := os.Getenv("LOOT_X_POLL_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Sources.X.PollInterval = d
		}
	}
	if v := os.Getenv("LOOT_INSTAGRAM_ACCESS_TOKEN"); v != "" {
		cfg.Sources.Instagram.AccessToken = v
	}
	if v := os.Getenv("LOOT_INSTAGRAM_ACCESS_TOKEN_PATH"); v != "" {
		cfg.Sources.Instagram.AccessTokenPath = v
	}
	if v := os.Getenv("LOOT_INSTAGRAM_ACCOUNTS"); v != "" {
		cfg.Sources.Instagram.Accounts = splitSocialTargets(v)
	}
	if v := os.Getenv("LOOT_INSTAGRAM_API_VERSION"); v != "" {
		cfg.Sources.Instagram.APIVersion = v
	}
	if v := os.Getenv("LOOT_INSTAGRAM_BASE_URL"); v != "" {
		cfg.Sources.Instagram.BaseURL = v
	}
	if v := os.Getenv("LOOT_INSTAGRAM_TRACK_POSTS"); v != "" {
		b := truthy(v)
		cfg.Sources.Instagram.TrackPosts = &b
	}
	if v := os.Getenv("LOOT_INSTAGRAM_POST_WINDOW_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Instagram.PostWindowDays = n
		}
	}
	if v := os.Getenv("LOOT_INSTAGRAM_MAX_POSTS_PER_POLL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Instagram.MaxPostsPerPoll = n
		}
	}
	if v := os.Getenv("LOOT_INSTAGRAM_BREAKOUT_IMPRESSIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Instagram.BreakoutImpressions = n
		}
	}
	if v := os.Getenv("LOOT_INSTAGRAM_BREAKOUT_BOOKMARKS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Instagram.BreakoutBookmarks = n
		}
	}
	if v := os.Getenv("LOOT_INSTAGRAM_POLL_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Sources.Instagram.PollInterval = d
		}
	}
	if v := os.Getenv("LOOT_FACEBOOK_ACCESS_TOKEN"); v != "" {
		cfg.Sources.Facebook.AccessToken = v
	}
	if v := os.Getenv("LOOT_FACEBOOK_ACCESS_TOKEN_PATH"); v != "" {
		cfg.Sources.Facebook.AccessTokenPath = v
	}
	if v := os.Getenv("LOOT_FACEBOOK_PAGES"); v != "" {
		cfg.Sources.Facebook.Pages = splitSocialTargets(v)
	}
	if v := os.Getenv("LOOT_FACEBOOK_API_VERSION"); v != "" {
		cfg.Sources.Facebook.APIVersion = v
	}
	if v := os.Getenv("LOOT_FACEBOOK_BASE_URL"); v != "" {
		cfg.Sources.Facebook.BaseURL = v
	}
	if v := os.Getenv("LOOT_FACEBOOK_TRACK_POSTS"); v != "" {
		b := truthy(v)
		cfg.Sources.Facebook.TrackPosts = &b
	}
	if v := os.Getenv("LOOT_FACEBOOK_POST_WINDOW_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Facebook.PostWindowDays = n
		}
	}
	if v := os.Getenv("LOOT_FACEBOOK_MAX_POSTS_PER_POLL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Facebook.MaxPostsPerPoll = n
		}
	}
	if v := os.Getenv("LOOT_FACEBOOK_BREAKOUT_IMPRESSIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Facebook.BreakoutImpressions = n
		}
	}
	if v := os.Getenv("LOOT_FACEBOOK_POLL_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Sources.Facebook.PollInterval = d
		}
	}
	if v := os.Getenv("LOOT_YOUTUBE_CLIENT_ID"); v != "" {
		cfg.Sources.YouTube.ClientID = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_CLIENT_ID_PATH"); v != "" {
		cfg.Sources.YouTube.ClientIDPath = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_CLIENT_SECRET"); v != "" {
		cfg.Sources.YouTube.ClientSecret = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_CLIENT_SECRET_PATH"); v != "" {
		cfg.Sources.YouTube.ClientSecretPath = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_REFRESH_TOKEN"); v != "" {
		cfg.Sources.YouTube.RefreshToken = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_REFRESH_TOKEN_PATH"); v != "" {
		cfg.Sources.YouTube.RefreshTokenPath = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_API_KEY"); v != "" {
		cfg.Sources.YouTube.APIKey = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_API_KEY_PATH"); v != "" {
		cfg.Sources.YouTube.APIKeyPath = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_CHANNELS"); v != "" {
		cfg.Sources.YouTube.Channels = splitYouTubeChannels(v)
	}
	if v := os.Getenv("LOOT_YOUTUBE_CURRENCY"); v != "" {
		cfg.Sources.YouTube.Currency = v
	}
	if v := os.Getenv("LOOT_YOUTUBE_TRACK_POSTS"); v != "" {
		b := truthy(v)
		cfg.Sources.YouTube.TrackPosts = &b
	}
	if v := os.Getenv("LOOT_YOUTUBE_TRACK_REVENUE"); v != "" {
		b := truthy(v)
		cfg.Sources.YouTube.TrackRevenue = &b
	}
	if v := os.Getenv("LOOT_YOUTUBE_TRACK_REACH"); v != "" {
		b := truthy(v)
		cfg.Sources.YouTube.TrackReach = &b
	}
	if v := os.Getenv("LOOT_YOUTUBE_POST_WINDOW_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.YouTube.PostWindowDays = n
		}
	}
	if v := os.Getenv("LOOT_YOUTUBE_MAX_POSTS_PER_POLL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.YouTube.MaxPostsPerPoll = n
		}
	}
	if v := os.Getenv("LOOT_YOUTUBE_BREAKOUT_VIEWS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.YouTube.BreakoutViews = n
		}
	}
	if v := os.Getenv("LOOT_YOUTUBE_BACKFILL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.YouTube.BackfillDays = n
		}
	}
	if v := os.Getenv("LOOT_YOUTUBE_POLL_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Sources.YouTube.PollInterval = d
		}
	}
	if v := os.Getenv("LOOT_THREADS_ACCESS_TOKEN"); v != "" {
		cfg.Sources.Threads.AccessToken = v
	}
	if v := os.Getenv("LOOT_THREADS_ACCESS_TOKEN_PATH"); v != "" {
		cfg.Sources.Threads.AccessTokenPath = v
	}
	if v := os.Getenv("LOOT_THREADS_ACCOUNTS"); v != "" {
		cfg.Sources.Threads.Accounts = splitSocialTargets(v)
	}
	if v := os.Getenv("LOOT_THREADS_API_VERSION"); v != "" {
		cfg.Sources.Threads.APIVersion = v
	}
	if v := os.Getenv("LOOT_THREADS_BASE_URL"); v != "" {
		cfg.Sources.Threads.BaseURL = v
	}
	if v := os.Getenv("LOOT_THREADS_TRACK_POSTS"); v != "" {
		b := truthy(v)
		cfg.Sources.Threads.TrackPosts = &b
	}
	if v := os.Getenv("LOOT_THREADS_POST_WINDOW_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Threads.PostWindowDays = n
		}
	}
	if v := os.Getenv("LOOT_THREADS_MAX_POSTS_PER_POLL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Threads.MaxPostsPerPoll = n
		}
	}
	if v := os.Getenv("LOOT_THREADS_BREAKOUT_IMPRESSIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.Threads.BreakoutImpressions = n
		}
	}
	if v := os.Getenv("LOOT_THREADS_POLL_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Sources.Threads.PollInterval = d
		}
	}
	if v := os.Getenv("LOOT_TIKTOK_CLIENT_KEY"); v != "" {
		cfg.Sources.TikTok.ClientKey = v
	}
	if v := os.Getenv("LOOT_TIKTOK_CLIENT_KEY_PATH"); v != "" {
		cfg.Sources.TikTok.ClientKeyPath = v
	}
	if v := os.Getenv("LOOT_TIKTOK_CLIENT_SECRET"); v != "" {
		cfg.Sources.TikTok.ClientSecret = v
	}
	if v := os.Getenv("LOOT_TIKTOK_CLIENT_SECRET_PATH"); v != "" {
		cfg.Sources.TikTok.ClientSecretPath = v
	}
	if v := os.Getenv("LOOT_TIKTOK_ACCESS_TOKEN"); v != "" {
		cfg.Sources.TikTok.AccessToken = v
	}
	if v := os.Getenv("LOOT_TIKTOK_ACCESS_TOKEN_PATH"); v != "" {
		cfg.Sources.TikTok.AccessTokenPath = v
	}
	if v := os.Getenv("LOOT_TIKTOK_REFRESH_TOKEN"); v != "" {
		cfg.Sources.TikTok.RefreshToken = v
	}
	if v := os.Getenv("LOOT_TIKTOK_REFRESH_TOKEN_PATH"); v != "" {
		cfg.Sources.TikTok.RefreshTokenPath = v
	}
	if v := os.Getenv("LOOT_TIKTOK_BASE_URL"); v != "" {
		cfg.Sources.TikTok.BaseURL = v
	}
	if v := os.Getenv("LOOT_TIKTOK_TRACK_POSTS"); v != "" {
		b := truthy(v)
		cfg.Sources.TikTok.TrackPosts = &b
	}
	if v := os.Getenv("LOOT_TIKTOK_POST_WINDOW_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.TikTok.PostWindowDays = n
		}
	}
	if v := os.Getenv("LOOT_TIKTOK_MAX_POSTS_PER_POLL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.TikTok.MaxPostsPerPoll = n
		}
	}
	if v := os.Getenv("LOOT_TIKTOK_BREAKOUT_IMPRESSIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Sources.TikTok.BreakoutImpressions = n
		}
	}
	if v := os.Getenv("LOOT_TIKTOK_POLL_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Sources.TikTok.PollInterval = d
		}
	}
	if v := os.Getenv("LOOT_AUTH_USERNAME"); v != "" {
		cfg.Auth.Username = v
	}
	if v := os.Getenv("LOOT_AUTH_PASSWORD"); v != "" {
		cfg.Auth.Password = v
	}
	if v := os.Getenv("LOOT_AUTH_PASSWORD_HASH"); v != "" {
		cfg.Auth.PasswordHash = v
	}
	if v := os.Getenv("LOOT_AUTH_PASSWORD_HASH_PATH"); v != "" {
		cfg.Auth.PasswordHashPath = v
	}
	if v := os.Getenv("LOOT_AUTH_SESSION_SECRET"); v != "" {
		cfg.Auth.SessionSecret = v
	}
	if v := os.Getenv("LOOT_AUTH_SESSION_TTL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Auth.SessionTTL = d
		}
	}
	if v := os.Getenv("LOOT_API_READ_TOKENS"); v != "" {
		cfg.API.ReadTokens = splitList(v)
	}
	if v := os.Getenv("LOOT_API_WRITE_TOKENS"); v != "" {
		cfg.API.WriteTokens = splitList(v)
	}
	if v := os.Getenv("LOOT_API_READ_TOKENS_PATH"); v != "" {
		cfg.API.ReadTokensPath = v
	}
	if v := os.Getenv("LOOT_API_WRITE_TOKENS_PATH"); v != "" {
		cfg.API.WriteTokensPath = v
	}
}

// splitList parses a comma separated env value into a trimmed list.
func splitList(v string) []string {
	var out []string
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func splitSocialTargets(v string) []SocialTarget {
	items := splitList(v)
	out := make([]SocialTarget, 0, len(items))
	for _, id := range items {
		out = append(out, SocialTarget{ID: id})
	}
	return out
}

func splitYouTubeChannels(v string) []YouTubeChannel {
	items := splitList(v)
	out := make([]YouTubeChannel, 0, len(items))
	for _, id := range items {
		out = append(out, YouTubeChannel{ID: id})
	}
	return out
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "y":
		return true
	}
	return false
}

// DBPath returns the SQLite file path.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "loot.db") }

// DemoDBPath returns the SQLite file demo mode writes to. It is deliberately
// a different file from DBPath: demo mode must never be able to reach real
// data, and deleting it must never cost anyone their history.
func (c Config) DemoDBPath() string { return filepath.Join(c.DataDir, "demo.db") }

// ActiveDBPath is the database this configuration actually opens — demo.db in
// demo mode, loot.db otherwise. Everything that opens the store goes through
// here, which is what makes "demo mode never touches your database" a property
// of one function rather than a promise.
func (c Config) ActiveDBPath() string {
	if c.Demo.Enabled {
		return c.DemoDBPath()
	}
	return c.DBPath()
}

// RevenueCatEnabled reports whether the webhook should be mounted. It defaults
// to on, because an unmounted hook is a confusing 404 for a first-time user.
func (c Config) RevenueCatEnabled() bool {
	if c.Sources.RevenueCat.Enabled == nil {
		return true
	}
	return *c.Sources.RevenueCat.Enabled
}

// RevenueCatApps returns the RevenueCat identifier -> display name mapping,
// combining the top-level `apps:` product scope with `sources.revenuecat.apps`.
//
// Two things from `apps:` are included automatically so nobody has to maintain
// the same mapping in two places:
//   - every entry under `match.revenuecat` maps to that product's name;
//   - every reverse-domain bundle/package id (e.g. "com.nistis.app") maps to
//     that product's name too, so a RevenueCat webhook carrying an unmapped
//     app_id can still be identified when its product_id starts with the app's
//     bundle/package prefix ("com.nistis.app.pro.monthly").
//
// Explicit entries in `sources.revenuecat.apps` win when both name the same id.
func (c Config) RevenueCatApps() map[string]string {
	out := map[string]string{}
	for _, prod := range c.Apps {
		name := strings.TrimSpace(prod.Name)
		if name == "" {
			continue
		}
		for source, ids := range prod.Match {
			isRC := strings.EqualFold(strings.TrimSpace(source), "revenuecat")
			for _, id := range ids {
				id = strings.TrimSpace(id)
				if id == "" {
					continue
				}
				if isRC || isReverseDomain(id) {
					out[id] = name
				}
			}
		}
	}
	for id, name := range c.Sources.RevenueCat.Apps {
		id = strings.TrimSpace(id)
		name = strings.TrimSpace(name)
		if id != "" && name != "" {
			out[id] = name
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// isReverseDomain reports whether s looks like a bundle or package identifier
// ("com.nistis.app"), which RevenueCat SKUs commonly use as a prefix.
func isReverseDomain(s string) bool {
	return strings.Contains(s, ".") && !strings.ContainsAny(s, " \t/:")
}

// FXEnabled reports whether Loot may fetch live exchange rates. Defaults to on.
func (c Config) FXEnabled() bool {
	if c.FX.Enabled == nil {
		return true
	}
	return *c.FX.Enabled
}

// ChestEnabled reports whether chest-hinted drops are held back. Defaults to on.
func (c Config) ChestEnabled() bool {
	if c.Chest.Enabled == nil {
		return true
	}
	return *c.Chest.Enabled
}

// PlayVitalsPackages is the package list the vitals source should watch: its
// own if it has one, and otherwise Play's, because listing the same three
// package names twice is a mistake waiting to happen.
func (c Config) PlayVitalsPackages() []string {
	if len(c.Sources.PlayVitals.Packages) > 0 {
		return c.Sources.PlayVitals.Packages
	}
	return c.Sources.GooglePlay.Packages
}

// PlayVitalsConfigured reports whether the vitals source can run: switched on,
// with a service-account key to authenticate with and at least one package to
// ask about. Vitals are per app, so there is no "every app" shortcut — the API
// has no such query.
func (c Config) PlayVitalsConfigured() bool {
	return c.Sources.PlayVitals.Enabled &&
		c.Sources.GooglePlay.ServiceAccountJSONPath != "" &&
		len(c.PlayVitalsPackages()) > 0
}

// GoogleAnalyticsServiceAccountPath returns the key path GA4 should use: its
// own when set, otherwise Google Play's so one service account can serve both.
func (c Config) GoogleAnalyticsServiceAccountPath() string {
	if p := strings.TrimSpace(c.Sources.GoogleAnalytics.ServiceAccountJSONPath); p != "" {
		return p
	}
	return strings.TrimSpace(c.Sources.GooglePlay.ServiceAccountJSONPath)
}

// GoogleAnalyticsConfigured reports whether the GA4 source has at least one
// property and a service-account key file to authenticate with.
func (c Config) GoogleAnalyticsConfigured() bool {
	return len(c.Sources.GoogleAnalytics.Properties) > 0 &&
		c.GoogleAnalyticsServiceAccountPath() != ""
}

// RevenueCatPollingConfigured reports whether RevenueCat v2 overview polling
// is configured alongside (or instead of) the webhook.
func (c Config) RevenueCatPollingConfigured() bool {
	rc := c.Sources.RevenueCat
	return (strings.TrimSpace(rc.APIKey) != "" || strings.TrimSpace(rc.APIKeyPath) != "") &&
		len(rc.Projects) > 0
}

// InstagramAccessToken returns the default (inline, path) credential pair
// Instagram should use: its own when set, otherwise MetaAds's so one Meta
// Business system user token can serve Meta Ads, Instagram, and Facebook.
func (c Config) InstagramAccessToken() (inline, path string) {
	ig := c.Sources.Instagram
	if strings.TrimSpace(ig.AccessToken) != "" || strings.TrimSpace(ig.AccessTokenPath) != "" {
		return ig.AccessToken, ig.AccessTokenPath
	}
	return c.Sources.MetaAds.AccessToken, c.Sources.MetaAds.AccessTokenPath
}

// InstagramConfigured reports whether the Instagram source has at least one
// account and an access token (its own, a per-account token, or MetaAds's).
func (c Config) InstagramConfigured() bool {
	if len(c.Sources.Instagram.Accounts) == 0 {
		return false
	}
	if c.Sources.Instagram.Configured() {
		return true
	}
	inline, path := c.InstagramAccessToken()
	return strings.TrimSpace(inline) != "" || strings.TrimSpace(path) != ""
}

// FacebookAccessToken returns the default (inline, path) credential pair
// Facebook should use: its own when set, otherwise MetaAds's so one Meta
// Business system user token can serve Meta Ads, Instagram, and Facebook.
func (c Config) FacebookAccessToken() (inline, path string) {
	fb := c.Sources.Facebook
	if strings.TrimSpace(fb.AccessToken) != "" || strings.TrimSpace(fb.AccessTokenPath) != "" {
		return fb.AccessToken, fb.AccessTokenPath
	}
	return c.Sources.MetaAds.AccessToken, c.Sources.MetaAds.AccessTokenPath
}

// FacebookConfigured reports whether the Facebook source has at least one
// Page and an access token (its own, a per-page token, or MetaAds's).
func (c Config) FacebookConfigured() bool {
	if len(c.Sources.Facebook.Pages) == 0 {
		return false
	}
	if c.Sources.Facebook.Configured() {
		return true
	}
	inline, path := c.FacebookAccessToken()
	return strings.TrimSpace(inline) != "" || strings.TrimSpace(path) != ""
}

// ChestAutoOpenAfterHours returns the auto-open delay in hours, or 0 for never.
func (c Config) ChestAutoOpenAfterHours() int {
	if c.Chest.AutoOpenAfterHours == nil {
		return DefaultChestAutoOpenHours
	}
	if *c.Chest.AutoOpenAfterHours < 0 {
		return 0
	}
	return *c.Chest.AutoOpenAfterHours
}

// normalize trims the funnel's names and checks its thresholds. A zero
// threshold that has a default is read as "not set" rather than "fire
// always", because an explicit 0 there would turn a note into noise; a
// negative one is a typo and is rejected so it is noticed.
func (f *Funnel) normalize() error {
	f.ConversionLabel = strings.TrimSpace(f.ConversionLabel)
	f.SiteEvent = strings.TrimSpace(f.SiteEvent)
	n := &f.Notes
	for _, v := range []struct {
		name  string
		value float64
	}{
		{"spend_without_conversion", n.SpendWithoutConversion},
		{"concentration_pct", n.ConcentrationPct},
		{"checkpoint_spend", n.CheckpointSpend},
		{"min_conversions_per_100_views", n.MinConversionsPer100Views},
	} {
		if v.value < 0 {
			return fmt.Errorf("funnel.notes.%s must not be negative, got %v", v.name, v.value)
		}
	}
	if n.ConcentrationPct > 100 {
		return fmt.Errorf("funnel.notes.concentration_pct is a percentage, got %v", n.ConcentrationPct)
	}
	if n.SpendWithoutConversion == 0 {
		n.SpendWithoutConversion = DefaultFunnelSpendWithoutConversion
	}
	if n.ConcentrationPct == 0 {
		n.ConcentrationPct = DefaultFunnelConcentrationPct
	}
	if n.MinConversionsPer100Views == 0 {
		n.MinConversionsPer100Views = DefaultFunnelMinConversionsPer100Views
	}
	return nil
}
