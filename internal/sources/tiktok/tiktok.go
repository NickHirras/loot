// Package tiktok polls the TikTok Display API v2 (open.tiktokapis.com) for
// personal-brand profile metrics (followers, following, lifetime video count)
// and recent videos' performance (views, likes, comments, shares).
//
// Because TikTok user access tokens expire after 24 hours and TikTok rotates
// refresh tokens on every renewal (immediately invalidating the previous
// refresh token), Loot supports automatic OAuth2 token refresh and persists
// both the renewed access token and the rotated refresh token inside SQLite
// source state on every poll.
//
// It emits Loot's shared platform-agnostic social event kinds so TikTok
// accounts drop straight into the Brand tab, rarity rules, follower milestones,
// breakout post drops, daily chests, and TikTok monetization goals (TikTok
// LIVE + Creator Rewards Program).
package tiktok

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
const Name = "tiktok"

const (
	defaultPollInterval        = 3 * time.Hour
	defaultPostWindowDays      = 14
	defaultMaxPostsPerPoll     = 25
	defaultBreakoutImpressions = 10_000
	maxPostTextRunes           = 200
	tokenExpiryMargin          = 5 * time.Minute
)

// AccountConfig configures one TikTok account with its OAuth credentials and
// optional base URL override.
type AccountConfig struct {
	ID           string
	AccessToken  string
	RefreshToken string
	ClientKey    string
	ClientSecret string
	BaseURL      string
}

// Options configures a TikTok polling source.
type Options struct {
	// ClientKey and ClientSecret are the default TikTok Developer Portal app
	// credentials used whenever an account refreshes its 24h access token.
	ClientKey    string
	ClientSecret string
	// AccessToken and RefreshToken are default single-account credentials.
	// When Targets is empty, these configure a single "me" account automatically.
	AccessToken  string
	RefreshToken string
	// Targets lists one or more TikTok accounts with optional per-account
	// tokens and app credentials.
	Targets []AccountConfig
	// BaseURL overrides DefaultBaseURL (https://open.tiktokapis.com).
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
	id           string
	stateKey     string
	accessToken  string
	refreshToken string
	clientKey    string
	clientSecret string
	client       *client
}

func (a resolvedAccount) canRefresh() bool {
	return a.refreshToken != "" && a.clientKey != "" && a.clientSecret != ""
}

// Source polls TikTok for one or more creator accounts.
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

