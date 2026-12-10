// Package instagram polls the Instagram Graph API (via graph.facebook.com or
// graph.instagram.com) for personal-brand profile metrics (followers,
// following, media count) and recent posts/Reels performance (views, saves,
// likes, comments, shares).
//
// It emits Loot's shared platform-agnostic social event kinds so Instagram
// accounts drop straight into the Brand tab, rarity rules, follower milestones,
// breakout post drops, and daily chests alongside X.
package instagram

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
const Name = "instagram"

const (
	defaultPollInterval        = 3 * time.Hour
	defaultPostWindowDays      = 14
	defaultMaxPostsPerPoll     = 25
	defaultBreakoutImpressions = 10_000
	defaultBreakoutBookmarks   = 50
	maxPostTextRunes           = 200
)

// AccountConfig configures one Instagram Professional Account with optional
// per-account token and base URL overrides (for example, mixing Meta Business
// accounts on graph.facebook.com with a personal Creator account using an
// Instagram Login token on graph.instagram.com).
type AccountConfig struct {
	ID          string
	AccessToken string
	BaseURL     string
}

// Options configures an Instagram polling source.
type Options struct {
	// AccessToken is the default Meta Business System User / Page token
	// (graph.facebook.com, with instagram_basic + instagram_manage_insights)
	// or Instagram Login token starting with "IG" (graph.instagram.com,
	// with instagram_business_basic + instagram_business_manage_insights).
	// Optional when every entry in Targets sets its own AccessToken.
	AccessToken string
	// Accounts lists numeric Instagram Professional Account IDs (or "me")
	// sharing the default AccessToken. Combined with Targets when both are set.
	Accounts []string
	// Targets lists accounts with optional per-account credentials/base URL.
	Targets []AccountConfig
	// APIVersion pins the Graph API version. Empty uses DefaultAPIVersion.
	APIVersion string
	// BaseURL overrides the default API host. Empty picks graph.instagram.com
	// for tokens starting with "IG" and graph.facebook.com otherwise.
	BaseURL             string
	PollInterval        time.Duration
	TrackPosts          *bool
	PostWindowDays      int
	MaxPostsPerPoll     int
	BreakoutImpressions int
	BreakoutBookmarks   int
	Client              *http.Client
	Logger              *slog.Logger
	Now                 func() time.Time
}

type resolvedAccount struct {
	id       string
	stateKey string
	client   *client
}

// Source polls Instagram for one or more professional accounts.
type Source struct {
	accounts            []resolvedAccount
	interval            time.Duration
	trackPosts          bool
	postWindowDays      int
	maxPostsPerPoll     int
	breakoutImpressions int
	breakoutBookmarks   int
	logger              *slog.Logger
	now                 func() time.Time
}

