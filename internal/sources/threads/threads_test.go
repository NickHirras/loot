package threads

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

func TestNewValidation(t *testing.T) {
	if _, err := New(Options{Accounts: []string{"me"}}); err == nil {
		t.Fatal("expected error when access_token missing")
	}
	if _, err := New(Options{AccessToken: "TH-tok"}); err == nil {
		t.Fatal("expected error when accounts missing")
	}
	if _, err := New(Options{AccessToken: "TH-tok", Accounts: []string{"@handle"}}); err == nil {
		t.Fatal("expected error for non-numeric non-me account id")
	}
	src, err := New(Options{
		Targets: []AccountConfig{
			{ID: "me", AccessToken: "TH-personal"},
			{ID: "me", AccessToken: "TH-studio"},
			{ID: "25001234567890", AccessToken: "TH-biz"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error for per-account targets: %v", err)
	}
	if len(src.accounts) != 3 {
		t.Fatalf("expected 3 accounts (two distinct me tokens + numeric), got %d", len(src.accounts))
	}
	if src.accounts[0].stateKey == src.accounts[1].stateKey {
		t.Fatalf("expected distinct state keys for two me tokens, both were %q", src.accounts[0].stateKey)
	}
}

func TestPollBaselineMilestonesRolloverAndBreakout(t *testing.T) {
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	followers := 980
	postViews := 4500

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "25001234567890",
				"username": "nick.builds",
				"name":     "Nick Builds",
			})
		case "/v1.0/25001234567890/threads_insights":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"name": "followers_count", "total_value": map[string]any{"value": followers}},
				},
			})
		case "/v1.0/25001234567890/threads":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":         "th_repost",
						"media_type": "REPOST_FACADE",
						"timestamp":  "2026-12-10T12:00:00+0000",
					},
					{
						"id":         "th_1",
						"text":       "Launching Threads tracking in Loot!",
						"media_type": "TEXT_POST",
						"permalink":  "https://www.threads.com/@nick.builds/post/C9abc",
						"timestamp":  "2026-12-10T11:00:00+0000",
					},
					{
						"id":         "th_old",
						"text":       "Ancient post outside window",
						"media_type": "TEXT_POST",
						"permalink":  "https://www.threads.com/@nick.builds/post/old",
						"timestamp":  "2026-11-01T10:00:00+0000",
					},
				},
			})
		case "/v1.0/th_1/insights":
			// Simulate shares metric rejected (code 100) so fallback is exercised.
			if strings.Contains(r.URL.Query().Get("metric"), "shares") {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{"code": 100, "message": "Unsupported metric shares"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"name": "views", "values": []map[string]any{{"value": postViews}}},
					{"name": "likes", "values": []map[string]any{{"value": 120}}},
					{"name": "replies", "values": []map[string]any{{"value": 18}}},
					{"name": "reposts", "values": []map[string]any{{"value": 24}}},
					{"name": "quotes", "values": []map[string]any{{"value": 6}}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken:         "TH-secret-123",
		Accounts:            []string{"me"},
		BaseURL:             srv.URL,
		BreakoutImpressions: 10_000,
		Client:              srv.Client(),
		Now:                 func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	// Poll 1 (baseline): profile + 1 post (repost facade skipped, old post cut off),
	// no milestones and no breakouts.
	evs1, state1, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll 1: %v", err)
	}
	if len(evs1) != 2 {
		t.Fatalf("poll 1 expected 2 events (profile + 1 post), got %d: %+v", len(evs1), evs1)
	}
	if evs1[0].Kind != core.KindSocialProfile || evs1[0].App != "@nick.builds" || evs1[0].Quantity != 980 {
		t.Fatalf("unexpected profile event: %+v", evs1[0])
	}
	var sp core.SocialPost
	if err := json.Unmarshal(evs1[1].Payload, &sp); err != nil {
		t.Fatalf("unmarshal post: %v", err)
	}
	if sp.PostID != "th_1" || sp.Impressions != 4500 || sp.Likes != 120 || sp.Replies != 18 || sp.Reposts != 24 || sp.Quotes != 6 {
		t.Fatalf("unexpected post metrics: %+v", sp)
	}

	// Poll 2 next day: crosses 1,000 follower milestone, post crosses 10k breakout,
	// and yesterday's social_day chest summary is emitted.
	now = now.Add(24 * time.Hour)
	followers = 1045
	postViews = 15200

	evs2, state2, err := src.Poll(context.Background(), state1)
	if err != nil {
		t.Fatalf("poll 2: %v", err)
	}
	kinds := map[string]core.Event{}
	for _, ev := range evs2 {
		kinds[ev.Kind] = ev
	}
	if _, ok := kinds[core.KindSocialProfile]; !ok {
		t.Error("missing social_profile on poll 2")
	}
	if ev, ok := kinds[core.KindSocialDay]; !ok || !ev.Chest || ev.Day != "2026-12-10" {
		t.Errorf("unexpected social_day: %+v (ok=%v)", ev, ok)
	}
	if ev, ok := kinds[core.KindFollowersMilestone]; !ok || ev.Quantity != 1000 {
		t.Errorf("unexpected followers_milestone: %+v (ok=%v)", ev, ok)
	}
	if ev, ok := kinds[core.KindPostBreakout]; !ok || ev.Quantity != 15200 {
		t.Errorf("unexpected post_breakout: %+v (ok=%v)", ev, ok)
	}

	// Poll 3 same day: breakout and milestone do not fire a second time.
	evs3, _, err := src.Poll(context.Background(), state2)
	if err != nil {
		t.Fatalf("poll 3: %v", err)
	}
	for _, ev := range evs3 {
		if ev.Kind == core.KindFollowersMilestone || ev.Kind == core.KindPostBreakout || ev.Kind == core.KindSocialDay {
			t.Errorf("unexpected duplicate drop on poll 3: %+v", ev)
		}
	}
}