// New constructs a TikTok source after validating credentials and options.
func New(opts Options) (*Source, error) {
	defaultAccess := strings.TrimSpace(opts.AccessToken)
	defaultRefresh := strings.TrimSpace(opts.RefreshToken)
	defaultKey := strings.TrimSpace(opts.ClientKey)
	defaultSecret := strings.TrimSpace(opts.ClientSecret)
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

	rawTargets := opts.Targets
	if len(rawTargets) == 0 && (defaultAccess != "" || defaultRefresh != "") {
		rawTargets = []AccountConfig{{ID: "me"}}
	}

	var accounts []resolvedAccount
	seen := make(map[string]bool)
	for i, raw := range rawTargets {
		id := strings.TrimSpace(raw.ID)
		if id == "" {
			if len(rawTargets) == 1 {
				id = "me"
			} else {
				id = fmt.Sprintf("account-%d", i+1)
			}
		}

		accessTok := strings.TrimSpace(raw.AccessToken)
		if accessTok == "" && strings.TrimSpace(raw.RefreshToken) == "" {
			accessTok = defaultAccess
		}
		refreshTok := strings.TrimSpace(raw.RefreshToken)
		if refreshTok == "" && strings.TrimSpace(raw.AccessToken) == "" {
			refreshTok = defaultRefresh
		}
		clientKey := strings.TrimSpace(raw.ClientKey)
		if clientKey == "" {
			clientKey = defaultKey
		}
		clientSecret := strings.TrimSpace(raw.ClientSecret)
		if clientSecret == "" {
			clientSecret = defaultSecret
		}

		if accessTok == "" && refreshTok == "" {
			return nil, fmt.Errorf("tiktok: access_token or refresh_token is required for account %q", id)
		}
		if refreshTok != "" && (clientKey == "" || clientSecret == "") {
			return nil, fmt.Errorf("tiktok: client_key and client_secret are required to use refresh_token for account %q", id)
		}

		baseURL := strings.TrimSpace(raw.BaseURL)
		if baseURL == "" {
			baseURL = defaultBaseURL
		}

		stateKey := strings.ToLower(id)
		dedupeKey := stateKey
		if stateKey == "me" && len(rawTargets) > 1 {
			seed := refreshTok
			if seed == "" {
				seed = accessTok
			}
			dedupeKey = "me:" + tokenFingerprint(seed)
			stateKey = dedupeKey
		}
		if seen[dedupeKey] {
			continue
		}
		seen[dedupeKey] = true

		accounts = append(accounts, resolvedAccount{
			id:           id,
			stateKey:     stateKey,
			accessToken:  accessTok,
			refreshToken: refreshTok,
			clientKey:    clientKey,
			clientSecret: clientSecret,
			client: &client{
				baseURL: baseURL,
				http:    httpClient,
				now:     nowFn,
			},
		})
	}
	if len(accounts) == 0 {
		return nil, errors.New("tiktok: configure access_token or (client_key + client_secret + refresh_token)")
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

// Name returns the source id ("tiktok").
func (s *Source) Name() string { return Name }

// PollInterval returns how often Poll runs.
func (s *Source) PollInterval() time.Duration { return s.interval }

// Check verifies every configured TikTok account.
//
// For accounts configured with an access_token, Check queries /v2/user/info/
// (and /v2/video/list/ when track_posts is enabled). For accounts configured
// solely with a refresh_token, Check deliberately skips calling
// /v2/oauth/token/ because TikTok immediately invalidates the old refresh
// token on rotation and `loot check` does not write back to SQLite state; it
// returns a Warning explaining that live refresh happens during `loot serve`.
func (s *Source) Check(ctx context.Context) error {
	var warnings []string
	for _, target := range s.accounts {
		if target.accessToken == "" {
			warnings = append(warnings, fmt.Sprintf("%s: refresh_token credentials valid in config; skipped live OAuth refresh in check so the single-use TikTok refresh token is not rotated outside `loot serve`", target.id))
			continue
		}
		user, err := target.client.fetchUserInfo(ctx, target.accessToken)
		if err != nil {
			return err
		}
		if !s.trackPosts {
			continue
		}
		if _, err := target.client.fetchRecentVideos(ctx, target.accessToken, time.Time{}, 1); err != nil {
			label := target.id
			if user.Username != "" {
				label = "@" + user.Username
			}
			if isScopeError(err) {
				warnings = append(warnings, fmt.Sprintf("%s: profile works, but video.list scope is missing (recent videos and views will be 0); grant video.list", label))
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: profile works, but video list check failed: %v", label, err))
			}
		}
	}
	if len(warnings) > 0 {
		return core.Warning{Msg: "tiktok: " + strings.Join(warnings, "; ")}
	}
	return nil
}

type pollState struct {
	RateLimitedUntil time.Time               `json:"rate_limited_until,omitempty"`
	Accounts         map[string]accountState `json:"accounts,omitempty"`
}

type accountState struct {
	OpenID                string          `json:"open_id,omitempty"`
	Username              string          `json:"username,omitempty"`
	AccessToken           string          `json:"access_token,omitempty"`
	AccessTokenExpiresAt  time.Time       `json:"access_token_expires_at,omitempty"`
	RefreshToken          string          `json:"refresh_token,omitempty"`
	RefreshTokenExpiresAt time.Time       `json:"refresh_token_expires_at,omitempty"`
	ConfiguredRefreshHash string          `json:"configured_refresh_hash,omitempty"`
	Initialized           bool            `json:"initialized,omitempty"`
	HighestMilestone      int             `json:"highest_milestone,omitempty"`
	LastDay               string          `json:"last_day,omitempty"`
	LastDayFollowers      int             `json:"last_day_followers,omitempty"`
	LastDayFollowing      int             `json:"last_day_following,omitempty"`
	LastDayPosts          int             `json:"last_day_posts,omitempty"`
	PrevDayFollowers      int             `json:"prev_day_followers,omitempty"`
	PrevDayPosts          int             `json:"prev_day_posts,omitempty"`
	BreakoutSent          map[string]bool `json:"breakout_sent,omitempty"`
}

// TokenHealth reports the soonest-expiring TikTok refresh token within Loot's
// warning window so the dashboard header can warn before re-authorization is
// required.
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
		if acc.RefreshTokenExpiresAt.IsZero() {
			continue
		}
		rem := acc.RefreshTokenExpiresAt.Sub(now)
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
			msg = fmt.Sprintf("%s refresh token expired on %s; re-authorize TikTok (see docs/sources/tiktok.md)", label, acc.RefreshTokenExpiresAt.UTC().Format(core.DayLayout))
		} else {
			msg = fmt.Sprintf("%s refresh token expires in %d day(s) (%s); re-authorize TikTok before then", label, daysLeft, acc.RefreshTokenExpiresAt.UTC().Format(core.DayLayout))
		}
		cand := &core.TokenHealth{
			Account:   label,
			ExpiresAt: acc.RefreshTokenExpiresAt.UTC(),
			DaysLeft:  daysLeft,
			Warning:   msg,
		}
		if earliest == nil || cand.ExpiresAt.Before(earliest.ExpiresAt) {
			earliest = cand
		}
	}
	return earliest
}

