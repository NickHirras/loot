// Package facebook polls the Meta Graph API for Facebook Page personal-brand
// metrics (followers) and recent published posts' performance (views via
// post_media_view, reactions, comments, shares).
//
// Like X and Instagram, it emits Loot's shared platform-agnostic social events
// so Facebook Pages drop straight into the Brand tab, rarity rules, follower
// milestones, breakout post drops, and daily chests.
//
// Note: Meta's Graph API only supports Facebook Pages, not personal profiles.
package facebook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nickhirras/loot/internal/core"
)

// Name is the source identifier used on every event this package emits.
const Name = "facebook"

const (
	defaultPollInterval        = 3 * time.Hour
	defaultPostWindowDays      = 14
	defaultMaxPostsPerPoll     = 25
	defaultBreakoutImpressions = 10_000
	maxPostTextRunes           = 200
)

// PageConfig configures one Facebook Page with optional per-page token and
// base URL overrides (for example, mixing Pages managed by a Meta Business
// system user token with a Page that uses its own Page Access Token).
type PageConfig struct {
	ID          string
	AccessToken string
	BaseURL     string
}

// Options configures a Facebook Page polling source.
type Options struct {
	// AccessToken is the default Meta Business System User token (with
	// pages_read_engagement, read_insights, and pages_show_list; Loot resolves
	// per-Page tokens via /me/accounts automatically) or Page Access Token.
	// Optional when every entry in Targets sets its own AccessToken.
	AccessToken string
	// Pages lists numeric Facebook Page IDs sharing the default AccessToken.
	// Combined with Targets when both are set.
	Pages []string
	// Targets lists Pages with optional per-page credentials/base URL.
	Targets []PageConfig
	// APIVersion pins the Graph API version. Empty uses DefaultAPIVersion.
	APIVersion string
	// BaseURL overrides graph.facebook.com (for tests or proxies).
	BaseURL             string
	PollInterval        time.Duration
	TrackPosts          *bool
	PostWindowDays      int
	MaxPostsPerPoll     int
	BreakoutImpressions int
	Client              *http.Client
	Logger              *slog.Logger
	Now                 func() time.Time
}

type resolvedPage struct {
	id     string
	client *client
}

// Source polls one or more Facebook Pages.
type Source struct {
	pages               []resolvedPage
	interval            time.Duration
	trackPosts          bool
	postWindowDays      int
	maxPostsPerPoll     int
	breakoutImpressions int
	logger              *slog.Logger
	now                 func() time.Time
}