func TestTokenExpiredAndRedaction(t *testing.T) {
	const secret = "TH-SUPER-SECRET-TOKEN-999"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"code":    190,
				"message": "Error validating access token " + secret,
			},
		})
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: secret,
		Accounts:    []string{"me"},
		BaseURL:     srv.URL,
		Client:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	err = src.Check(context.Background())
	if !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked secret token: %s", err.Error())
	}
}

func TestRateLimitCooldown(t *testing.T) {
	var calls atomic.Int32
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "TH-tok",
		Accounts:    []string{"me"},
		BaseURL:     srv.URL,
		Client:      srv.Client(),
		Now:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	_, state, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("rate limit should pause cleanly without hard error, got: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", calls.Load())
	}

	// Next poll during cooldown skips HTTP calls entirely.
	now = now.Add(5 * time.Minute)
	_, _, err = src.Poll(context.Background(), state)
	if err != nil {
		t.Fatalf("poll during cooldown: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected cooldown to skip HTTP call, got %d", calls.Load())
	}
}

func TestCheckPermissionWarning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "123", "username": "nick"})
		case "/v1.0/123/threads_insights":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"code": 10, "message": "Missing threads_manage_insights"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		AccessToken: "TH-tok",
		Accounts:    []string{"me"},
		BaseURL:     srv.URL,
		Client:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	err = src.Check(context.Background())
	if !core.IsWarning(err) {
		t.Fatalf("expected core.Warning when threads_manage_insights is missing, got %v", err)
	}
}

func TestAutoRefreshAndTokenExpiryWarning(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var refreshCalls atomic.Int32
	failRefresh := false
	expectedTok := "TH-initial"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/refresh_access_token":
			refreshCalls.Add(1)
			if failRefresh {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"code":2,"message":"temporary outage"}}`))
				return
			}
			expectedTok = "TH-refreshed-v2"
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": expectedTok,
				"token_type":   "bearer",
				"expires_in":   5184000, // 60 days
			})
		case "/v1.0/me":
			if r.URL.Query().Get("access_token") != expectedTok {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": 190, "message": "bad token"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "123", "username": "nick.hirras"})
		case "/v1.0/123/threads_insights":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"name": "followers_count", "total_value": map[string]any{"value": 24}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	trackFalse := false
	src, err := New(Options{
		AccessToken: "TH-initial",
		Accounts:    []string{"me"},
		BaseURL:     srv.URL,
		TrackPosts:  &trackFalse,
		Client:      srv.Client(),
		Now:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	// Poll 1: fresh token (<25h old) -> does not refresh yet.
	_, state1, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll 1: %v", err)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("expected 0 refreshes on first poll, got %d", refreshCalls.Load())
	}

	// Poll 2 (26h later): auto-refreshes to TH-refreshed-v2 and records 60d expiry.
	now = now.Add(26 * time.Hour)
	_, state2, err := src.Poll(context.Background(), state1)
	if err != nil {
		t.Fatalf("poll 2: %v", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected 1 auto-refresh after 26h, got %d", refreshCalls.Load())
	}
	if th := src.TokenHealth(state2, now); th != nil {
		t.Fatalf("expected no token health warning with 60d remaining, got %+v", th)
	}

	// Poll 3 (50 days later, 10 days left, and refresh temporarily fails):
	// poll still succeeds with current token, TokenHealth warns, and token_expiring drop fires.
	failRefresh = true
	now = now.Add(50 * 24 * time.Hour)
	evs3, state3, err := src.Poll(context.Background(), state2)
	if err != nil {
		t.Fatalf("poll 3 should succeed with current token even if refresh fails: %v", err)
	}
	var warnEv *core.Event
	for i := range evs3 {
		if evs3[i].Kind == core.KindTokenExpiring {
			warnEv = &evs3[i]
		}
	}
	if warnEv == nil || warnEv.Quantity != 10 {
		t.Fatalf("expected token_expiring event with 10 days left, got %+v", warnEv)
	}
	th := src.TokenHealth(state3, now)
	if th == nil || th.DaysLeft != 10 || th.Warning == "" {
		t.Fatalf("expected TokenHealth warning with 10 days left, got %+v", th)
	}
}
