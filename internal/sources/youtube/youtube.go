// Package youtube polls the YouTube Data API v3 and (when OAuth 2.0
// credentials are configured) the YouTube Analytics API v2 to track channel
// growth, watch hours, YouTube Partner Program (YPP) eligibility, recent video
// performance, and monetization revenue.
//
// It emits Loot's shared platform-agnostic social event kinds so YouTube
// channels drop straight into the Brand tab, rarity rules, subscriber
// milestones, breakout video drops, and daily chests alongside X, Instagram,
// and Facebook — while settled YPP revenue also emits silent `ad_revenue`
// ledger events so it flows into Vault and Hearth revenue automatically.
package youtube

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/oauth2"

	"github.com/nickhirras/loot/internal/core"
)

// Name is the source identifier used on every event this package emits.
const Name = "youtube"

const (
	defaultPollInterval    = 3 * time.Hour
	defaultPostWindowDays  = 30
	defaultMaxPostsPerPoll = 25
	defaultBreakoutViews   = 10_000
	defaultBackfillDays    = 90
	analyticsRefreshDays   = 7
	revenueLagDays         = 2
	maxTitleRunes          = 200
)

// ChannelConfig configures one YouTube channel with optional per-channel
// OAuth2 or API-key credentials.
type ChannelConfig struct {
	// ID is "mine" (OAuth only), "@handle", or a channel ID ("UC...").
	ID string
	// RefreshToken overrides the default OAuth refresh token for this channel
	// (each Google account or Brand Account has its own refresh token).
	RefreshToken string
	// APIKey overrides the default public Data API v3 key for this channel.
	APIKey string
	// TokenSource overrides OAuth token creation (primarily for tests).
	TokenSource oauth2.TokenSource
	// TrackRevenue overrides the source-level TrackRevenue setting if non-nil.
	TrackRevenue *bool
	// TrackReach overrides the source-level TrackReach setting if non-nil.
	TrackReach *bool
}

// Options configures a YouTube polling source.
type Options struct {
	// ClientID and ClientSecret are the Google Cloud OAuth 2.0 client
	// credentials used to refresh OAuth access tokens.
	ClientID     string
	ClientSecret string
	// RefreshToken is the default OAuth 2.0 refresh token for channels that do
	// not specify their own.
	RefreshToken string
	// APIKey is an optional YouTube Data API v3 key for public-only channels
	// (no OAuth required; fetches subs, views, video count, and recent videos,
	// without Analytics watch hours or monetization revenue).
	APIKey string
	// Channels lists channel targets with optional per-channel credentials.
	Channels []ChannelConfig
	// Currency overrides the reporting currency requested from YouTube
	// Analytics Monetary API (e.g. "USD", "EUR"). Defaults to "USD".
	Currency string
	// TrackPosts controls whether recent uploads are fetched for Top Posts and
	// breakout video drops. Defaults to true.
	TrackPosts *bool
	// TrackRevenue controls whether YouTube Analytics Monetary API is polled
	// for OAuth-authenticated channels. Defaults to true; channels not yet in
	// YPP (HTTP 403) are handled gracefully without failing the poll.
	TrackRevenue *bool
	// TrackReach controls whether the YouTube Reporting API
	// (`channel_reach_basic_a1` bulk CSV job) is polled for thumbnail
	// impressions and CTR on OAuth channels. Defaults to true; HTTP 403 when
	// the Reporting API is not enabled is handled gracefully.
	TrackReach *bool
	// PostWindowDays is how many trailing days of uploaded videos to refresh
	// each poll. Defaults to 30.
	PostWindowDays int
	// MaxPostsPerPoll caps uploaded videos checked per channel per poll
	// (1..50, default 25).
	MaxPostsPerPoll int
	// BreakoutViews sets the view threshold for minting a post_breakout drop.
	// Zero uses the default (10,000 views).
	BreakoutViews int
	// BackfillDays limits how many days of Analytics history are fetched on
	// the first poll (1..365, default 90).
	BackfillDays int
	PollInterval time.Duration

	// Optional overrides for tests.
	DataBaseURL      string
	AnalyticsBaseURL string
	ReportingBaseURL string
	TokenURL         string
	Client           *http.Client
	Logger           *slog.Logger
	Now              func() time.Time
}

type resolvedChannel struct {
	id           string
	stateKey     string
	client       *client
	trackRevenue bool
	trackReach   bool
}

// Source polls YouTube for one or more channels.
type Source struct {
	channels        []resolvedChannel
	currency        string
	interval        time.Duration
	trackPosts      bool
	postWindowDays  int
	maxPostsPerPoll int
	breakoutViews   int
	backfillDays    int
	logger          *slog.Logger
	now             func() time.Time
}