// ensureAccessToken returns a valid Bearer token for target, refreshing via
// OAuth2 when needed and updating acc (including any rotated refresh_token).
func (s *Source) ensureAccessToken(ctx context.Context, target resolvedAccount, acc *accountState, now time.Time, forceRefresh bool) (string, error) {
	if target.refreshToken != "" {
		cfgHash := tokenFingerprint(target.refreshToken)
		// If the operator replaced the configured refresh token file (e.g.
		// after re-authorizing), adopt it and discard any stale cached token.
		if acc.ConfiguredRefreshHash != cfgHash {
			acc.ConfiguredRefreshHash = cfgHash
			acc.RefreshToken = target.refreshToken
			acc.RefreshTokenExpiresAt = time.Time{}
			acc.AccessToken = ""
			acc.AccessTokenExpiresAt = time.Time{}
		}
	}

	if !forceRefresh {
		if acc.AccessToken != "" && (acc.AccessTokenExpiresAt.IsZero() || now.Add(tokenExpiryMargin).Before(acc.AccessTokenExpiresAt)) {
			return acc.AccessToken, nil
		}
		if target.accessToken != "" && !target.canRefresh() {
			return target.accessToken, nil
		}
	}

	if !target.canRefresh() {
		if target.accessToken != "" {
			return target.accessToken, nil
		}
		return "", fmt.Errorf("tiktok: no usable access_token or refresh_token for account %q", target.id)
	}

	rft := acc.RefreshToken
	if rft == "" {
		rft = target.refreshToken
	}
	tr, err := target.client.refreshAccessToken(ctx, target.clientKey, target.clientSecret, rft)
	if err != nil {
		return "", err
	}
	acc.AccessToken = strings.TrimSpace(tr.AccessToken)
	if tr.ExpiresIn > 0 {
		acc.AccessTokenExpiresAt = now.Add(time.Duration(tr.ExpiresIn) * time.Second)
	} else {
		acc.AccessTokenExpiresAt = now.Add(23 * time.Hour)
	}
	if nextRFT := strings.TrimSpace(tr.RefreshToken); nextRFT != "" {
		acc.RefreshToken = nextRFT
	}
	if tr.RefreshExpiresIn > 0 {
		acc.RefreshTokenExpiresAt = now.Add(time.Duration(tr.RefreshExpiresIn) * time.Second)
	}
	if tr.OpenID != "" {
		acc.OpenID = tr.OpenID
	}
	return acc.AccessToken, nil
}

