// Package x polls the X (Twitter) API v2 for personal-brand profile metrics
// (followers, following, post count, listed count) and recent posts' public
// metrics (impressions, bookmarks, likes, replies, reposts, quotes).
//
// It is deliberately pay-per-use friendly: it never fetches follower lists.
// Polling a user profile costs 1 user record; polling recent posts refreshes
// only a configurable trailing window on a relaxed cadence (default 3 hours).
package x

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
const Name = "x"

const (
	defaultPollInterval        = 3 * time.Hour
	defaultPostWindowDays      = 14
	defaultMaxPostsPerPoll     = 25
	defaultBreakoutImpressions = 10_000
	defaultBreakoutBookmarks   = 50
	maxPostTextRunes           = 200
)

// Options configures an X polling source.
type Options struct {
	BearerToken         string
	Accounts            []string
	PollInterval        time.Duration
	TrackPosts          *bool
	PostWindowDays      int
	MaxPostsPerPoll     int
	BreakoutImpressions int
	BreakoutBookmarks   int
	BaseURL             string
	Client              *http.Client
	Logger              *slog.Logger
	Now                 func() time.Time
}

// Source polls X for one or more accounts.
type Source struct {
	client              *client
	accounts            []string
	interval            time.Duration
	trackPosts          bool
	postWindowDays      int
	maxPostsPerPoll     int
	breakoutImpressions int
	breakoutBookmarks   int
	logger              *slog.Logger
	now                 func() time.Time
}