// New constructs a YouTube source after validating options.
func New(opts Options) (*Source, error) {
	defaultClientID := strings.TrimSpace(opts.ClientID)
	defaultClientSecret := strings.TrimSpace(opts.ClientSecret)
	defaultRefresh := strings.TrimSpace(opts.RefreshToken)
	defaultAPIKey := strings.TrimSpace(opts.APIKey)

	tokenURL := strings.TrimSpace(opts.TokenURL)
	if tokenURL == "" {
		tokenURL = DefaultTokenURL
	}

	httpClient := opts.Client
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}

	defaultTrackRevenue := true
	if opts.TrackRevenue != nil {
		defaultTrackRevenue = *opts.TrackRevenue
	}
	defaultTrackReach := true
	if opts.TrackReach != nil {
		defaultTrackReach = *opts.TrackReach
	}

	var channels []resolvedChannel
	seen := make(map[string]bool)

	for _, raw := range opts.Channels {
		id := strings.TrimSpace(raw.ID)
		if id == "" {
			continue
		}
		if strings.EqualFold(id, "mine") {
			id = "mine"
		}

		// Resolve credentials for this channel: per-channel OAuth > default
		// OAuth (when not explicitly overridden with only a per-channel APIKey)
		// > per-channel APIKey > default APIKey.
		ts := raw.TokenSource
		refreshTok := strings.TrimSpace(raw.RefreshToken)
		apiKey := strings.TrimSpace(raw.APIKey)

		if ts == nil && refreshTok == "" && apiKey == "" && defaultRefresh != "" {
			refreshTok = defaultRefresh
		}
		if ts == nil && refreshTok != "" {
			if defaultClientID == "" || defaultClientSecret == "" {
				return nil, fmt.Errorf("youtube: client_id and client_secret are required when using refresh_token for channel %q", id)
			}
			oauthCfg := &oauth2.Config{
				ClientID:     defaultClientID,
				ClientSecret: defaultClientSecret,
				Endpoint:     oauth2.Endpoint{TokenURL: tokenURL},
				Scopes:       OAuthScopes,
			}
			ctx := context.WithValue(context.Background(), oauth2.HTTPClient, httpClient)
			ts = oauthCfg.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshTok})
		}

		if ts == nil && apiKey == "" {
			apiKey = defaultAPIKey
		}

		if ts == nil && apiKey == "" {
			return nil, fmt.Errorf("youtube: channel %q needs OAuth credentials (client_id, client_secret, refresh_token) or an api_key", id)
		}
		if id == "mine" && ts == nil {
			return nil, fmt.Errorf("youtube: channel \"mine\" requires OAuth credentials (not api_key)")
		}

		stateKey := strings.ToLower(id)
		if id == "mine" {
			// Disambiguate multiple "mine" channels with distinct refresh tokens.
			keyMaterial := refreshTok
			if keyMaterial == "" && ts != nil {
				keyMaterial = fmt.Sprintf("ts-%d", len(channels))
			}
			sum := sha256.Sum256([]byte(keyMaterial))
			stateKey = "mine:" + hex.EncodeToString(sum[:])[:10]
		}
		if seen[stateKey] {
			continue
		}
		seen[stateKey] = true

		trackRev := defaultTrackRevenue
		if raw.TrackRevenue != nil {
			trackRev = *raw.TrackRevenue
		}
		trackReach := defaultTrackReach
		if raw.TrackReach != nil {
			trackReach = *raw.TrackReach
		}

		channels = append(channels, resolvedChannel{
			id:           id,
			stateKey:     stateKey,
			client:       newClient(httpClient, opts.DataBaseURL, opts.AnalyticsBaseURL, opts.ReportingBaseURL, apiKey, ts),
			trackRevenue: trackRev,
			trackReach:   trackReach,
		})
	}

	if len(channels) == 0 {
		return nil, fmt.Errorf("youtube: at least one channel is required")
	}

	currency := strings.ToUpper(strings.TrimSpace(opts.Currency))
	if currency == "" {
		currency = "USD"
	}

	interval := opts.PollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	trackPosts := true
	if opts.TrackPosts != nil {
		trackPosts = *opts.TrackPosts
	}
	windowDays := opts.PostWindowDays
	if windowDays <= 0 {
		windowDays = defaultPostWindowDays
	}
	maxPosts := opts.MaxPostsPerPoll
	if maxPosts <= 0 {
		maxPosts = defaultMaxPostsPerPoll
	}
	if maxPosts > 50 {
		maxPosts = 50
	}
	breakoutViews := opts.BreakoutViews
	if breakoutViews <= 0 {
		breakoutViews = defaultBreakoutViews
	}
	backfillDays := opts.BackfillDays
	if backfillDays <= 0 {
		backfillDays = defaultBackfillDays
	}
	if backfillDays > 365 {
		backfillDays = 365
	}

	return &Source{
		channels:        channels,
		currency:        currency,
		interval:        interval,
		trackPosts:      trackPosts,
		postWindowDays:  windowDays,
		maxPostsPerPoll: maxPosts,
		breakoutViews:   breakoutViews,
		backfillDays:    backfillDays,
		logger:          logger,
		now:             nowFn,
	}, nil
}

