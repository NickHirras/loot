// Package threads polls the Meta Threads Graph API (graph.threads.net) for
// personal-brand profile metrics (followers via threads_insights) and recent
// posts' performance (views, likes, replies, reposts, quotes, shares).
//
// It emits Loot's shared platform-agnostic social event kinds so Threads
// accounts drop straight into the Brand tab, rarity rules, follower milestones,
// breakout post drops, and daily chests alongside X, Instagram, and Facebook.
package threads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
const Name = "threads"

const (
	defaultPollInterval        = 3 * time.Hour
	defaultPostWindowDays      = 14
	defaultMaxPostsPerPoll     = 25
	defaultBreakoutImpressions = 10_000
	maxPostTextRunes           = 200
	// Meta requires a long-lived Threads token to be at least 24 hours old
	// before /refresh_access_token accepts it. We wait 25h for clock skew,
	// then refresh automatically once 30 days or fewer remain on its 60-day TTL.
	tokenMinRefreshAge   = 25 * time.Hour
	tokenRefreshLeadTime = 30 * 24 * time.Hour
	defaultTokenTTL      = 60 * 24 * time.Hour
)

// AccountConfig configures one Threads account with optional per-account token
// and base URL overrides so multiple personal and business Threads profiles
// can be tracked side by side.
type AccountConfig struct {
	ID          string
	AccessToken string
	BaseURL     string
}

// Options configures a Threads polling source.
type Options struct {
	// AccessToken is the default long-lived Threads user access token
	// (requires threads_basic and threads_manage_insights). Optional when
	// every entry in Targets sets its own AccessToken.
	AccessToken string
	// Accounts lists numeric Threads user IDs (or "me") sharing the default
	// AccessToken. Combined with Targets when both are set.
	Accounts []string
	// Targets lists accounts with optional per-account credentials/base URL.
	Targets []AccountConfig
	// APIVersion pins the Threads API version. Empty uses DefaultAPIVersion.
	APIVersion string
	// BaseURL overrides DefaultBaseURL (https://graph.threads.net).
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

type resolvedAccount struct {
	id       string
	stateKey string
	client   *client
}

// Source polls Threads for one or more accounts.
type Source struct {
	accounts            []resolvedAccount
	interval            time.Duration
	trackPosts          bool
	postWindowDays      int
	maxPostsPerPoll     int
	breakoutImpressions int
	logger              *slog.Logger
	now                 func() time.Time
}

// New constructs a Threads source after validating options.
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

	rawTargets := make([]AccountConfig, 0, len(opts.Accounts)+len(opts.Targets))
	for _, id := range opts.Accounts {
		rawTargets = append(rawTargets, AccountConfig{ID: id})
	}
	rawTargets = append(rawTargets, opts.Targets...)

	var accounts []resolvedAccount
	seen := make(map[string]bool)
	meCount := 0
	for _, raw := range rawTargets {
		id := strings.TrimSpace(raw.ID)
		if id == "" {
			continue
		}
		if strings.EqualFold(id, "me") {
			id = "me"
		} else if !allDigits(id) {
			return nil, fmt.Errorf("threads: account %q must be a numeric Threads user ID or \"me\"", raw.ID)
		}

		tok := strings.TrimSpace(raw.AccessToken)
		if tok == "" {
			tok = defaultToken
		}
		if tok == "" {
			return nil, fmt.Errorf("threads: access_token is required for account %q", id)
		}

		baseURL := strings.TrimSpace(raw.BaseURL)
		if baseURL == "" {
			baseURL = defaultBaseURL
		}

		dedupeKey := id
		stateKey := strings.ToLower(id)
		if id == "me" {
			// Allow multiple "me" accounts when each carries a distinct token.
			dedupeKey = "me:" + tokenFingerprint(tok)
			if meCount > 0 {
				stateKey = dedupeKey
			}
		}
		if seen[dedupeKey] {
			continue
		}
		seen[dedupeKey] = true
		if id == "me" {
			meCount++
		}

		accounts = append(accounts, resolvedAccount{
			id:       id,
			stateKey: stateKey,
			client: &client{
				baseURL:    baseURL,
				apiVersion: apiVersion,
				token:      tok,
				http:       httpClient,
				now:        nowFn,
			},
		})
	}
	if len(accounts) == 0 {
		if defaultToken == "" {
			return nil, errors.New("threads: access_token is required")
		}
		return nil, errors.New("threads: at least one account ID (or \"me\") is required")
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
		accounts:            accounts,
		interval:            interval,
		trackPosts:          trackPosts,
		postWindowDays:      windowDays,
		maxPostsPerPoll:     maxPosts,
		breakoutImpressions: breakoutImpr,
		logger:              logger,
		now:                 nowFn,
	}, nil
}