// Poll fetches current profile metrics (and optionally recent videos' metrics)
// for every configured TikTok account, automatically refreshing expired access
// tokens and persisting rotated refresh tokens in state.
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
		s.logger.Info("tiktok: rate limit still active, skipping poll", "until", st.RateLimitedUntil.Format(time.RFC3339))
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
		stateKey := target.stateKey
		acc := st.Accounts[stateKey]
		if acc.BreakoutSent == nil {
			acc.BreakoutSent = make(map[string]bool)
		}

		token, err := s.ensureAccessToken(ctx, target, &acc, now, false)
		// Persist any rotated token state immediately, even if subsequent API
		// calls fail in this poll.
		st.Accounts[stateKey] = acc
		if err != nil {
			var rl rateLimitError
			if errors.As(err, &rl) {
				st.RateLimitedUntil = rl.Until
				s.logger.Info("tiktok: rate limit exhausted refreshing token, pausing polls", "until", rl.Until.Format(time.RFC3339))
				rateLimited = true
				break
			}
			errs = append(errs, fmt.Sprintf("%s: %v", target.id, err))
			continue
		}

		user, err := target.client.fetchUserInfo(ctx, token)
		if err != nil && errors.Is(err, ErrTokenExpired) && target.canRefresh() {
			// Cached or initial access token expired early: force one refresh
			// and retry immediately.
			token, err = s.ensureAccessToken(ctx, target, &acc, now, true)
			st.Accounts[stateKey] = acc
			if err == nil {
				user, err = target.client.fetchUserInfo(ctx, token)
			}
		}
		if err != nil {
			var rl rateLimitError
			if errors.As(err, &rl) {
				st.RateLimitedUntil = rl.Until
				s.logger.Info("tiktok: rate limit exhausted, pausing polls", "until", rl.Until.Format(time.RFC3339))
				rateLimited = true
				break
			}
			errs = append(errs, fmt.Sprintf("%s: %v", target.id, err))
			continue
		}

		openID := strings.TrimSpace(user.OpenID)
		if openID != "" {
			acc.OpenID = openID
		} else {
			openID = acc.OpenID
		}

		username := strings.TrimPrefix(strings.TrimSpace(user.Username), "@")
		if username != "" {
			acc.Username = username
		} else {
			username = acc.Username
		}

		displayName := strings.TrimSpace(user.DisplayName)
		appName := target.id
		entityKey := stateKey
		profileURL := ""
		switch {
		case username != "":
			appName = "@" + username
			entityKey = strings.ToLower(username)
			profileURL = "https://www.tiktok.com/@" + username
		case displayName != "":
			appName = displayName
			if openID != "" {
				entityKey = strings.ToLower(openID)
			}
		case openID != "":
			appName = openID
			entityKey = strings.ToLower(openID)
		}
		if profileURL == "" && strings.HasPrefix(strings.TrimSpace(user.ProfileDeepLink), "https://") {
			profileURL = strings.TrimSpace(user.ProfileDeepLink)
		}

		followers := user.FollowerCount
		following := user.FollowingCount
		videoCount := user.VideoCount

		var posts []core.SocialPost
		if s.trackPosts {
			since := now.AddDate(0, 0, -s.postWindowDays)
			videos, err := target.client.fetchRecentVideos(ctx, token, since, s.maxPostsPerPoll)
			if err != nil {
				var rl rateLimitError
				if errors.As(err, &rl) {
					st.RateLimitedUntil = rl.Until
					s.logger.Info("tiktok: rate limit exhausted fetching videos", "until", rl.Until.Format(time.RFC3339))
					rateLimited = true
				} else if isScopeError(err) {
					s.logger.Warn("tiktok: video.list scope not authorized; recording profile counts only", "account", appName, "error", err)
				} else {
					errs = append(errs, fmt.Sprintf("%s videos: %v", appName, err))
				}
			}

			for _, v := range videos {
				pub := videoTime(v.CreateTime)
				if pub.IsZero() {
					pub = now
				}
				caption := strings.TrimSpace(v.Title)
				if caption == "" {
					caption = strings.TrimSpace(v.VideoDescription)
				}
				postURL := strings.TrimSpace(v.ShareURL)
				if postURL == "" && username != "" && allDigits(v.ID) {
					postURL = "https://www.tiktok.com/@" + username + "/video/" + v.ID
				}
				posts = append(posts, core.SocialPost{
					PostID:      v.ID,
					Account:     appName,
					Text:        trimText(caption, maxPostTextRunes),
					URL:         postURL,
					PublishedAt: pub,
					Impressions: v.ViewCount,
					Likes:       v.LikeCount,
					Replies:     v.CommentCount,
					Reposts:     v.ShareCount,
				})
			}
		}

		// 1. Silent profile snapshot for today.
		profile := core.SocialProfile{
			Account:     appName,
			AccountID:   openID,
			DisplayName: displayName,
			URL:         profileURL,
			Followers:   followers,
			Following:   following,
			Posts:       videoCount,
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
			DedupeKey:  core.SocialSnapshotKey(Name, core.KindSocialProfile, entityKey, today, followers, following, videoCount),
			Payload:    profilePayload,
		})

		// 2. Day rollover -> emit yesterday's chest summary once.
		if acc.Initialized && acc.LastDay != "" && acc.LastDay < today {
			netFollowers := acc.LastDayFollowers - acc.PrevDayFollowers
			postsPublished := max(acc.LastDayPosts-acc.PrevDayPosts, 0)
			var dayImpr, dayEng, postRows int
			for _, p := range posts {
				if core.DayOf(p.PublishedAt) == acc.LastDay {
					postRows++
					dayImpr += p.Impressions
					dayEng += p.Engagements()
				}
			}
			if postRows > postsPublished {
				postsPublished = postRows
			}

			if netFollowers != 0 || postsPublished > 0 || dayImpr > 0 {
				summary := core.SocialDaySummary{
					Account:      appName,
					URL:          profileURL,
					Followers:    acc.LastDayFollowers,
					NetFollowers: netFollowers,
					Following:    acc.LastDayFollowing,
					Posts:        postsPublished,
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
			acc.PrevDayPosts = acc.LastDayPosts
		}

		// 3. Follower milestones (baseline on first poll so existing accounts
		// don't flood the feed with historical rungs).
		if !acc.Initialized {
			acc.HighestMilestone = core.SocialFollowerMilestone(followers)
			acc.PrevDayFollowers = followers
			acc.PrevDayPosts = videoCount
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

		// 4. Recent video snapshots + breakout drops.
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
		acc.LastDayFollowing = following
		acc.LastDayPosts = videoCount
		st.Accounts[stateKey] = acc

		// 5. Proactive refresh-token expiry warning drop when <= 14 days remain.
		if !acc.RefreshTokenExpiresAt.IsZero() {
			rem := acc.RefreshTokenExpiresAt.Sub(now)
			if rem > 0 && rem <= core.TokenExpiryWarningWindow {
				daysLeft := max(1, int(rem.Hours()/24))
				if bucket := core.TokenExpiryWarningBucket(daysLeft); bucket != "" {
					expDay := acc.RefreshTokenExpiresAt.UTC().Format(core.DayLayout)
					wp, _ := json.Marshal(map[string]any{
						"account":    appName,
						"expires_at": acc.RefreshTokenExpiresAt.UTC().Format(time.RFC3339),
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
		return events, rawState, fmt.Errorf("marshal tiktok state: %w", err)
	}
	if len(errs) > 0 && len(events) == 0 {
		return nil, nextState, errors.New(strings.Join(errs, "; "))
	}
	if len(errs) > 0 {
		s.logger.Warn("tiktok: partial poll errors", "errors", strings.Join(errs, "; "))
	}
	return events, nextState, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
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
