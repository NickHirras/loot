package x

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

func TestPollBaselineMilestonesBreakoutsAndDayRollover(t *testing.T) {
	var followers atomic.Int64
	var tweetsCount atomic.Int64
	var postImpr atomic.Int64
	followers.Store(480)
	tweetsCount.Store(100)
	postImpr.Store(1200)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/2/users/by/username/nick", "/2/users/42":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":       "42",
					"name":     "Nick",
					"username": "nick",
					"public_metrics": map[string]any{
						"followers_count": followers.Load(),
						"following_count": 210,
						"tweet_count":     tweetsCount.Load(),
						"listed_count":    14,
					},
				},
			})
		case "/2/users/42/tweets":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":         "9001",
						"text":       "Built an open-source gamified dashboard for indie devs",
						"created_at": "2026-12-09T14:00:00Z",
						"public_metrics": map[string]any{
							"impression_count": postImpr.Load(),
							"like_count":       45,
							"reply_count":      8,
							"retweet_count":    12,
							"quote_count":      3,
							"bookmark_count":   20,
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	src, err := New(Options{
		BearerToken:         "test-token",
		Accounts:            []string{"@nick"},
		BaseURL:             srv.URL,
		BreakoutImpressions: 10_000,
		BreakoutBookmarks:   50,
		Now:                 func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new x source: %v", err)
	}

	if err := src.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}

	// Poll 1: establishes baseline -> profile + post snapshots, no spammy old milestones.
	evs, state, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll 1: %v", err)
	}
	kinds := countKinds(evs)
	if kinds[core.KindSocialProfile] != 1 || kinds[core.KindSocialPost] != 1 {
		t.Fatalf("poll 1 unexpected kinds: %+v", kinds)
	}
	if kinds[core.KindFollowersMilestone] != 0 || kinds[core.KindPostBreakout] != 0 {
		t.Fatalf("poll 1 should not emit historical milestones/breakouts: %+v", kinds)
	}

	// Poll 2: same day, followers cross 500 and post goes viral (>10k impressions).
	followers.Store(515)
	tweetsCount.Store(102)
	postImpr.Store(14_500)
	now = now.Add(3 * time.Hour)

	evs, state, err = src.Poll(context.Background(), state)
	if err != nil {
		t.Fatalf("poll 2: %v", err)
	}
	kinds = countKinds(evs)
	if kinds[core.KindFollowersMilestone] != 1 {
		t.Fatalf("poll 2 expected 1 followers_milestone, got %+v", kinds)
	}
	if kinds[core.KindPostBreakout] != 1 {
		t.Fatalf("poll 2 expected 1 post_breakout, got %+v", kinds)
	}

	// Poll 3: next UTC day -> emits daily chest summary for Dec 9 (+35 followers),
	// and does NOT re-emit the same milestone or breakout!
	now = time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC)
	followers.Store(520)

	evs, _, err = src.Poll(context.Background(), state)
	if err != nil {
		t.Fatalf("poll 3: %v", err)
	}
	kinds = countKinds(evs)
	if kinds[core.KindSocialDay] != 1 {
		t.Fatalf("poll 3 expected 1 social_day chest summary, got %+v", kinds)
	}
	if kinds[core.KindFollowersMilestone] != 0 || kinds[core.KindPostBreakout] != 0 {
		t.Fatalf("poll 3 re-emitted milestone or breakout: %+v", kinds)
	}

	for _, ev := range evs {
		if ev.Kind == core.KindSocialDay {
			if !ev.Chest || ev.Day != "2026-12-09" || ev.Quantity != 35 {
				t.Fatalf("unexpected social_day event: %+v", ev)
			}
			var sum core.SocialDaySummary
			if err := json.Unmarshal(ev.Payload, &sum); err != nil {
				t.Fatalf("unmarshal social_day: %v", err)
			}
			if sum.NetFollowers != 35 || sum.Impressions != 14_500 {
				t.Fatalf("unexpected social_day payload: %+v", sum)
			}
		}
	}
}

func TestRateLimitPausesCleanly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-rate-limit-reset", "1800000000")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	now := time.Unix(1799999000, 0).UTC()
	src, err := New(Options{
		BearerToken: "test-token",
		Accounts:    []string{"nick"},
		BaseURL:     srv.URL,
		Now:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	evs, state, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("rate limit should not return error, got: %v", err)
	}
	if len(evs) != 0 || len(state) == 0 {
		t.Fatalf("expected 0 events and persisted rate-limit state")
	}
}

func countKinds(evs []core.Event) map[string]int {
	out := make(map[string]int)
	for _, ev := range evs {
		out[ev.Kind]++
	}
	return out
}