// New constructs an X source after validating options.
func New(opts Options) (*Source, error) {
	token := strings.TrimSpace(opts.BearerToken)
	if token == "" {
		return nil, errors.New("x: bearer_token is required")
	}

	var accounts []string
	seen := make(map[string]bool)
	for _, raw := range opts.Accounts {
		h := strings.TrimPrefix(strings.TrimSpace(raw), "@")
		if h == "" {
			continue
		}
		key := strings.ToLower(h)
		if seen[key] {
			continue
		}
		seen[key] = true
		accounts = append(accounts, h)
	}
	if len(accounts) == 0 {
		return nil, errors.New("x: at least one account handle is required")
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
	if maxPosts < 5 {
		maxPosts = 5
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
	baseURL := strings.TrimSpace(opts.BaseURL)
	if baseURL == "" {
		baseURL = defaultBaseURL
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

	return &Source{
		client:              &client{baseURL: baseURL, token: token, http: httpClient},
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

// Name returns the source id ("x").
func (s *Source) Name() string { return Name }

// PollInterval returns how often Poll runs.
func (s *Source) PollInterval() time.Duration { return s.interval }

// Check verifies the bearer token and that the first configured handle resolves.
func (s *Source) Check(ctx context.Context) error {
	_, err := s.client.fetchUserByUsername(ctx, s.accounts[0])
	return err
}

type pollState struct {
	RateLimitedUntil time.Time               `json:"rate_limited_until,omitempty"`
	Accounts         map[string]accountState `json:"accounts,omitempty"`
}

type accountState struct {
	UserID           string          `json:"user_id,omitempty"`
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

// Poll fetches current profile metrics (and optionally recent post metrics)
// for every configured account.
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
		s.logger.Info("x: rate limit still active, skipping poll", "until", st.RateLimitedUntil.Format(time.RFC3339))
		return nil, rawState, nil
	}

	today := core.DayOf(now)
	var events []core.Event
	var errs []string

	for _, handle := range s.accounts {
		key := strings.ToLower(handle)
		acc := st.Accounts[key]
		if acc.BreakoutSent == nil {
			acc.BreakoutSent = make(map[string]bool)
		}

		var user apiUser
		var err error
		if acc.UserID != "" {
			user, err = s.client.fetchUserByID(ctx, acc.UserID)
		} else {
			user, err = s.client.fetchUserByUsername(ctx, handle)
		}
		if err != nil {
			var rl rateLimitError
			if errors.As(err, &rl) {
				st.RateLimitedUntil = rl.Until
				s.logger.Info("x: rate limit exhausted, pausing polls", "until", rl.Until.Format(time.RFC3339))
				break
			}
			errs = append(errs, fmt.Sprintf("@%s: %v", handle, err))
			continue
		}

		acc.UserID = user.ID
		username := user.Username
		if username == "" {
			username = handle
		}
		acc.Username = username
		appName := "@" + username
		profileURL := "https://x.com/" + username

		followers := user.PublicMetrics.FollowersCount
		following := user.PublicMetrics.FollowingCount
		tweetCount := user.PublicMetrics.TweetCount
		listed := user.PublicMetrics.ListedCount

		// Fetch recent tweets if enabled.
		var tweets []apiTweet
		if s.trackPosts {
			since := now.AddDate(0, 0, -s.postWindowDays)
			tweets, err = s.client.fetchUserTweets(ctx, user.ID, since, s.maxPostsPerPoll)
			if err != nil {
				var rl rateLimitError
				if errors.As(err, &rl) {
					st.RateLimitedUntil = rl.Until
					s.logger.Info("x: rate limit exhausted fetching posts", "until", rl.Until.Format(time.RFC3339))
					// Still persist the profile snapshot we already got.
				} else {
					errs = append(errs, fmt.Sprintf("@%s posts: %v", username, err))
				}
			}
		}

		// 1. Silent profile snapshot for today.
		profile := core.SocialProfile{
			Account:     appName,
			AccountID:   user.ID,
			DisplayName: user.Name,
			URL:         profileURL,
			Followers:   followers,
			Following:   following,
			Posts:       tweetCount,
			Listed:      listed,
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
			DedupeKey:  core.SocialSnapshotKey(Name, core.KindSocialProfile, key, today, followers, following, tweetCount, listed),
			Payload:    profilePayload,
		})

		// 2. Day rollover -> emit yesterday's chest summary once.
		if acc.Initialized && acc.LastDay != "" && acc.LastDay < today {
			netFollowers := acc.LastDayFollowers - acc.PrevDayFollowers
			postsPublished := max(acc.LastDayPosts-acc.PrevDayPosts, 0)
			var dayImpr, dayEng, dayBm, postRows int
			for _, tw := range tweets {
				if core.DayOf(tw.CreatedAt) == acc.LastDay {
					postRows++
					dayImpr += tw.PublicMetrics.ImpressionCount
					dayBm += tw.PublicMetrics.BookmarkCount
					dayEng += tw.PublicMetrics.LikeCount + tw.PublicMetrics.ReplyCount +
						tw.PublicMetrics.RetweetCount + tw.PublicMetrics.QuoteCount +
						tw.PublicMetrics.BookmarkCount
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
				qty := netFollowers
				if qty < 0 {
					qty = 0
				}
				dayEnd, _ := time.Parse(core.DayLayout, acc.LastDay)
				events = append(events, core.Event{
					Source:     Name,
					Kind:       core.KindSocialDay,
					App:        appName,
					OccurredAt: dayEnd.Add(23*time.Hour + 59*time.Minute),
					Day:        acc.LastDay,
					Quantity:   qty,
					Chest:      true,
					DedupeKey:  fmt.Sprintf("%s:%s:%s:%s", Name, core.KindSocialDay, key, acc.LastDay),
					Payload:    sumPayload,
				})
			}

			acc.PrevDayFollowers = acc.LastDayFollowers
			acc.PrevDayPosts = acc.LastDayPosts
		}

		// 3. Follower milestones (baseline on first poll so existing accounts
		// don't spam every historical rung on day one).
		if !acc.Initialized {
			acc.HighestMilestone = core.SocialFollowerMilestone(followers)
			acc.PrevDayFollowers = followers
			acc.PrevDayPosts = tweetCount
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
						DedupeKey:  fmt.Sprintf("%s:%s:%s:%d", Name, core.KindFollowersMilestone, key, rung),
						Payload:    mp,
					})
				}
			}
		}

		// 4. Recent post snapshots + breakout drops.
		for _, tw := range tweets {
			pub := tw.CreatedAt.UTC()
			if pub.IsZero() {
				pub = now
			}
			pubDay := core.DayOf(pub)
			postURL := fmt.Sprintf("https://x.com/%s/status/%s", username, tw.ID)
			sp := core.SocialPost{
				PostID:      tw.ID,
				Account:     appName,
				Text:        trimText(tw.Text, maxPostTextRunes),
				URL:         postURL,
				PublishedAt: pub,
				Impressions: tw.PublicMetrics.ImpressionCount,
				Likes:       tw.PublicMetrics.LikeCount,
				Replies:     tw.PublicMetrics.ReplyCount,
				Reposts:     tw.PublicMetrics.RetweetCount,
				Quotes:      tw.PublicMetrics.QuoteCount,
				Bookmarks:   tw.PublicMetrics.BookmarkCount,
			}
			postPayload, _ := json.Marshal(sp)
			events = append(events, core.Event{
				Source:     Name,
				Kind:       core.KindSocialPost,
				App:        appName,
				OccurredAt: pub,
				Day:        pubDay,
				Quantity:   sp.Impressions,
				Silent:     true,
				DedupeKey: core.SocialSnapshotKey(
					Name, core.KindSocialPost, tw.ID, pubDay,
					sp.Impressions, sp.Likes, sp.Replies, sp.Reposts, sp.Quotes, sp.Bookmarks,
				),
				Payload: postPayload,
			})

			isBreakout := (s.breakoutImpressions > 0 && sp.Impressions >= s.breakoutImpressions) ||
				(s.breakoutBookmarks > 0 && sp.Bookmarks >= s.breakoutBookmarks)
			if isBreakout && !acc.BreakoutSent[tw.ID] {
				acc.BreakoutSent[tw.ID] = true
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
						DedupeKey:  fmt.Sprintf("%s:%s:%s", Name, core.KindPostBreakout, tw.ID),
						Payload:    postPayload,
					})
				}
			}
		}

		// Keep BreakoutSent bounded.
		if len(acc.BreakoutSent) > 250 {
			keep := make(map[string]bool, len(tweets))
			for _, tw := range tweets {
				if acc.BreakoutSent[tw.ID] {
					keep[tw.ID] = true
				}
			}
			acc.BreakoutSent = keep
		}

		acc.Initialized = true
		acc.LastDay = today
		acc.LastDayFollowers = followers
		acc.LastDayFollowing = following
		acc.LastDayPosts = tweetCount
		st.Accounts[key] = acc
	}

	nextState, err := json.Marshal(st)
	if err != nil {
		return events, rawState, fmt.Errorf("marshal x state: %w", err)
	}
	if len(errs) > 0 && len(events) == 0 {
		return nil, nextState, errors.New(strings.Join(errs, "; "))
	}
	if len(errs) > 0 {
		s.logger.Warn("x: partial poll errors", "errors", strings.Join(errs, "; "))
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