// Name implements core.Source.
func (s *Source) Name() string { return Name }

// PollInterval implements core.Source.
func (s *Source) PollInterval() time.Duration { return s.interval }

// ------------------------------------------------------------------ state

type pollState struct {
	Channels map[string]*channelState `json:"channels"`
}

type channelState struct {
	ChannelID        string            `json:"channel_id,omitempty"`
	Account          string            `json:"account,omitempty"`
	Initialized      bool              `json:"initialized"`
	LastMilestone    int               `json:"last_milestone"`
	LastDaySummary   string            `json:"last_day_summary,omitempty"`
	DayBaselines     map[string]dayRef `json:"day_baselines,omitempty"`
	BreakoutPosts    map[string]bool   `json:"breakout_posts,omitempty"`
	ReachJobID       string            `json:"reach_job_id,omitempty"`
	ProcessedReports map[string]string `json:"processed_reports,omitempty"`
}

type dayRef struct {
	Subscribers   int `json:"subscribers"`
	LifetimeViews int `json:"lifetime_views"`
	Videos        int `json:"videos"`
}

func loadState(raw []byte) pollState {
	var st pollState
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &st)
	}
	if st.Channels == nil {
		st.Channels = make(map[string]*channelState)
	}
	return st
}

// ------------------------------------------------------------------- poll

