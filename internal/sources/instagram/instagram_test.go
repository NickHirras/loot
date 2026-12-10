package instagram

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

func TestPollBaselineMilestonesBreakoutsAndDayRollover(t *testing.T) {
	var followers atomic.Int64
	var mediaCount atomic.Int64
	var postViews atomic.Int64
	var postSaved atomic.Int64
	followers.Store(480)
	mediaCount.Store(60)
	postViews.Store(1200)
	postSaved.Store(18)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("access_token") != "EAA-test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": "Invalid OAuth access token", "code": 190},
			})
			return
		}
		switch r.URL.Path {
		case "/v27.0/17841400123456789":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":              "17841400123456789",
				"username":        "nick.builds",
				"name":            "Nick",
				"followers_count": followers.Load(),
				"follows_count":   190,
				"media_count":     mediaCount.Load(),
			})
		case "/v27.0/17841400123456789/media":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":                 "18000000001",
						"caption":            "Building Loot in public — Reel walkthrough",
						"media_type":         "VIDEO",
						"media_product_type": "REELS",
						"permalink":          "https://www.instagram.com/reel/Cxyz123/",
						"timestamp":          "2026-12-09T14:00:00+0000",
						"like_count":         95,
						"comments_count":     14,
					},
				},
			})
		case "/v27.0/18000000001/insights":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"name": "views", "values": []map[string]any{{"value": postViews.Load()}}},
					{"name": "saved", "values": []map[string]any{{"value": postSaved.Load()}}},
					{"name": "shares", "values": []map[string]any{{"value": 27}}},
					{"name": "reach", "values": []map[string]any{{"value": 900}}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	src, err := New(Options{
		AccessToken:         "EAA-test-token",
		Accounts:            []string{"17841400123456789"},
		BaseURL:             srv.URL,
		BreakoutImpressions: 10_000,
		BreakoutBookmarks:   50,
		Now:                 func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new instagram source: %v", err)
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
	for _, ev := range evs {
		if ev.Kind == core.KindSocialPost {
			var sp core.SocialPost
			if err := json.Unmarshal(ev.Payload, &sp); err != nil {
				t.Fatalf("unmarshal post: %v", err)
			}
			if sp.Impressions != 1200 || sp.Likes != 95 || sp.Replies != 14 || sp.Reposts != 27 || sp.Bookmarks != 18 {
				t.Fatalf("unexpected post metrics: %+v", sp)
			}
			if sp.URL != "https://www.instagram.com/reel/Cxyz123/" || sp.Account != "@nick.builds" {
				t.Fatalf("unexpected post metadata: %+v", sp)
			}
		}
	}

	// Poll 2: same day, followers cross 500 and Reel goes viral (>10k views).
	followers.Store(515)
	mediaCount.Store(61)
	postViews.Store(14_500)
	postSaved.Store(82)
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
	// and does NOT re-emit the same milestone or breakout.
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
			if sum.NetFollowers != 35 || sum.Impressions != 14_500 || sum.Bookmarks != 82 {
				t.Fatalf("unexpected social_day payload: %+v", sum)
			}
		}
	}
}

func TestAutoBaseURLSelection(t *testing.T) {
	igSrc, err := New(Options{
		AccessToken: "IGAA-instagram-login-token",
		Accounts:    []string{"me"},
	})
	if err != nil {
		t.Fatalf("new ig login source: %v", err)
	}
	if igSrc.accounts[0].client.baseURL != DefaultInstagramBaseURL {
		t.Fatalf("IG token baseURL = %q, want %q", igSrc.accounts[0].client.baseURL, DefaultInstagramBaseURL)
	}

	fbSrc, err := New(Options{
		AccessToken: "EAA-system-user-token",
		Accounts:    []string{"17841400123456789"},
	})
	if err != nil {
		t.Fatalf("new fb source: %v", err)
	}
	if fbSrc.accounts[0].client.baseURL != DefaultGraphBaseURL {
		t.Fatalf("EAA token baseURL = %q, want %q", fbSrc.accounts[0].client.baseURL, DefaultGraphBaseURL)
	}

	// Mixed targets: default Business token + per-account Instagram Login token.
	mixed, err := New(Options{
		AccessToken: "EAA-business-token",
		Targets: []AccountConfig{
			{ID: "17841400111111111"},
			{ID: "me", AccessToken: "IGAA-personal-token"},
			{ID: "me", AccessToken: "IGAA-second-personal-token"},
		},
	})
	if err != nil {
		t.Fatalf("new mixed source: %v", err)
	}
	if len(mixed.accounts) != 3 {
		t.Fatalf("expected 3 accounts (1 business + 2 distinct me), got %d", len(mixed.accounts))
	}
	if mixed.accounts[0].client.baseURL != DefaultGraphBaseURL {
		t.Fatalf("account 0 baseURL = %q, want graph.facebook.com", mixed.accounts[0].client.baseURL)
	}
	if mixed.accounts[1].client.baseURL != DefaultInstagramBaseURL || mixed.accounts[2].client.baseURL != DefaultInstagramBaseURL {
		t.Fatalf("personal IG targets should auto-select graph.instagram.com")
	}
	if mixed.accounts[1].stateKey == mixed.accounts[2].stateKey {
		t.Fatalf("distinct 'me' accounts must not share stateKey: %q", mixed.accounts[1].stateKey)
	}
}

func TestInstagramLoginMeEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v27.0/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":              "900100200",
				"username":        "mira.builds",
				"name":            "Mira Chen",
				"followers_count": 1240,
				"follows_count":   180,
				"media_count":     42,
			})
		case "/v27.0/900100200/media":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "IGAA-token",
		Accounts:    []string{"ME"},
		BaseURL:     srv.URL,
		Now:         func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := src.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	evs, _, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if len(evs) != 1 || evs[0].Kind != core.KindSocialProfile {
		t.Fatalf("expected 1 social_profile event, got %+v", evs)
	}
	var prof core.SocialProfile
	if err := json.Unmarshal(evs[0].Payload, &prof); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if prof.Account != "@mira.builds" || prof.URL != "https://www.instagram.com/mira.builds/" || prof.Followers != 1240 {
		t.Fatalf("unexpected profile: %+v", prof)
	}
}

func TestInsightsMetricFallbackAndPreConversionSkip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v27.0/178414001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "178414001", "username": "creator", "followers_count": 300, "follows_count": 50, "media_count": 2,
			})
		case "/v27.0/178414001/media":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id": "m_fallback", "caption": "Carousel post", "media_type": "CAROUSEL_ALBUM",
						"permalink": "https://www.instagram.com/p/abc/", "timestamp": "2026-12-09T10:00:00+0000",
						"like_count": 30, "comments_count": 5,
					},
					{
						"id": "m_preconv", "caption": "Posted before switching to pro", "media_type": "IMAGE",
						"permalink": "https://www.instagram.com/p/old/", "timestamp": "2026-12-08T10:00:00+0000",
						"like_count": 12, "comments_count": 1,
					},
				},
			})
		case "/v27.0/m_fallback/insights":
			// Simulate Graph rejecting `shares` on this media type with code 100.
			if strings.Contains(r.URL.Query().Get("metric"), "shares") {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{"message": "Unsupported metric shares", "code": 100},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"name": "views", "values": []map[string]any{{"value": 4200}}},
					{"name": "saved", "values": []map[string]any{{"value": 33}}},
					{"name": "reach", "values": []map[string]any{{"value": 3100}}},
				},
			})
		case "/v27.0/m_preconv/insights":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": "Media posted before business account conversion", "code": 100, "error_subcode": 2108006},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "EAA-token",
		Accounts:    []string{"178414001"},
		BaseURL:     srv.URL,
		Now:         func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	evs, _, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	posts := map[string]core.SocialPost{}
	for _, ev := range evs {
		if ev.Kind == core.KindSocialPost {
			var sp core.SocialPost
			_ = json.Unmarshal(ev.Payload, &sp)
			posts[sp.PostID] = sp
		}
	}
	if got := posts["m_fallback"]; got.Impressions != 4200 || got.Bookmarks != 33 {
		t.Fatalf("fallback post unexpected: %+v", got)
	}
	if got := posts["m_preconv"]; got.Likes != 12 || got.Impressions != 0 {
		t.Fatalf("pre-conversion post unexpected: %+v", got)
	}
}