func tokenFingerprint(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])[:10]
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// Name returns the source id ("threads").
func (s *Source) Name() string { return Name }

// PollInterval returns how often Poll runs.
func (s *Source) PollInterval() time.Duration { return s.interval }

// Check verifies every configured account's token, profile, user insights
// (followers_count), and (when track_posts is enabled) recent threads and post
// insights permissions.
func (s *Source) Check(ctx context.Context) error {
	var warnings []string
	for _, target := range s.accounts {
		prof, err := target.client.fetchProfile(ctx, target.id)
		if err != nil {
			return err
		}
		label := target.id
		if prof.Username != "" {
			label = "@" + prof.Username
		}
		targetID := prof.ID
		if targetID == "" {
			targetID = target.id
		}

		if _, err := target.client.fetchFollowers(ctx, targetID); err != nil {
			if isPermissionError(err) {
				warnings = append(warnings, fmt.Sprintf("%s: profile works, but threads_manage_insights permission is missing (followers and post metrics will be 0); grant threads_manage_insights", label))
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: profile works, but followers_count check failed: %v", label, err))
			}
			continue
		}

		if !s.trackPosts {
			continue
		}
		posts, err := target.client.fetchRecentThreads(ctx, targetID, time.Time{}, 1)
		if err != nil {
			return err
		}
		if len(posts) == 0 {
			continue
		}
		if _, err := target.client.fetchPostInsights(ctx, posts[0].ID); err != nil {
			if isPermissionError(err) {
				warnings = append(warnings, fmt.Sprintf("%s: profile and threads work, but post insights permission is missing; grant threads_manage_insights", label))
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: profile works, but insights check on latest post failed: %v", label, err))
			}
		}
	}
	if len(warnings) > 0 {
		return core.Warning{Msg: "threads: " + strings.Join(warnings, "; ")}
	}
	return nil
}

type pollState struct {
	RateLimitedUntil time.Time               `json:"rate_limited_until,omitempty"`
	Accounts         map[string]accountState `json:"accounts,omitempty"`
}

type accountState struct {
	AccountID           string          `json:"account_id,omitempty"`
	Username            string          `json:"username,omitempty"`
	AccessToken         string          `json:"access_token,omitempty"`
	ConfiguredTokenHash string          `json:"configured_token_hash,omitempty"`
	TokenFirstSeenAt    time.Time       `json:"token_first_seen_at,omitempty"`
	TokenRefreshedAt    time.Time       `json:"token_refreshed_at,omitempty"`
	TokenExpiresAt      time.Time       `json:"token_expires_at,omitempty"`
	Initialized         bool            `json:"initialized,omitempty"`
	HighestMilestone    int             `json:"highest_milestone,omitempty"`
	LastDay             string          `json:"last_day,omitempty"`
	LastDayFollowers    int             `json:"last_day_followers,omitempty"`
	PrevDayFollowers    int             `json:"prev_day_followers,omitempty"`
	BreakoutSent        map[string]bool `json:"breakout_sent,omitempty"`
}

