package facebook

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

func TestPollSystemUserTokenExchangeMilestonesBreakoutsAndRollover(t *testing.T) {
	var followers atomic.Int64
	var postViews atomic.Int64
	followers.Store(480)
	postViews.Store(1400)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := r.URL.Query().Get("access_token")
		switch r.URL.Path {
		case "/v27.0/me/accounts":
			if tok != "EAA-system-user" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "1029384756", "access_token": "EAA-page-token-1"},
				},
			})
		case "/v27.0/1029384756":
			if tok != "EAA-page-token-1" {
				t.Errorf("expected exchanged page token, got %q", tok)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":              "1029384756",
				"name":            "Little Theta",
				"username":        "littletheta",
				"link":            "https://www.facebook.com/littletheta",
				"followers_count": followers.Load(),
			})
		case "/v27.0/1029384756/published_posts":
			if tok != "EAA-page-token-1" {
				t.Errorf("expected exchanged page token for posts, got %q", tok)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":            "1029384756_99001",
						"message":       "Shipped v2.0 with brand tracking!",
						"permalink_url": "https://www.facebook.com/littletheta/posts/99001",
						"created_time":  "2026-12-09T14:00:00+0000",
						"shares":        map[string]any{"count": 19},
					},
				},
			})
		case "/v27.0/1029384756_99001/insights":
			if tok != "EAA-page-token-1" {
				t.Errorf("expected exchanged page token for insights, got %q", tok)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"name": "post_media_view", "values": []map[string]any{{"value": postViews.Load()}}},
					{"name": "post_reactions_by_type_total", "values": []map[string]any{{"value": map[string]int{"like": 70, "love": 18}}}},
					{"name": "post_activity_by_action_type", "values": []map[string]any{{"value": map[string]int{"comment": 11, "share": 15}}}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	src, err := New(Options{
		AccessToken:         "EAA-system-user",
		Pages:               []string{"1029384756"},
		BaseURL:             srv.URL,
		BreakoutImpressions: 10_000,
		Now:                 func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new facebook source: %v", err)
	}

	if err := src.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}

	// Poll 1: baseline -> profile + post snapshots, no historical drops.
	evs, state, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll 1: %v", err)
	}
	kinds := countKinds(evs)
	if kinds[core.KindSocialProfile] != 1 || kinds[core.KindSocialPost] != 1 {
		t.Fatalf("poll 1 unexpected kinds: %+v", kinds)
	}
	if kinds[core.KindFollowersMilestone] != 0 || kinds[core.KindPostBreakout] != 0 {
		t.Fatalf("poll 1 should not emit historical drops: %+v", kinds)
	}
	for _, ev := range evs {
		if ev.Kind == core.KindSocialPost {
			var sp core.SocialPost
			_ = json.Unmarshal(ev.Payload, &sp)
			if sp.Impressions != 1400 || sp.Likes != 88 || sp.Replies != 11 || sp.Reposts != 19 {
				t.Fatalf("unexpected post metrics: %+v", sp)
			}
			if sp.Account != "@littletheta" || sp.URL != "https://www.facebook.com/littletheta/posts/99001" {
				t.Fatalf("unexpected post metadata: %+v", sp)
			}
		}
	}

	// Poll 2: cross 500 followers and >10k views.
	followers.Store(520)
	postViews.Store(16_500)
	now = now.Add(3 * time.Hour)

	evs, state, err = src.Poll(context.Background(), state)
	if err != nil {
		t.Fatalf("poll 2: %v", err)
	}
	kinds = countKinds(evs)
	if kinds[core.KindFollowersMilestone] != 1 || kinds[core.KindPostBreakout] != 1 {
		t.Fatalf("poll 2 expected milestone + breakout, got %+v", kinds)
	}

	// Poll 3: next UTC day -> daily chest summary for Dec 9 (+40 followers), no duplicates.
	now = time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC)
	followers.Store(525)

	evs, _, err = src.Poll(context.Background(), state)
	if err != nil {
		t.Fatalf("poll 3: %v", err)
	}
	kinds = countKinds(evs)
	if kinds[core.KindSocialDay] != 1 || kinds[core.KindFollowersMilestone] != 0 || kinds[core.KindPostBreakout] != 0 {
		t.Fatalf("poll 3 unexpected kinds: %+v", kinds)
	}
	for _, ev := range evs {
		if ev.Kind == core.KindSocialDay {
			if !ev.Chest || ev.Day != "2026-12-09" || ev.Quantity != 40 {
				t.Fatalf("unexpected social_day: %+v", ev)
			}
			var sum core.SocialDaySummary
			_ = json.Unmarshal(ev.Payload, &sum)
			if sum.NetFollowers != 40 || sum.Impressions != 16_500 || sum.Posts != 1 {
				t.Fatalf("unexpected social_day payload: %+v", sum)
			}
		}
	}
}

func TestDirectPageTokenAndMetricFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v27.0/me/accounts":
			// Direct Page tokens fail on /me/accounts; source must fall back cleanly.
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": "Tried accessing nonexisting field (accounts) on node type (Page)", "code": 100},
			})
		case "/v27.0/555123":
			// Page without a custom username uses Name as account and fan_count fallback.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "555123",
				"name":      "Nistis App",
				"link":      "https://www.facebook.com/555123",
				"fan_count": 320,
			})
		case "/v27.0/555123/published_posts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":            "555123_1",
						"story":         "Nistis App shared a link.",
						"permalink_url": "https://www.facebook.com/555123/posts/1",
						"created_time":  "2026-12-09T10:00:00+0000",
					},
				},
			})
		case "/v27.0/555123_1/insights":
			if strings.Contains(r.URL.Query().Get("metric"), "post_media_view") {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{"message": "Invalid metric", "code": 100},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"name": "post_total_media_view_unique", "values": []map[string]any{{"value": 2400}}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "EAA-direct-page-token",
		Pages:       []string{"555123"},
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
	for _, ev := range evs {
		switch ev.Kind {
		case core.KindSocialProfile:
			var p core.SocialProfile
			_ = json.Unmarshal(ev.Payload, &p)
			if p.Account != "Nistis App" || p.Followers != 320 || p.DisplayName != "" {
				t.Fatalf("unexpected profile: %+v", p)
			}
		case core.KindSocialPost:
			var sp core.SocialPost
			_ = json.Unmarshal(ev.Payload, &sp)
			if sp.Impressions != 2400 || sp.Text != "Nistis App shared a link." {
				t.Fatalf("unexpected post: %+v", sp)
			}
		}
	}
}

func TestInsightsPermissionWarning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v27.0/me/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case "/v27.0/555123":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "555123", "name": "Test Page", "followers_count": 200})
		case "/v27.0/555123/published_posts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "555123_1", "message": "Hello", "created_time": "2026-12-09T10:00:00+0000"},
				},
			})
		case "/v27.0/555123_1/insights":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": "Missing read_insights permission", "code": 10},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "EAA-token",
		Pages:       []string{"555123"},
		BaseURL:     srv.URL,
		Now:         func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := src.Check(context.Background()); !core.IsWarning(err) {
		t.Fatalf("expected core.Warning from Check, got: %v", err)
	}
	if evs, _, err := src.Poll(context.Background(), nil); err != nil || countKinds(evs)[core.KindSocialPost] != 1 {
		t.Fatalf("poll should still succeed: evs=%d err=%v", len(evs), err)
	}
}

func TestRateLimitAndTokenRedaction(t *testing.T) {
	secret := "EAA_FB_SECRET_999"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v27.0/me/accounts" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		if r.URL.Path == "/v27.0/111" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": "Expired token " + secret, "code": 190},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"message": "Page request limit reached", "code": 32},
		})
	}))
	defer srv.Close()

	src1, _ := New(Options{AccessToken: secret, Pages: []string{"111"}, BaseURL: srv.URL})
	err := src1.Check(context.Background())
	if !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("token leaked into error: %s", err.Error())
	}

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	src2, _ := New(Options{AccessToken: secret, Pages: []string{"222"}, BaseURL: srv.URL, Now: func() time.Time { return now }})
	evs, state, err := src2.Poll(context.Background(), nil)
	if err != nil || len(evs) != 0 || len(state) == 0 {
		t.Fatalf("expected clean rate-limit pause: evs=%d state=%d err=%v", len(evs), len(state), err)
	}
}

func TestValidationErrors(t *testing.T) {
	if _, err := New(Options{Pages: []string{"12345"}}); err == nil {
		t.Fatalf("expected error for missing token")
	}
	if _, err := New(Options{AccessToken: "EAA-token"}); err == nil {
		t.Fatalf("expected error for empty pages")
	}
	if _, err := New(Options{AccessToken: "EAA-token", Pages: []string{"my-page-slug"}}); err == nil {
		t.Fatalf("expected error for non-numeric page ID")
	}
}

func TestMultiplePagesSharedAndDedicatedTokens(t *testing.T) {
	var meAccountsCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := r.URL.Query().Get("access_token")
		switch r.URL.Path {
		case "/v27.0/me/accounts":
			if tok == "EAA-business" {
				meAccountsCalls.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{
						{"id": "1001", "access_token": "EAA-pg-1001"},
						{"id": "1002", "access_token": "EAA-pg-1002"},
					},
				})
				return
			}
			// Direct personal page token fails on /me/accounts.
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "not a user", "code": 100}})
		case "/v27.0/1001":
			if tok != "EAA-pg-1001" {
				t.Errorf("page 1001 got token %q", tok)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "1001", "name": "Macro Trainer", "username": "macrotrainer", "followers_count": 900})
		case "/v27.0/1002":
			if tok != "EAA-pg-1002" {
				t.Errorf("page 1002 got token %q", tok)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "1002", "name": "Nistis", "username": "nistisapp", "followers_count": 400})
		case "/v27.0/2001":
			if tok != "EAA-personal-page" {
				t.Errorf("page 2001 got token %q", tok)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "2001", "name": "Nick Hirras", "username": "nickhirras", "followers_count": 650})
		case "/v27.0/1001/published_posts", "/v27.0/1002/published_posts", "/v27.0/2001/published_posts":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "EAA-business",
		BaseURL:     srv.URL,
		Targets: []PageConfig{
			{ID: "1001"},
			{ID: "1002"},
			{ID: "2001", AccessToken: "EAA-personal-page"},
		},
		Now: func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) },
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
	if countKinds(evs)[core.KindSocialProfile] != 3 {
		t.Fatalf("expected 3 social_profile snapshots, got %+v", countKinds(evs))
	}
	// Check + Poll each called /me/accounts once for EAA-business (cached across 1001 & 1002).
	if meAccountsCalls.Load() != 2 {
		t.Fatalf("expected 2 cached /me/accounts calls (1 in Check, 1 in Poll), got %d", meAccountsCalls.Load())
	}
}

func countKinds(evs []core.Event) map[string]int {
	out := make(map[string]int)
	for _, ev := range evs {
		out[ev.Kind]++
	}
	return out
}