func TestInsightsPermissionWarning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v27.0/178414001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "178414001", "username": "creator", "followers_count": 300, "follows_count": 50, "media_count": 1,
			})
		case "/v27.0/178414001/media":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "m1", "caption": "Hi", "permalink": "https://www.instagram.com/p/1/", "timestamp": "2026-12-09T10:00:00+0000", "like_count": 5, "comments_count": 2},
				},
			})
		case "/v27.0/m1/insights":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": "Missing instagram_manage_insights permission", "code": 10},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "EAA-token",
		Accounts:    []string{"178414001"},
		BaseURL:     srv.URL,
		Now:         func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	err = src.Check(context.Background())
	if !core.IsWarning(err) {
		t.Fatalf("expected core.Warning from Check when insights permission missing, got: %v", err)
	}

	// Poll still succeeds with likes & comments.
	evs, _, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll should succeed when insights denied: %v", err)
	}
	if countKinds(evs)[core.KindSocialPost] != 1 {
		t.Fatalf("expected 1 post snapshot, got %+v", countKinds(evs))
	}
}

func TestRateLimitPausesCleanly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"message": "User request limit reached", "code": 17},
		})
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	src, err := New(Options{
		AccessToken: "EAA-token",
		Accounts:    []string{"178414001"},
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

	// Second poll within cooldown skips immediately without hitting the server.
	now = now.Add(5 * time.Minute)
	evs, _, err = src.Poll(context.Background(), state)
	if err != nil || len(evs) != 0 {
		t.Fatalf("cooldown poll unexpected: evs=%d err=%v", len(evs), err)
	}
}

func TestTokenRedactedFromErrors(t *testing.T) {
	secret := "EAA_SUPER_SECRET_TOKEN_12345"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"message": "Invalid token " + secret + " on access_token=" + secret,
				"code":    190,
			},
		})
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: secret,
		Accounts:    []string{"178414001"},
		BaseURL:     srv.URL,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	err = src.Check(context.Background())
	if err == nil {
		t.Fatalf("expected error")
	}
	if !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired, got: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("token leaked into error message: %s", err.Error())
	}
}

func TestPaginationStopsAtPostWindowAndRebasesNext(t *testing.T) {
	var pageCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v27.0/178414001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "178414001", "username": "creator", "followers_count": 100, "follows_count": 10, "media_count": 5,
			})
		case "/v27.0/178414001/media":
			n := pageCalls.Add(1)
			if r.URL.Query().Get("after") == "" {
				// Point paging.next at an evil host to prove rebase keeps it on srv.URL.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": "p1", "caption": "Today", "permalink": "https://www.instagram.com/p/1/", "timestamp": "2026-12-09T10:00:00+0000", "like_count": 10},
					},
					"paging": map[string]any{
						"next": "https://evil.example/v27.0/178414001/media?after=cursor2&access_token=other",
					},
				})
				return
			}
			if n == 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": "p2", "caption": "In window", "permalink": "https://www.instagram.com/p/2/", "timestamp": "2026-12-01T10:00:00+0000", "like_count": 5},
						{"id": "p3", "caption": "Too old", "permalink": "https://www.instagram.com/p/3/", "timestamp": "2026-11-01T10:00:00+0000", "like_count": 99},
					},
					"paging": map[string]any{
						"next": "https://evil.example/v27.0/178414001/media?after=cursor3",
					},
				})
				return
			}
			t.Errorf("unexpected third page request")
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken:    "EAA-token",
		Accounts:       []string{"178414001"},
		BaseURL:        srv.URL,
		PostWindowDays: 14,
		Now:            func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	evs, _, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if countKinds(evs)[core.KindSocialPost] != 2 {
		t.Fatalf("expected 2 in-window posts (p1 and p2), got %+v", countKinds(evs))
	}
	if pageCalls.Load() != 2 {
		t.Fatalf("expected 2 media page calls, got %d", pageCalls.Load())
	}
}

func TestValidationErrors(t *testing.T) {
	if _, err := New(Options{Accounts: []string{"178414001"}}); err == nil {
		t.Fatalf("expected error for missing token")
	}
	if _, err := New(Options{AccessToken: "EAA-token"}); err == nil {
		t.Fatalf("expected error for empty accounts")
	}
	if _, err := New(Options{AccessToken: "EAA-token", Accounts: []string{"@handle"}}); err == nil {
		t.Fatalf("expected error for non-numeric handle")
	}
}

func countKinds(evs []core.Event) map[string]int {
	out := make(map[string]int)
	for _, ev := range evs {
		out[ev.Kind]++
	}
	return out
}