// New constructs an Instagram source after validating options.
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
			return nil, fmt.Errorf("instagram: account %q must be a numeric Instagram Professional Account ID or \"me\" (with an Instagram Login token)", raw.ID)
		}

		tok := strings.TrimSpace(raw.AccessToken)
		if tok == "" {
			tok = defaultToken
		}
		if tok == "" {
			return nil, fmt.Errorf("instagram: access_token is required for account %q", id)
		}

		baseURL := strings.TrimSpace(raw.BaseURL)
		if baseURL == "" {
			baseURL = defaultBaseURL
		}
		if baseURL == "" {
			if strings.HasPrefix(tok, "IG") {
				baseURL = DefaultInstagramBaseURL
			} else {
				baseURL = DefaultGraphBaseURL
			}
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
			return nil, errors.New("instagram: access_token is required")
		}
		return nil, errors.New("instagram: at least one account ID is required")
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
	breakoutBm := opts.BreakoutBookmarks
	if breakoutBm <= 0 {
		breakoutBm = defaultBreakoutBookmarks
	}

	return &Source{
		accounts:            accounts,
		interval:            interval,
		trackPosts:          trackPosts,
		postWindowDays:      windowDays,
		maxPostsPerPoll:     maxPosts,
		breakoutImpressions: breakoutImpr,
		breakoutBookmarks:   breakoutBm,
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

// Name returns the source id ("instagram").
func (s *Source) Name() string { return Name }

// PollInterval returns how often Poll runs.
func (s *Source) PollInterval() time.Duration { return s.interval }

// Check verifies every configured account's token, profile, and (when
// track_posts is enabled) media and insights permissions.
func (s *Source) Check(ctx context.Context) error {
	var warnings []string
	for _, target := range s.accounts {
		acct, err := target.client.fetchAccount(ctx, target.id)
		if err != nil {
			return err
		}
		if !s.trackPosts {
			continue
		}
		targetID := acct.ID
		if targetID == "" {
			targetID = target.id
		}
		media, err := target.client.fetchRecentMedia(ctx, targetID, time.Time{}, 1)
		if err != nil {
			return err
		}
		if len(media) == 0 {
			continue
		}
		if _, err := target.client.fetchMediaInsights(ctx, media[0].ID); err != nil {
			label := target.id
			if acct.Username != "" {
				label = "@" + acct.Username
			}
			if isPermissionError(err) {
				warnings = append(warnings, fmt.Sprintf("%s: profile and media work, but insights permission is missing (views/saves/shares will be 0); grant instagram_manage_insights or instagram_business_manage_insights", label))
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: profile works, but insights check on latest post failed: %v", label, err))
			}
		}
	}
	if len(warnings) > 0 {
		return core.Warning{Msg: "instagram: " + strings.Join(warnings, "; ")}
	}
	return nil
}

type pollState struct {
	RateLimitedUntil time.Time               `json:"rate_limited_until,omitempty"`
	Accounts         map[string]accountState `json:"accounts,omitempty"`
}

type accountState struct {
	AccountID        string          `json:"account_id,omitempty"`
	Username         string          `json:"username,omitempty"`
	Initialized      bool            `json:"initialized,omitempty"`
	HighestMilestone int             `json:"highest_milestone,omitempty"`
	LastDay          string          `json:"last_day,omitempty"`
	LastDayFollowers int             `json:"last_day_followers,omitempty"`
	LastDayFollowing int             `json:"last_day_following,omitempty"`
	LastDayPosts     int             `json:"last_day_posts,omitempty"`
	PrevDayFollowers int             `json:"prev_day_followers,omitempty"`
	PrevDayPosts     int             `json:"prev_day_posts,omitempty"`
	BreakoutSent     map[string]bool `json:"breakout_sent,omitempty"`
}

// Poll fetches current profile metrics (and optionally recent posts/Reels
// metrics) for every configured Instagram account.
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
		s.logger.Info("instagram: rate limit still active, skipping poll", "until", st.RateLimitedUntil.Format(time.RFC3339))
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

		profileResp, err := target.client.fetchAccount(ctx, accRef)
		if err != nil {
			var rl rateLimitError
			if errors.As(err, &rl) {
				st.RateLimitedUntil = rl.Until
				s.logger.Info("instagram: rate limit exhausted, pausing polls", "until", rl.Until.Format(time.RFC3339))
				rateLimited = true
				break
			}
			errs = append(errs, fmt.Sprintf("%s: %v", accRef, err))
			continue
		}

		accountID := profileResp.ID
		if accountID == "" {
			accountID = accRef
		}
		acc.AccountID = accountID

		username := strings.TrimPrefix(strings.TrimSpace(profileResp.Username), "@")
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
			profileURL = "https://www.instagram.com/" + username + "/"
		}

		followers := profileResp.FollowersCount
		following := profileResp.FollowsCount
		mediaCount := profileResp.MediaCount

		// Fetch recent media and insights if enabled.
		var posts []core.SocialPost
		if s.trackPosts {
			since := now.AddDate(0, 0, -s.postWindowDays)
			mediaTarget := accountID
			if accRef == "me" && accountID == "" {
				mediaTarget = "me"
			}
			mediaList, err := target.client.fetchRecentMedia(ctx, mediaTarget, since, s.maxPostsPerPoll)
			if err != nil {
				var rl rateLimitError
				if errors.As(err, &rl) {
					st.RateLimitedUntil = rl.Until
					s.logger.Info("instagram: rate limit exhausted fetching media", "until", rl.Until.Format(time.RFC3339))
					rateLimited = true
				} else {
					errs = append(errs, fmt.Sprintf("%s media: %v", appName, err))
				}
			}

			insightsPermDenied := false
			for _, m := range mediaList {
				var ins mediaInsights
				if !insightsPermDenied && !rateLimited {
					ins, err = target.client.fetchMediaInsights(ctx, m.ID)
					if err != nil {
						var rl rateLimitError
						if errors.As(err, &rl) {
							st.RateLimitedUntil = rl.Until
							s.logger.Info("instagram: rate limit exhausted fetching insights", "until", rl.Until.Format(time.RFC3339))
							rateLimited = true
						} else if isPermissionError(err) {
							insightsPermDenied = true
							s.logger.Warn("instagram: insights permission denied; recording likes and comments only", "account", appName, "error", err)
						} else {
							s.logger.Debug("instagram: skipping unavailable insights for post", "account", appName, "media_id", m.ID, "error", err)
						}
					}
				}

				pub := parseTimestamp(m.Timestamp)
				if pub.IsZero() {
					pub = now
				}
				// Meta unified impressions and plays into `views` in Graph API v22+.
				// Fall back to `impressions` (older API versions) or `reach` if absent.
				impressions := ins.Views
				if impressions == 0 {
					impressions = ins.Impressions
				}
				if impressions == 0 {
					impressions = ins.Reach
				}

				posts = append(posts, core.SocialPost{
					PostID:      m.ID,
					Account:     appName,
					Text:        trimText(m.Caption, maxPostTextRunes),
					URL:         strings.TrimSpace(m.Permalink),
					PublishedAt: pub,
					Impressions: impressions,
					Likes:       m.LikeCount,
					Replies:     m.CommentsCount,
					Reposts:     ins.Shares,
					Bookmarks:   ins.Saved,
				})
			}
		}

		// 1. Silent profile snapshot for today.
		profile := core.SocialProfile{
			Account:     appName,
			AccountID:   accountID,
			DisplayName: strings.TrimSpace(profileResp.Name),
			URL:         profileURL,
			Followers:   followers,
			Following:   following,
			Posts:       mediaCount,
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
			DedupeKey:  core.SocialSnapshotKey(Name, core.KindSocialProfile, entityKey, today, followers, following, mediaCount),
			Payload:    profilePayload,
		})

		// 2. Day rollover -> emit yesterday's chest summary once.
		if acc.Initialized && acc.LastDay != "" && acc.LastDay < today {
			netFollowers := acc.LastDayFollowers - acc.PrevDayFollowers
			postsPublished := max(acc.LastDayPosts-acc.PrevDayPosts, 0)
			var dayImpr, dayEng, dayBm, postRows int
			for _, p := range posts {
				if core.DayOf(p.PublishedAt) == acc.LastDay {
					postRows++
					dayImpr += p.Impressions
					dayBm += p.Bookmarks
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
					Bookmarks:    dayBm,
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
			acc.PrevDayPosts = mediaCount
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

			isBreakout := (s.breakoutImpressions > 0 && sp.Impressions >= s.breakoutImpressions) ||
				(s.breakoutBookmarks > 0 && sp.Bookmarks >= s.breakoutBookmarks)
			if isBreakout && !acc.BreakoutSent[sp.PostID] {
				acc.BreakoutSent[sp.PostID] = true
				// On first poll, mark already-viral historical posts as seen so
				// installing Loot doesn't flood the feed with old breakouts.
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

		// Keep BreakoutSent bounded.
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
		acc.LastDayPosts = mediaCount
		st.Accounts[stateKey] = acc
	}

	nextState, err := json.Marshal(st)
	if err != nil {
		return events, rawState, fmt.Errorf("marshal instagram state: %w", err)
	}
	if len(errs) > 0 && len(events) == 0 {
		return nil, nextState, errors.New(strings.Join(errs, "; "))
	}
	if len(errs) > 0 {
		s.logger.Warn("instagram: partial poll errors", "errors", strings.Join(errs, "; "))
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