// TokenHealth reports the soonest-expiring Threads token within Loot's warning
// window so the dashboard header can warn before polling stops.
func (s *Source) TokenHealth(rawState []byte, now time.Time) *core.TokenHealth {
	if len(rawState) == 0 {
		return nil
	}
	var st pollState
	if err := json.Unmarshal(rawState, &st); err != nil {
		return nil
	}
	now = now.UTC()
	var earliest *core.TokenHealth
	for key, acc := range st.Accounts {
		if acc.TokenExpiresAt.IsZero() {
			continue
		}
		rem := acc.TokenExpiresAt.Sub(now)
		if rem > core.TokenExpiryWarningWindow {
			continue
		}
		daysLeft := max(0, int(rem.Hours()/24))
		label := key
		if acc.Username != "" {
			label = "@" + acc.Username
		}
		var msg string
		if rem <= 0 {
			msg = fmt.Sprintf("%s token expired on %s; generate a new token (see docs/sources/threads.md)", label, acc.TokenExpiresAt.UTC().Format(core.DayLayout))
		} else {
			msg = fmt.Sprintf("%s token expires in %d day(s) (%s); auto-refresh has not renewed it yet", label, daysLeft, acc.TokenExpiresAt.UTC().Format(core.DayLayout))
		}
		cand := &core.TokenHealth{
			Account:   label,
			ExpiresAt: acc.TokenExpiresAt.UTC(),
			DaysLeft:  daysLeft,
			Warning:   msg,
		}
		if earliest == nil || cand.ExpiresAt.Before(earliest.ExpiresAt) {
			earliest = cand
		}
	}
	return earliest
}

// prepareClient selects the active token for target (adopting any newly
// replaced configured token, or using the persisted auto-refreshed token) and
// proactively refreshes long-lived tokens so they stay alive indefinitely.
func (s *Source) prepareClient(ctx context.Context, target resolvedAccount, acc *accountState, now time.Time) *client {
	cfgTok := target.client.token
	cfgHash := tokenFingerprint(cfgTok)
	if acc.ConfiguredTokenHash != cfgHash {
		acc.ConfiguredTokenHash = cfgHash
		acc.AccessToken = cfgTok
		acc.TokenFirstSeenAt = now
		acc.TokenRefreshedAt = time.Time{}
		acc.TokenExpiresAt = time.Time{}
	}
	activeTok := strings.TrimSpace(acc.AccessToken)
	if activeTok == "" {
		activeTok = cfgTok
		acc.AccessToken = activeTok
	}
	if acc.TokenFirstSeenAt.IsZero() {
		acc.TokenFirstSeenAt = now
	}

	reqClient := *target.client
	reqClient.token = activeTok

	shouldRefresh := false
	switch {
	case acc.TokenRefreshedAt.IsZero():
		// First proactive refresh once the configured token is >24h old so
		// Loot learns its exact expiry and begins rotating it automatically.
		shouldRefresh = now.Sub(acc.TokenFirstSeenAt) >= tokenMinRefreshAge
	case !acc.TokenExpiresAt.IsZero():
		shouldRefresh = acc.TokenExpiresAt.Sub(now) <= tokenRefreshLeadTime &&
			now.Sub(acc.TokenRefreshedAt) >= tokenMinRefreshAge
	}

	if shouldRefresh {
		newTok, expiresIn, err := reqClient.refreshAccessToken(ctx)
		if err != nil {
			s.logger.Warn("threads: automatic token refresh failed; continuing with current token", "account", target.id, "error", err)
		} else {
			acc.AccessToken = newTok
			acc.TokenRefreshedAt = now
			ttl := defaultTokenTTL
			if expiresIn > 0 {
				ttl = time.Duration(expiresIn) * time.Second
			}
			acc.TokenExpiresAt = now.Add(ttl)
			reqClient.token = newTok
			s.logger.Info("threads: refreshed long-lived access token", "account", target.id, "expires_at", acc.TokenExpiresAt.Format(time.RFC3339))
		}
	}

	return &reqClient
}