// Poll fetches standing stats, recent videos, Analytics daily series, YPP
// eligibility standing, and optional YPP monetization revenue for each
// configured channel.
func (s *Source) Poll(ctx context.Context, rawState []byte) ([]core.Event, []byte, error) {
	st := loadState(rawState)
	now := s.now().UTC()
	today := core.DayOf(now)
	yesterday := core.DayOf(now.AddDate(0, 0, -1))
	settledEnd := core.DayOf(now.AddDate(0, 0, -revenueLagDays))

	var (
		events   []core.Event
		firstErr error
		okCount  int
	)

	for _, chCfg := range s.channels {
		cs := st.Channels[chCfg.stateKey]
		if cs == nil {
			cs = &channelState{}
			st.Channels[chCfg.stateKey] = cs
		}
		if cs.DayBaselines == nil {
			cs.DayBaselines = make(map[string]dayRef)
		}
		if cs.BreakoutPosts == nil {
			cs.BreakoutPosts = make(map[string]bool)
		}
		if cs.ProcessedReports == nil {
			cs.ProcessedReports = make(map[string]string)
		}

		evs, err := s.pollChannel(ctx, chCfg, cs, now, today, yesterday, settledEnd)
		if err != nil {
			s.logger.Warn("youtube channel poll failed", "channel", chCfg.id, "error", err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		okCount++
		events = append(events, evs...)
	}

	nextState, err := json.Marshal(st)
	if err != nil {
		return events, rawState, fmt.Errorf("youtube: marshal state: %w", err)
	}
	if okCount == 0 && firstErr != nil {
		return nil, rawState, firstErr
	}
	return events, nextState, nil
}

func (s *Source) pollChannel(
	ctx context.Context,
	chCfg resolvedChannel,
	cs *channelState,
	now time.Time,
	today, yesterday, settledEnd string,
) ([]core.Event, error) {
	ch, err := chCfg.client.GetChannel(ctx, chCfg.id)
	if err != nil {
		return nil, err
	}
	account := ch.AccountName()
	cs.ChannelID = ch.ID
	cs.Account = account

	var events []core.Event
	analyticsIDs := "channel==MINE"
	if chCfg.id != "mine" {
		analyticsIDs = "channel==" + ch.ID
	}

	// 1. Optional YouTube Analytics (OAuth only): daily growth, retention,
	//    traffic sources, subscriber split, YPP standing, and optional YPP
	//    monetary revenue.
	var (
		dailyByDay   = make(map[string]dailyAnalytics)
		trafficByDay = make(map[string][]core.SocialTrafficPoint)
		splitByDay   = make(map[string]dailyAudienceSplit)
		revByDay     = make(map[string]dailyRevenue)
		ypp          yppStanding
		monetized    *bool
	)

	if chCfg.client.hasOAuth() {
		lookback := analyticsRefreshDays
		if !cs.Initialized {
			lookback = s.backfillDays
		}
		startDay := core.DayOf(now.AddDate(0, 0, -(lookback - 1)))

		rows, err := chCfg.client.QueryDailyAnalytics(ctx, analyticsIDs, startDay, today)
		if err != nil {
			s.logger.Warn("youtube daily analytics unavailable", "channel", account, "error", err)
		} else {
			for _, r := range rows {
				dailyByDay[r.Day] = r
			}
		}

		if tMap, err := chCfg.client.QueryDailyTrafficSources(ctx, analyticsIDs, startDay, today); err != nil {
			s.logger.Debug("youtube traffic sources unavailable", "channel", account, "error", err)
		} else {
			trafficByDay = tMap
		}

		if sMap, err := chCfg.client.QueryDailySubscribedStatus(ctx, analyticsIDs, startDay, today); err != nil {
			s.logger.Debug("youtube subscribed status split unavailable", "channel", account, "error", err)
		} else {
			splitByDay = sMap
		}

		start365 := core.DayOf(now.AddDate(0, 0, -364))
		start90 := core.DayOf(now.AddDate(0, 0, -89))
		if st, err := chCfg.client.QueryYPPStanding(ctx, analyticsIDs, start365, start90, today); err != nil {
			s.logger.Warn("youtube YPP standing unavailable", "channel", account, "error", err)
		} else {
			ypp = st
		}

		if chCfg.trackRevenue && startDay <= settledEnd {
			revRows, err := chCfg.client.QueryDailyRevenue(ctx, analyticsIDs, startDay, settledEnd, s.currency)
			if err != nil {
				if isForbiddenOrUnauthorized(err) {
					f := false
					monetized = &f
					s.logger.Debug("youtube monetary analytics forbidden (channel likely not monetized or missing scope)", "channel", account)
				} else {
					s.logger.Warn("youtube monetary analytics unavailable", "channel", account, "error", err)
				}
			} else {
				t := true
				monetized = &t
				for _, rr := range revRows {
					revByDay[rr.Day] = rr
				}
			}
		}
	}

	// 1b. Optional YouTube Reporting API (`channel_reach_basic_a1`): bulk CSV
	//     thumbnail impressions & CTR (channel-wide and per video).
	if chCfg.trackReach && chCfg.client.hasOAuth() {
		reachEvents := s.pollReachReports(ctx, chCfg, cs, account, ch.ID, now, today)
		events = append(events, reachEvents...)
	}

	// 2. Emit daily profile snapshots.
	//    When Analytics daily rows exist, reconstruct historical daily
	//    subscriber levels backwards from today's subscriber count so first-run
	//    backfill immediately populates the Brand growth & watch-hours charts.
	if len(dailyByDay) > 0 {
		days := make([]string, 0, len(dailyByDay))
		for d := range dailyByDay {
			days = append(days, d)
		}
		sort.Strings(days)

		// Walk backwards from current subscriber count to estimate each day's
		// ending subscriber count.
		subAtEnd := make(map[string]int, len(days))
		runningSubs := ch.Subscribers
		for i := len(days) - 1; i >= 0; i-- {
			d := days[i]
			subAtEnd[d] = max(runningSubs, 0)
			runningSubs -= dailyByDay[d].NetSubscribers()
		}

		for _, d := range days {
			da := dailyByDay[d]
			dayTime, err := time.Parse(core.DayLayout, d)
			if err != nil {
				continue
			}
			occ := dayTime.Add(23*time.Hour + 59*time.Minute)
			if d == today {
				occ = now
			}
			sp := splitByDay[d]
			profile := core.SocialProfile{
				Account:                 account,
				AccountID:               ch.ID,
				DisplayName:             ch.Title,
				URL:                     ch.URL,
				Followers:               subAtEnd[d],
				Posts:                   ch.VideoCount,
				DayViews:                da.Views,
				DayWatchHours:           round2(da.WatchHours()),
				AvgViewDurationSec:      round2(da.AvgViewDurationSec),
				AvgViewPercentage:       round2(da.AvgViewPercentage),
				TrafficSources:          trafficByDay[d],
				SubscriberViews:         sp.SubscriberViews,
				NonSubscriberViews:      sp.NonSubscriberViews,
				SubscriberWatchHours:    sp.SubscriberWatchHours,
				NonSubscriberWatchHours: sp.NonSubscriberWatchHours,
			}
			if d == today {
				profile.LifetimeViews = ch.LifetimeViews
				profile.WatchHours365d = round2(ypp.WatchHours365d)
				profile.ShortsViews90d = ypp.ShortsViews90d
				profile.Monetized = monetized
			}
			events = append(events, s.profileEvent(account, ch.ID, d, occ, now, profile))
		}
	}

	// Always emit today's standing profile snapshot (even if Analytics has a
	// 1-2 day lag and didn't include `today` in dailyByDay, or in API-key mode).
	if _, hasToday := dailyByDay[today]; !hasToday {
		var dayViews int
		if prev, ok := cs.DayBaselines[yesterday]; ok && ch.LifetimeViews > prev.LifetimeViews {
			dayViews = ch.LifetimeViews - prev.LifetimeViews
		}
		profile := core.SocialProfile{
			Account:        account,
			AccountID:      ch.ID,
			DisplayName:    ch.Title,
			URL:            ch.URL,
			Followers:      ch.Subscribers,
			Posts:          ch.VideoCount,
			LifetimeViews:  ch.LifetimeViews,
			WatchHours365d: round2(ypp.WatchHours365d),
			ShortsViews90d: ypp.ShortsViews90d,
			DayViews:       dayViews,
			Monetized:      monetized,
		}
		events = append(events, s.profileEvent(account, ch.ID, today, now, now, profile))
	}

	// 3. Emit settled daily monetization ledger rows (KindAdRevenue).
	if len(revByDay) > 0 {
		revDays := make([]string, 0, len(revByDay))
		for d := range revByDay {
			if d <= settledEnd {
				revDays = append(revDays, d)
			}
		}
		sort.Strings(revDays)

		for _, d := range revDays {
			rr := revByDay[d]
			if rr.EstimatedRevenue <= 0 && rr.GrossRevenue <= 0 {
				continue
			}
			dayTime, err := time.Parse(core.DayLayout, d)
			if err != nil {
				continue
			}
			da := dailyByDay[d]
			rpm := 0.0
			if da.Views > 0 && rr.EstimatedRevenue > 0 {
				rpm = round2(rr.EstimatedRevenue / (float64(da.Views) / 1000.0))
			}
			revPayload := core.SocialRevenue{
				Account:            account,
				AccountID:          ch.ID,
				URL:                ch.URL,
				Currency:           s.currency,
				EstimatedRevenue:   round2(rr.EstimatedRevenue),
				AdRevenue:          round2(rr.AdRevenue),
				PremiumRevenue:     round2(rr.PremiumRevenue),
				GrossRevenue:       round2(rr.GrossRevenue),
				MonetizedPlaybacks: rr.MonetizedPlaybacks,
				AdImpressions:      rr.AdImpressions,
				CPM:                round2(rr.CPM),
				PlaybackCPM:        round2(rr.PlaybackCPM),
				Views:              da.Views,
				WatchHours:         round2(da.WatchHours()),
				RPM:                rpm,
			}
			raw, _ := json.Marshal(revPayload)
			events = append(events, core.Event{
				ID:         core.NewIDAt(now),
				Source:     Name,
				Kind:       core.KindAdRevenue,
				App:        account,
				OccurredAt: dayTime.Add(23*time.Hour + 59*time.Minute),
				ObservedAt: now,
				Day:        d,
				Amount:     round2(rr.EstimatedRevenue),
				Currency:   s.currency,
				Quantity:   0,
				IsLedger:   true,
				Silent:     true,
				DedupeKey:  fmt.Sprintf("%s:%s:%s:%s", Name, core.KindAdRevenue, ch.ID, d),
				Payload:    raw,
			})
		}
	}

	// 4. Recent videos -> KindSocialPost snapshots & KindPostBreakout drops.
	var (
		yestPosts       int
		yestImpressions int
		yestEngagements int
	)
	if s.trackPosts && ch.UploadsPlaylistID != "" {
		since := now.AddDate(0, 0, -s.postWindowDays)
		videos, err := chCfg.client.ListRecentVideos(ctx, ch.UploadsPlaylistID, since, s.maxPostsPerPoll)
		if err != nil {
			s.logger.Warn("youtube recent videos fetch failed", "channel", account, "error", err)
		} else {
			// Enrich recent videos with per-video Analytics (watch hours, AVD,
			// retention %, shares, and subscribers gained for Gateway scoring).
			var vidAnalytics map[string]videoAnalytics
			if chCfg.client.hasOAuth() && len(videos) > 0 {
				vIDs := make([]string, 0, len(videos))
				for _, v := range videos {
					vIDs = append(vIDs, v.ID)
				}
				vStart := core.DayOf(now.AddDate(0, 0, -(s.postWindowDays + 1)))
				if va, err := chCfg.client.QueryVideoAnalytics(ctx, analyticsIDs, vStart, today, vIDs); err != nil {
					s.logger.Debug("youtube per-video analytics unavailable", "channel", account, "error", err)
				} else {
					vidAnalytics = va
				}
			}

			for _, v := range videos {
				pub := v.PublishedAt
				if pub.IsZero() {
					pub = now
				}
				vDay := core.DayOf(pub)
				va := vidAnalytics[v.ID]
				sp := core.SocialPost{
					PostID:             v.ID,
					Account:            account,
					Text:               truncateRunes(v.Title, maxTitleRunes),
					URL:                v.URL,
					PublishedAt:        pub,
					Impressions:        v.Views,
					Likes:              v.Likes,
					Replies:            v.Comments,
					Reposts:            va.Shares,
					DurationSeconds:    v.DurationSeconds,
					WatchHours:         va.WatchHours,
					AvgViewDurationSec: va.AvgViewDurationSec,
					AvgViewPercentage:  va.AvgViewPercentage,
					SubscribersGained:  va.SubscribersGained,
					SubscribersLost:    va.SubscribersLost,
				}
				raw, _ := json.Marshal(sp)
				events = append(events, core.Event{
					ID:         core.NewIDAt(now),
					Source:     Name,
					Kind:       core.KindSocialPost,
					App:        account,
					OccurredAt: pub,
					ObservedAt: now,
					Day:        vDay,
					Quantity:   v.Views,
					Silent:     true,
					DedupeKey: core.SocialSnapshotKey(
						Name, core.KindSocialPost, v.ID, vDay,
						v.Views, v.Likes, v.Comments, va.Shares, v.DurationSeconds,
						va.WatchHours, va.AvgViewDurationSec, va.AvgViewPercentage, va.SubscribersGained,
					),
					Payload: raw,
				})

				if vDay == yesterday {
					yestPosts++
					yestImpressions += v.Views
					yestEngagements += sp.Engagements()
				}

				isBreakout := v.Views >= s.breakoutViews
				if isBreakout {
					if !cs.Initialized {
						// Record existing viral videos as baseline without replaying old drops.
						cs.BreakoutPosts[v.ID] = true
					} else if !cs.BreakoutPosts[v.ID] {
						cs.BreakoutPosts[v.ID] = true
						events = append(events, core.Event{
							ID:         core.NewIDAt(now),
							Source:     Name,
							Kind:       core.KindPostBreakout,
							App:        account,
							OccurredAt: now,
							ObservedAt: now,
							Day:        today,
							Quantity:   v.Views,
							DedupeKey:  fmt.Sprintf("%s:%s:%s", Name, core.KindPostBreakout, v.ID),
							Payload:    raw,
						})
					}
				}
			}
		}
	}

	// 5. Subscriber milestones.
	milestone := core.SocialFollowerMilestone(ch.Subscribers)
	if !cs.Initialized {
		cs.LastMilestone = milestone
	} else if milestone > cs.LastMilestone {
		for _, rung := range core.SocialFollowerMilestones {
			if rung > cs.LastMilestone && rung <= milestone {
				raw, _ := json.Marshal(map[string]any{
					"account":    account,
					"account_id": ch.ID,
					"url":        ch.URL,
					"followers":  ch.Subscribers,
					"milestone":  rung,
				})
				events = append(events, core.Event{
					ID:         core.NewIDAt(now),
					Source:     Name,
					Kind:       core.KindFollowersMilestone,
					App:        account,
					OccurredAt: now,
					ObservedAt: now,
					Day:        today,
					Quantity:   rung,
					DedupeKey:  fmt.Sprintf("%s:%s:%s:%d", Name, core.KindFollowersMilestone, ch.ID, rung),
					Payload:    raw,
				})
			}
		}
		cs.LastMilestone = milestone
	}

	// 6. Daily chest summary (KindSocialDay) for yesterday once initialized.
	if cs.Initialized && cs.LastDaySummary < yesterday {
		var (
			netSubs    int
			views      int
			engs       int
			watchHours float64
			hasYest    bool
		)
		if da, ok := dailyByDay[yesterday]; ok {
			netSubs = da.NetSubscribers()
			views = da.Views
			engs = da.Likes + da.Comments + da.Shares
			watchHours = round2(da.WatchHours())
			hasYest = true
		} else if prev, ok := cs.DayBaselines[yesterday]; ok {
			netSubs = ch.Subscribers - prev.Subscribers
			if ch.LifetimeViews > prev.LifetimeViews {
				views = ch.LifetimeViews - prev.LifetimeViews
			} else {
				views = yestImpressions
			}
			engs = yestEngagements
			hasYest = true
		}

		if hasYest {
			dayRev := 0.0
			dayCurr := ""
			if rr, ok := revByDay[yesterday]; ok && rr.EstimatedRevenue > 0 {
				dayRev = round2(rr.EstimatedRevenue)
				dayCurr = s.currency
			}
			summary := core.SocialDaySummary{
				Account:      account,
				URL:          ch.URL,
				Followers:    ch.Subscribers,
				NetFollowers: netSubs,
				Posts:        yestPosts,
				Impressions:  views,
				Engagements:  engs,
				WatchHours:   watchHours,
				Revenue:      dayRev,
				Currency:     dayCurr,
			}
			raw, _ := json.Marshal(summary)
			qty := netSubs
			if qty < 0 {
				qty = 0
			}
			yestTime, _ := time.Parse(core.DayLayout, yesterday)
			events = append(events, core.Event{
				ID:         core.NewIDAt(now),
				Source:     Name,
				Kind:       core.KindSocialDay,
				App:        account,
				OccurredAt: yestTime.Add(23*time.Hour + 59*time.Minute),
				ObservedAt: now,
				Day:        yesterday,
				Amount:     dayRev,
				Currency:   dayCurr,
				Quantity:   qty,
				Chest:      true,
				DedupeKey:  fmt.Sprintf("%s:%s:%s:%s", Name, core.KindSocialDay, ch.ID, yesterday),
				Payload:    raw,
			})
			cs.LastDaySummary = yesterday
		}
	}

	// Update rolling day baselines & prune stale entries.
	cs.DayBaselines[today] = dayRef{
		Subscribers:   ch.Subscribers,
		LifetimeViews: ch.LifetimeViews,
		Videos:        ch.VideoCount,
	}
	cutoff := core.DayOf(now.AddDate(0, 0, -7))
	for d := range cs.DayBaselines {
		if d < cutoff {
			delete(cs.DayBaselines, d)
		}
	}
	if !cs.Initialized {
		cs.Initialized = true
		cs.LastDaySummary = yesterday
	}

	return events, nil
}

func (s *Source) profileEvent(account, channelID, day string, occurred, observed time.Time, p core.SocialProfile) core.Event {
	raw, _ := json.Marshal(p)
	monFlag := -1
	if p.Monetized != nil {
		if *p.Monetized {
			monFlag = 1
		} else {
			monFlag = 0
		}
	}
	return core.Event{
		ID:         core.NewIDAt(observed),
		Source:     Name,
		Kind:       core.KindSocialProfile,
		App:        account,
		OccurredAt: occurred,
		ObservedAt: observed,
		Day:        day,
		Quantity:   p.Followers,
		Silent:     true,
		DedupeKey: core.SocialSnapshotKey(
			Name, core.KindSocialProfile, channelID, day,
			p.Followers, p.Posts, p.LifetimeViews, p.DayViews,
			round2(p.DayWatchHours), round2(p.WatchHours365d), p.ShortsViews90d,
			round2(p.AvgViewDurationSec), round2(p.AvgViewPercentage),
			p.SubscriberViews, p.NonSubscriberViews, len(p.TrafficSources), monFlag,
		),
		Payload: raw,
	}
}

func (s *Source) pollReachReports(
	ctx context.Context,
	chCfg resolvedChannel,
	cs *channelState,
	account, channelID string,
	now time.Time,
	today string,
) []core.Event {
	if cs.ReachJobID == "" {
		jobID, err := chCfg.client.EnsureReachJob(ctx)
		if err != nil {
			if isForbiddenOrUnauthorized(err) {
				s.logger.Debug("youtube reporting api unavailable (enable YouTube Reporting API for thumbnail impressions & CTR)", "channel", account)
			} else {
				s.logger.Warn("youtube reporting reach job setup failed", "channel", account, "error", err)
			}
			return nil
		}
		cs.ReachJobID = jobID
	}

	reports, err := chCfg.client.ListReachReports(ctx, cs.ReachJobID)
	if err != nil {
		if isForbiddenOrUnauthorized(err) {
			s.logger.Debug("youtube reporting list reports forbidden", "channel", account)
		} else {
			s.logger.Warn("youtube reporting list reports failed", "channel", account, "error", err)
		}
		return nil
	}

	var events []core.Event
	for _, rep := range reports {
		if rep.ID == "" || rep.DownloadURL == "" || cs.ProcessedReports[rep.ID] != "" {
			continue
		}
		byDay, err := chCfg.client.DownloadReachCSV(ctx, rep.DownloadURL, account, channelID)
		if err != nil {
			s.logger.Warn("youtube reach csv download failed", "channel", account, "report_id", rep.ID, "error", err)
			continue
		}
		days := make([]string, 0, len(byDay))
		for d := range byDay {
			days = append(days, d)
		}
		sort.Strings(days)

		for _, d := range days {
			agg := byDay[d]
			dayTime, err := time.Parse(core.DayLayout, d)
			if err != nil {
				continue
			}
			raw, _ := json.Marshal(agg)
			events = append(events, core.Event{
				ID:         core.NewIDAt(now),
				Source:     Name,
				Kind:       core.KindSocialReach,
				App:        account,
				OccurredAt: dayTime.Add(23*time.Hour + 58*time.Minute),
				ObservedAt: now,
				Day:        d,
				Quantity:   agg.ThumbnailImpressions,
				Silent:     true,
				DedupeKey: core.SocialSnapshotKey(
					Name, core.KindSocialReach, channelID, d,
					agg.ThumbnailImpressions, round2(agg.ThumbnailClicks), len(agg.ByVideo),
				),
				Payload: raw,
			})
		}
		cs.ProcessedReports[rep.ID] = today
	}

	// Prune processed report IDs older than 120 days to keep state compact.
	pruneBefore := core.DayOf(now.AddDate(0, 0, -120))
	for id, seenDay := range cs.ProcessedReports {
		if seenDay != "" && seenDay < pruneBefore {
			delete(cs.ProcessedReports, id)
		}
	}
	return events
}

// ------------------------------------------------------------------ check

// Check implements core.Checker so `loot check` verifies every channel's
// credentials, uploads access, Analytics access, and monetary access.
func (s *Source) Check(ctx context.Context) error {
	now := s.now().UTC()
	endDay := core.DayOf(now.AddDate(0, 0, -revenueLagDays))
	startDay := core.DayOf(now.AddDate(0, 0, -7))

	var warnings []string

	for _, chCfg := range s.channels {
		ch, err := chCfg.client.GetChannel(ctx, chCfg.id)
		if err != nil {
			return fmt.Errorf("channel %s: %w", chCfg.id, err)
		}
		account := ch.AccountName()

		if s.trackPosts && ch.UploadsPlaylistID != "" {
			if _, err := chCfg.client.ListRecentVideos(ctx, ch.UploadsPlaylistID, now.AddDate(0, 0, -s.postWindowDays), 5); err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: uploads list failed (%v)", account, err))
			}
		}

		if !chCfg.client.hasOAuth() {
			warnings = append(warnings, fmt.Sprintf("%s: API key mode (public stats only; add OAuth for watch hours & revenue)", account))
			continue
		}

		analyticsIDs := "channel==MINE"
		if chCfg.id != "mine" {
			analyticsIDs = "channel==" + ch.ID
		}

		if _, err := chCfg.client.QueryDailyAnalytics(ctx, analyticsIDs, startDay, core.DayOf(now)); err != nil {
			return fmt.Errorf("%s: YouTube Analytics API failed: %w", account, err)
		}

		if chCfg.trackRevenue {
			if _, err := chCfg.client.QueryDailyRevenue(ctx, analyticsIDs, startDay, endDay, s.currency); err != nil {
				if isForbiddenOrUnauthorized(err) {
					warnings = append(warnings, fmt.Sprintf("%s: monetary analytics not enabled (channel not yet in YPP or missing yt-analytics-monetary.readonly scope)", account))
				} else {
					warnings = append(warnings, fmt.Sprintf("%s: monetary analytics check failed (%v)", account, err))
				}
			}
		}

		if chCfg.trackReach {
			if err := chCfg.client.CheckReporting(ctx); err != nil {
				if isForbiddenOrUnauthorized(err) {
					warnings = append(warnings, fmt.Sprintf("%s: YouTube Reporting API not enabled (optional — enable it in Google Cloud Console for thumbnail impressions & CTR)", account))
				} else {
					warnings = append(warnings, fmt.Sprintf("%s: YouTube Reporting API check failed (%v)", account, err))
				}
			}
		}
	}

	if len(warnings) > 0 {
		return core.Warning{Msg: strings.Join(warnings, "; ")}
	}
	return nil
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