// New constructs a Facebook Page source after validating options.
func New(opts Options) (*Source, error) {
	defaultToken := strings.TrimSpace(opts.AccessToken)

	apiVersion := strings.TrimSpace(opts.APIVersion)
	if apiVersion == "" {
		apiVersion = DefaultAPIVersion
	}
	if !strings.HasPrefix(apiVersion, "v") {
		apiVersion = "v" + apiVersion
	}

	defaultBaseURL := strings.TrimSpace(opts.BaseURL)
	if defaultBaseURL == "" {
		defaultBaseURL = DefaultBaseURL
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

	rawTargets := make([]PageConfig, 0, len(opts.Pages)+len(opts.Targets))
	for _, id := range opts.Pages {
		rawTargets = append(rawTargets, PageConfig{ID: id})
	}
	rawTargets = append(rawTargets, opts.Targets...)

	var pages []resolvedPage
	seen := make(map[string]bool)
	for _, raw := range rawTargets {
		id := strings.TrimSpace(raw.ID)
		if id == "" {
			continue
		}
		if !allDigits(id) {
			return nil, fmt.Errorf("facebook: page %q must be a numeric Facebook Page ID", raw.ID)
		}
		if seen[id] {
			continue
		}
		seen[id] = true

		tok := strings.TrimSpace(raw.AccessToken)
		if tok == "" {
			tok = defaultToken
		}
		if tok == "" {
			return nil, fmt.Errorf("facebook: access_token is required for page %q", id)
		}

		baseURL := strings.TrimSpace(raw.BaseURL)
		if baseURL == "" {
			baseURL = defaultBaseURL
		}

		pages = append(pages, resolvedPage{
			id: id,
			client: &client{
				baseURL:    baseURL,
				apiVersion: apiVersion,
				token:      tok,
				http:       httpClient,
				now:        nowFn,
			},
		})
	}
	if len(pages) == 0 {
		if defaultToken == "" {
			return nil, errors.New("facebook: access_token is required")
		}
		return nil, errors.New("facebook: at least one numeric page ID is required")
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
	if maxPosts < 1 {
		maxPosts = 1
	}
	if maxPosts > 100 {
		maxPosts = 100
	}
	breakoutImpr := opts.BreakoutImpressions
	if breakoutImpr <= 0 {
		breakoutImpr = defaultBreakoutImpressions
	}

	return &Source{
		pages:               pages,
		interval:            interval,
		trackPosts:          trackPosts,
		postWindowDays:      windowDays,
		maxPostsPerPoll:     maxPosts,
		breakoutImpressions: breakoutImpr,
		logger:              logger,
		now:                 nowFn,
	}, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// Name returns the source id ("facebook").
func (s *Source) Name() string { return Name }

// PollInterval returns how often Poll runs.
func (s *Source) PollInterval() time.Duration { return s.interval }

// Check verifies every configured Page's token, profile, and (when track_posts
// is enabled) published posts and post insights access.
func (s *Source) Check(ctx context.Context) error {
	cache := make(map[string]map[string]string)
	var warnings []string
	for _, target := range s.pages {
		tok := resolvePageToken(ctx, cache, target)
		page, err := target.client.fetchPage(ctx, target.id, tok)
		if err != nil {
			return err
		}
		if !s.trackPosts {
			continue
		}
		targetID := page.ID
		if targetID == "" {
			targetID = target.id
		}
		posts, err := target.client.fetchRecentPosts(ctx, targetID, tok, time.Time{}, 1)
		if err != nil {
			return err
		}
		if len(posts) == 0 {
			continue
		}
		if _, err := target.client.fetchPostInsights(ctx, posts[0].ID, tok); err != nil {
			label := target.id
			if page.Name != "" {
				label = page.Name
			}
			if isPermissionError(err) {
				warnings = append(warnings, fmt.Sprintf("%s: page and posts work, but insights permission is missing (views/reactions/comments will be 0); grant read_insights on the Page token", label))
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: page works, but insights check on latest post failed: %v", label, err))
			}
		}
	}
	if len(warnings) > 0 {
		return core.Warning{Msg: "facebook: " + strings.Join(warnings, "; ")}
	}
	return nil
}

func resolvePageToken(ctx context.Context, cache map[string]map[string]string, target resolvedPage) string {
	cacheKey := target.client.baseURL + "\x00" + target.client.token
	pageTokens, ok := cache[cacheKey]
	if !ok {
		pageTokens = target.client.fetchPageTokens(ctx)
		cache[cacheKey] = pageTokens
	}
	if tok := pageTokens[target.id]; tok != "" {
		return tok
	}
	return target.client.token
}

type pollState struct {
	RateLimitedUntil time.Time            `json:"rate_limited_until,omitempty"`
	Pages            map[string]pageState `json:"pages,omitempty"`
}

type pageState struct {
	PageID           string          `json:"page_id,omitempty"`
	Username         string          `json:"username,omitempty"`
	Name             string          `json:"name,omitempty"`
	Initialized      bool            `json:"initialized,omitempty"`
	HighestMilestone int             `json:"highest_milestone,omitempty"`
	LastDay          string          `json:"last_day,omitempty"`
	LastDayFollowers int             `json:"last_day_followers,omitempty"`
	PrevDayFollowers int             `json:"prev_day_followers,omitempty"`
	BreakoutSent     map[string]bool `json:"breakout_sent,omitempty"`
}

// Poll fetches current Page metrics (and optionally recent posts and their
// views/reactions/comments/shares) for every configured Facebook Page.
func (s *Source) Poll(ctx context.Context, rawState []byte) ([]core.Event, []byte, error) {
	var st pollState
	if len(rawState) > 0 {
		_ = json.Unmarshal(rawState, &st)
	}
	if st.Pages == nil {
		st.Pages = make(map[string]pageState)
	}

	now := s.now().UTC()
	if !st.RateLimitedUntil.IsZero() && now.Before(st.RateLimitedUntil) {
		s.logger.Info("facebook: rate limit still active, skipping poll", "until", st.RateLimitedUntil.Format(time.RFC3339))
		return nil, rawState, nil
	}

	// Best-effort exchange of System User / User tokens -> per-Page tokens,
	// cached per (baseURL, token) so multiple Pages sharing a token only call
	// /me/accounts once.
	tokenCache := make(map[string]map[string]string)

	today := core.DayOf(now)
	var events []core.Event
	var errs []string
	rateLimited := false

	for _, target := range s.pages {
		if rateLimited {
			break
		}
		pageID := target.id
		pg := st.Pages[pageID]
		if pg.BreakoutSent == nil {
			pg.BreakoutSent = make(map[string]bool)
		}

		tok := resolvePageToken(ctx, tokenCache, target)
		pageResp, err := target.client.fetchPage(ctx, pageID, tok)
		if err != nil {
			var rl rateLimitError
			if errors.As(err, &rl) {
				st.RateLimitedUntil = rl.Until
				s.logger.Info("facebook: rate limit exhausted, pausing polls", "until", rl.Until.Format(time.RFC3339))
				rateLimited = true
				break
			}
			errs = append(errs, fmt.Sprintf("page %s: %v", pageID, err))
			continue
		}

		resolvedID := pageResp.ID
		if resolvedID == "" {
			resolvedID = pageID
		}
		pg.PageID = resolvedID

		username := strings.TrimPrefix(strings.TrimSpace(pageResp.Username), "@")
		if username != "" {
			pg.Username = username
		} else {
			username = pg.Username
		}
		name := strings.TrimSpace(pageResp.Name)
		if name != "" {
			pg.Name = name
		} else {
			name = pg.Name
		}

		var appName, displayName, entityKey string
		if username != "" {
			appName = "@" + username
			displayName = name
			entityKey = strings.ToLower(username)
		} else if name != "" {
			appName = name
			entityKey = strings.ToLower(resolvedID)
		} else {
			appName = resolvedID
			entityKey = strings.ToLower(resolvedID)
		}

		profileURL := strings.TrimSpace(pageResp.Link)
		if profileURL == "" {
			if username != "" {
				profileURL = "https://www.facebook.com/" + username
			} else {
				profileURL = "https://www.facebook.com/" + resolvedID
			}
		}

		followers := pageResp.FollowersCount
		if followers == 0 && pageResp.FanCount > 0 {
			followers = pageResp.FanCount
		}

		// Fetch recent published posts and views if enabled.
		var posts []core.SocialPost
		if s.trackPosts {
			since := now.AddDate(0, 0, -s.postWindowDays)
			rawPosts, err := target.client.fetchRecentPosts(ctx, resolvedID, tok, since, s.maxPostsPerPoll)
			if err != nil {
				var rl rateLimitError
				if errors.As(err, &rl) {
					st.RateLimitedUntil = rl.Until
					s.logger.Info("facebook: rate limit exhausted fetching posts", "until", rl.Until.Format(time.RFC3339))
					rateLimited = true
				} else {
					errs = append(errs, fmt.Sprintf("%s posts: %v", appName, err))
				}
			}

			insightsPermDenied := false
			for _, rp := range rawPosts {
				var ins postInsights
				if !insightsPermDenied && !rateLimited {
					ins, err = target.client.fetchPostInsights(ctx, rp.ID, tok)
					if err != nil {
						var rl rateLimitError
						if errors.As(err, &rl) {
							st.RateLimitedUntil = rl.Until
							s.logger.Info("facebook: rate limit exhausted fetching post insights", "until", rl.Until.Format(time.RFC3339))
							rateLimited = true
						} else if isPermissionError(err) {
							insightsPermDenied = true
							s.logger.Warn("facebook: insights permission denied; recording post metadata and shares only", "page", appName, "error", err)
						} else {
							s.logger.Debug("facebook: skipping unavailable insights for post", "page", appName, "post_id", rp.ID, "error", err)
						}
					}
				}

				pub := parseTimestamp(rp.CreatedTime)
				if pub.IsZero() {
					pub = now
				}
				text := strings.TrimSpace(rp.Message)
				if text == "" {
					text = strings.TrimSpace(rp.Story)
				}
				shares := ins.Shares
				if rp.Shares != nil && rp.Shares.Count > shares {
					shares = rp.Shares.Count
				}

				posts = append(posts, core.SocialPost{
					PostID:      rp.ID,
					Account:     appName,
					Text:        trimText(text, maxPostTextRunes),
					URL:         strings.TrimSpace(rp.PermalinkURL),
					PublishedAt: pub,
					Impressions: ins.Views,
					Likes:       ins.Reactions,
					Replies:     ins.Comments,
					Reposts:     shares,
				})
			}
		}

		// 1. Silent profile snapshot for today.
		profile := core.SocialProfile{
			Account:     appName,
			AccountID:   resolvedID,
			DisplayName: displayName,
			URL:         profileURL,
			Followers:   followers,
		}
		profilePayload, _ := json.Marshal(profile)
		events = append(events, core.Event{
			Source:     Name,
			Kind:       core.KindSocialProfile,
			App:        appName,
			OccurredAt: now,
			Day:        today,
			Quantity:   followers,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey(Name, core.KindSocialProfile, entityKey, today, followers),
			Payload:    profilePayload,
		})

		// 2. Day rollover -> emit yesterday's chest summary once.
		if pg.Initialized && pg.LastDay != "" && pg.LastDay < today {
			netFollowers := pg.LastDayFollowers - pg.PrevDayFollowers
			var dayImpr, dayEng, postRows int
			for _, p := range posts {
				if core.DayOf(p.PublishedAt) == pg.LastDay {
					postRows++
					dayImpr += p.Impressions
					dayEng += p.Engagements()
				}
			}

			if netFollowers != 0 || postRows > 0 || dayImpr > 0 {
				summary := core.SocialDaySummary{
					Account:      appName,
					URL:          profileURL,
					Followers:    pg.LastDayFollowers,
					NetFollowers: netFollowers,
					Posts:        postRows,
					Impressions:  dayImpr,
					Engagements:  dayEng,
				}
				sumPayload, _ := json.Marshal(summary)
				qty := max(netFollowers, 0)
				dayEnd, _ := time.Parse(core.DayLayout, pg.LastDay)
				events = append(events, core.Event{
					Source:     Name,
					Kind:       core.KindSocialDay,
					App:        appName,
					OccurredAt: dayEnd.Add(23*time.Hour + 59*time.Minute),
					Day:        pg.LastDay,
					Quantity:   qty,
					Chest:      true,
					DedupeKey:  fmt.Sprintf("%s:%s:%s:%s", Name, core.KindSocialDay, entityKey, pg.LastDay),
					Payload:    sumPayload,
				})
			}

			pg.PrevDayFollowers = pg.LastDayFollowers
		}

		// 3. Follower milestones (baseline on first poll).
		if !pg.Initialized {
			pg.HighestMilestone = core.SocialFollowerMilestone(followers)
			pg.PrevDayFollowers = followers
		} else {
			for _, rung := range core.SocialFollowerMilestones {
				if rung > pg.HighestMilestone && followers >= rung {
					pg.HighestMilestone = rung
					mp, _ := json.Marshal(map[string]any{
						"account":   appName,
						"followers": followers,
						"milestone": rung,
						"url":       profileURL,
					})
					events = append(events, core.Event{
						Source:     Name,
						Kind:       core.KindFollowersMilestone,
						App:        appName,
						OccurredAt: now,
						Day:        today,
						Quantity:   rung,
						DedupeKey:  fmt.Sprintf("%s:%s:%s:%d", Name, core.KindFollowersMilestone, entityKey, rung),
						Payload:    mp,
					})
				}
			}
		}

		// 4. Recent post snapshots + breakout drops.
		for _, sp := range posts {
			pubDay := core.DayOf(sp.PublishedAt)
			postPayload, _ := json.Marshal(sp)
			events = append(events, core.Event{
				Source:     Name,
				Kind:       core.KindSocialPost,
				App:        appName,
				OccurredAt: sp.PublishedAt,
				Day:        pubDay,
				Quantity:   sp.Impressions,
				Silent:     true,
				DedupeKey: core.SocialSnapshotKey(
					Name, core.KindSocialPost, sp.PostID, pubDay,
					sp.Impressions, sp.Likes, sp.Replies, sp.Reposts, sp.Quotes, sp.Bookmarks,
				),
				Payload: postPayload,
			})

			isBreakout := s.breakoutImpressions > 0 && sp.Impressions >= s.breakoutImpressions
			if isBreakout && !pg.BreakoutSent[sp.PostID] {
				pg.BreakoutSent[sp.PostID] = true
				if pg.Initialized {
					events = append(events, core.Event{
						Source:     Name,
						Kind:       core.KindPostBreakout,
						App:        appName,
						OccurredAt: now,
						Day:        today,
						Quantity:   sp.Impressions,
						DedupeKey:  fmt.Sprintf("%s:%s:%s", Name, core.KindPostBreakout, sp.PostID),
						Payload:    postPayload,
					})
				}
			}
		}

		// Keep BreakoutSent bounded.
		if len(pg.BreakoutSent) > 250 {
			keep := make(map[string]bool, len(posts))
			for _, sp := range posts {
				if pg.BreakoutSent[sp.PostID] {
					keep[sp.PostID] = true
				}
			}
			pg.BreakoutSent = keep
		}

		pg.Initialized = true
		pg.LastDay = today
		pg.LastDayFollowers = followers
		st.Pages[pageID] = pg
	}

	nextState, err := json.Marshal(st)
	if err != nil {
		return events, rawState, fmt.Errorf("marshal facebook state: %w", err)
	}
	if len(errs) > 0 && len(events) == 0 {
		return nil, nextState, errors.New(strings.Join(errs, "; "))
	}
	if len(errs) > 0 {
		s.logger.Warn("facebook: partial poll errors", "errors", strings.Join(errs, "; "))
	}
	return events, nextState, nil
}

func trimText(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= maxRunes-1 {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

var (
	_ core.Source  = (*Source)(nil)
	_ core.Checker = (*Source)(nil)
)