// Poll fetches current profile follower counts (and optionally recent threads
// metrics) for every configured Threads account.
func (s *Source) Poll(ctx context.Context, rawState []byte) ([]core.Event, []byte, error) {
	var st pollState
	if len(rawState) > 0 {
		_ = json.Unmarshal(rawState, &st)
	}
	if st.Accounts == nil {
		st.Accounts = make(map[string]accountState)
	}

	now := s.now().UTC()
	if !st.RateLimitedUntil.IsZero() && now.Before(st.RateLimitedUntil) {
		s.logger.Info("threads: rate limit still active, skipping poll", "until", st.RateLimitedUntil.Format(time.RFC3339))
		return nil, rawState, nil
	}

	today := core.DayOf(now)
	var events []core.Event
	var errs []string
	rateLimited := false

	for _, target := range s.accounts {
		if rateLimited {
			break
		}
		accRef := target.id
		stateKey := target.stateKey
		acc := st.Accounts[stateKey]
		if acc.BreakoutSent == nil {
			acc.BreakoutSent = make(map[string]bool)
		}

		reqClient := s.prepareClient(ctx, target, &acc, now)
		st.Accounts[stateKey] = acc

		prof, err := reqClient.fetchProfile(ctx, accRef)
		if err != nil {
			var rl rateLimitError
			if errors.As(err, &rl) {
				st.RateLimitedUntil = rl.Until
				s.logger.Info("threads: rate limit exhausted, pausing polls", "until", rl.Until.Format(time.RFC3339))
				rateLimited = true
				break
			}
			errs = append(errs, fmt.Sprintf("%s: %v", accRef, err))
			continue
		}

		accountID := prof.ID
		if accountID == "" {
			accountID = accRef
		}
		acc.AccountID = accountID

		username := strings.TrimPrefix(strings.TrimSpace(prof.Username), "@")
		if username != "" {
			acc.Username = username
		} else {
			username = acc.Username
		}

		appName := accountID
		entityKey := strings.ToLower(accountID)
		profileURL := ""
		if username != "" {
			appName = "@" + username
			entityKey = strings.ToLower(username)
			profileURL = "https://www.threads.com/@" + username
		}

		insightsTarget := accountID
		if accRef == "me" && accountID == "" {
			insightsTarget = "me"
		}

		followers, err := reqClient.fetchFollowers(ctx, insightsTarget)
		if err != nil {
			var rl rateLimitError
			if errors.As(err, &rl) {
				st.RateLimitedUntil = rl.Until
				s.logger.Info("threads: rate limit exhausted fetching followers", "until", rl.Until.Format(time.RFC3339))
				rateLimited = true
				break
			}
			errs = append(errs, fmt.Sprintf("%s followers: %v", appName, err))
			continue
		}

		var posts []core.SocialPost
		if s.trackPosts {
			since := now.AddDate(0, 0, -s.postWindowDays)
			items, err := reqClient.fetchRecentThreads(ctx, insightsTarget, since, s.maxPostsPerPoll)
			if err != nil {
				var rl rateLimitError
				if errors.As(err, &rl) {
					st.RateLimitedUntil = rl.Until
					s.logger.Info("threads: rate limit exhausted fetching threads", "until", rl.Until.Format(time.RFC3339))
					rateLimited = true
				} else {
					errs = append(errs, fmt.Sprintf("%s threads: %v", appName, err))
				}
			}

			insightsPermDenied := false
			for _, item := range items {
				var ins postInsights
				if !insightsPermDenied && !rateLimited {
					ins, err = reqClient.fetchPostInsights(ctx, item.ID)
					if err != nil {
						var rl rateLimitError
						if errors.As(err, &rl) {
							st.RateLimitedUntil = rl.Until
							s.logger.Info("threads: rate limit exhausted fetching post insights", "until", rl.Until.Format(time.RFC3339))
							rateLimited = true
						} else if isPermissionError(err) {
							insightsPermDenied = true
							s.logger.Warn("threads: post insights permission denied; recording post metadata only", "account", appName, "error", err)
						} else {
							s.logger.Debug("threads: skipping unavailable insights for post", "account", appName, "media_id", item.ID, "error", err)
						}
					}
				}

				pub := parseTimestamp(item.Timestamp)
				if pub.IsZero() {
					pub = now
				}
				posts = append(posts, core.SocialPost{
					PostID:      item.ID,
					Account:     appName,
					Text:        trimText(item.Text, maxPostTextRunes),
					URL:         strings.TrimSpace(item.Permalink),
					PublishedAt: pub,
					Impressions: ins.Views,
					Likes:       ins.Likes,
					Replies:     ins.Replies,
					Reposts:     ins.Reposts + ins.Shares,
					Quotes:      ins.Quotes,
				})
			}
		}

		// 1. Silent profile snapshot for today.
		profile := core.SocialProfile{
			Account:     appName,
			AccountID:   accountID,
			DisplayName: strings.TrimSpace(prof.Name),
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
		if acc.Initialized && acc.LastDay != "" && acc.LastDay < today {
			netFollowers := acc.LastDayFollowers - acc.PrevDayFollowers
			var dayImpr, dayEng, postRows int
			for _, p := range posts {
				if core.DayOf(p.PublishedAt) == acc.LastDay {
					postRows++
					dayImpr += p.Impressions
					dayEng += p.Engagements()
				}
			}

			if netFollowers != 0 || postRows > 0 || dayImpr > 0 {
				summary := core.SocialDaySummary{
					Account:      appName,
					URL:          profileURL,
					Followers:    acc.LastDayFollowers,
					NetFollowers: netFollowers,
					Posts:        postRows,
					Impressions:  dayImpr,
					Engagements:  dayEng,
				}
				sumPayload, _ := json.Marshal(summary)
				qty := max(netFollowers, 0)
				dayEnd, _ := time.Parse(core.DayLayout, acc.LastDay)
				events = append(events, core.Event{
					Source:     Name,
					Kind:       core.KindSocialDay,
					App:        appName,
					OccurredAt: dayEnd.Add(23*time.Hour + 59*time.Minute),
					Day:        acc.LastDay,
					Quantity:   qty,
					Chest:      true,
					DedupeKey:  fmt.Sprintf("%s:%s:%s:%s", Name, core.KindSocialDay, entityKey, acc.LastDay),
					Payload:    sumPayload,
				})
			}

			acc.PrevDayFollowers = acc.LastDayFollowers
		}

		// 3. Follower milestones (baseline on first poll so existing accounts
		// don't flood the feed with historical rungs).
		if !acc.Initialized {
			acc.HighestMilestone = core.SocialFollowerMilestone(followers)
			acc.PrevDayFollowers = followers
		} else {
			for _, rung := range core.SocialFollowerMilestones {
				if rung > acc.HighestMilestone && followers >= rung {
					acc.HighestMilestone = rung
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
			if isBreakout && !acc.BreakoutSent[sp.PostID] {
				acc.BreakoutSent[sp.PostID] = true
				if acc.Initialized {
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

		if len(acc.BreakoutSent) > 250 {
			keep := make(map[string]bool, len(posts))
			for _, sp := range posts {
				if acc.BreakoutSent[sp.PostID] {
					keep[sp.PostID] = true
				}
			}
			acc.BreakoutSent = keep
		}

		acc.Initialized = true
		acc.LastDay = today
		acc.LastDayFollowers = followers
		st.Accounts[stateKey] = acc

		// 5. Proactive token expiry warning drop if auto-refresh has failed
		// long enough that fewer than 14 days remain.
		if !acc.TokenExpiresAt.IsZero() {
			rem := acc.TokenExpiresAt.Sub(now)
			if rem > 0 && rem <= core.TokenExpiryWarningWindow {
				daysLeft := max(1, int(rem.Hours()/24))
				if bucket := core.TokenExpiryWarningBucket(daysLeft); bucket != "" {
					expDay := acc.TokenExpiresAt.UTC().Format(core.DayLayout)
					wp, _ := json.Marshal(map[string]any{
						"account":    appName,
						"expires_at": acc.TokenExpiresAt.UTC().Format(time.RFC3339),
						"expires_on": expDay,
						"days_left":  daysLeft,
					})
					events = append(events, core.Event{
						Source:     Name,
						Kind:       core.KindTokenExpiring,
						App:        appName,
						OccurredAt: now,
						Day:        today,
						Quantity:   daysLeft,
						DedupeKey:  fmt.Sprintf("%s:%s:%s:%s:%s", Name, core.KindTokenExpiring, entityKey, expDay, bucket),
						Payload:    wp,
					})
				}
			}
		}
	}

	nextState, err := json.Marshal(st)
	if err != nil {
		return events, rawState, fmt.Errorf("marshal threads state: %w", err)
	}
	if len(errs) > 0 && len(events) == 0 {
		return nil, nextState, errors.New(strings.Join(errs, "; "))
	}
	if len(errs) > 0 {
		s.logger.Warn("threads: partial poll errors", "errors", strings.Join(errs, "; "))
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
	_ core.Source              = (*Source)(nil)
	_ core.Checker             = (*Source)(nil)
	_ core.TokenHealthReporter = (*Source)(nil)
)
