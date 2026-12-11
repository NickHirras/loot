package tiktok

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
	if _, err := New(Options{}); err == nil {
		t.Fatal("expected error with empty options")
	}
	if _, err := New(Options{RefreshToken: "rft-1"}); err == nil {
		t.Fatal("expected error when refresh_token given without client_key/client_secret")
	}
	src, err := New(Options{
		ClientKey:    "ck",
		ClientSecret: "cs",
		RefreshToken: "rft-single",
	})
	if err != nil {
		t.Fatalf("single-account shorthand failed: %v", err)
	}
	if len(src.accounts) != 1 || src.accounts[0].id != "me" {
		t.Fatalf("unexpected single-account setup: %+v", src.accounts)
	}

	multi, err := New(Options{
		ClientKey:    "ck",
		ClientSecret: "cs",
		Targets: []AccountConfig{
			{ID: "personal", RefreshToken: "rft-1"},
			{ID: "studio", AccessToken: "act-2"},
		},
	})
	if err != nil {
		t.Fatalf("multi-account failed: %v", err)
	}
	if len(multi.accounts) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(multi.accounts))
	}
}

func TestPollOAuthRotationPaginationMilestonesAndBreakout(t *testing.T) {
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	followers := 950
	videoViews := 6000
	var refreshCalls atomic.Int32
	currentRefresh := "rft-initial"
	currentAccess := "act-1"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/oauth/token/":
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			if r.FormValue("refresh_token") != currentRefresh {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":             "invalid_grant",
					"error_description": "old refresh token was rotated",
				})
				return
			}
			n := refreshCalls.Add(1)
			currentRefresh = "rft-rotated-" + string(rune('0'+n))
			currentAccess = "act-fresh-" + string(rune('0'+n))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":       currentAccess,
				"expires_in":         86400,
				"refresh_token":      currentRefresh,
				"refresh_expires_in": 31536000,
				"open_id":            "open_123",
				"token_type":         "Bearer",
			})
		case "/v2/user/info/":
			if r.Header.Get("Authorization") != "Bearer "+currentAccess {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{"code": "access_token_invalid", "message": "expired"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"user": map[string]any{
						"open_id":         "open_123",
						"display_name":    "Nick Builds",
						"username":        "nick_builds",
						"follower_count":  followers,
						"following_count": 88,
						"video_count":     25,
					},
				},
				"error": map[string]any{"code": "ok"},
			})
		case "/v2/video/list/":
			var body struct {
				Cursor   int64 `json:"cursor"`
				MaxCount int   `json:"max_count"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Cursor == 0 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"videos": []map[string]any{
							{
								"id":            "74010001",
								"title":         "How I built a Go metrics daemon",
								"create_time":   time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC).Unix(),
								"share_url":     "https://www.tiktok.com/@nick_builds/video/74010001",
								"view_count":    videoViews,
								"like_count":    340,
								"comment_count": 21,
								"share_count":   45,
							},
						},
						"cursor":   1733800000000,
						"has_more": true,
					},
					"error": map[string]any{"code": "ok"},
				})
				return
			}
			// Page 2 has one older video outside the 14-day window -> cut off cleanly.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"videos": []map[string]any{
						{
							"id":          "73000001",
							"title":       "Old clip",
							"create_time": time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC).Unix(),
							"view_count":  90000,
						},
					},
					"cursor":   0,
					"has_more": false,
				},
				"error": map[string]any{"code": "ok"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		ClientKey:           "ck-1",
		ClientSecret:        "cs-secret",
		RefreshToken:        "rft-initial",
		BaseURL:             srv.URL,
		BreakoutImpressions: 10_000,
		Client:              srv.Client(),
		Now:                 func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	// Poll 1: refreshes token (rotating rft-initial -> rft-rotated-1), records baseline.
	evs1, state1, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll 1: %v", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected 1 OAuth refresh on poll 1, got %d", refreshCalls.Load())
	}
	if len(evs1) != 2 {
		t.Fatalf("expected 2 events (profile + 1 in-window video), got %d", len(evs1))
	}
	if evs1[0].App != "@nick_builds" || evs1[0].Quantity != 950 {
		t.Fatalf("unexpected profile event: %+v", evs1[0])
	}

	// Poll 2 (3 hours later, same day): reuses cached access token (no extra OAuth refresh).
	now = now.Add(3 * time.Hour)
	_, state2, err := src.Poll(context.Background(), state1)
	if err != nil {
		t.Fatalf("poll 2: %v", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected cached access token reuse on poll 2, refresh calls = %d", refreshCalls.Load())
	}

	// Poll 3 (next day, 25h later): cached access token expired -> refreshes using
	// the persisted rotated refresh token (rft-rotated-1 -> rft-rotated-2), emits
	// yesterday's chest summary, crosses 1,000 follower milestone, and triggers breakout.
	now = now.Add(25 * time.Hour)
	followers = 1040
	videoViews = 18500
	evs3, _, err := src.Poll(context.Background(), state2)
	if err != nil {
		t.Fatalf("poll 3: %v", err)
	}
	if refreshCalls.Load() != 2 {
		t.Fatalf("expected 2nd OAuth refresh using rotated refresh token, got %d", refreshCalls.Load())
	}
	kinds := map[string]core.Event{}
	for _, ev := range evs3 {
		kinds[ev.Kind] = ev
	}
	if ev, ok := kinds[core.KindSocialDay]; !ok || !ev.Chest || ev.Day != "2026-12-10" {
		t.Errorf("unexpected social_day: %+v (ok=%v)", ev, ok)
	}
	if ev, ok := kinds[core.KindFollowersMilestone]; !ok || ev.Quantity != 1000 {
		t.Errorf("unexpected followers_milestone: %+v (ok=%v)", ev, ok)
	}
	if ev, ok := kinds[core.KindPostBreakout]; !ok || ev.Quantity != 18500 {
		t.Errorf("unexpected post_breakout: %+v (ok=%v)", ev, ok)
	}
}

func TestRotatedRefreshTokenPersistedEvenOnUserInfoError(t *testing.T) {
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/oauth/token/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "act-new",
				"expires_in":    86400,
				"refresh_token": "rft-brand-new",
			})
		case "/v2/user/info/":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"code":"internal_error","message":"boom"}}`))
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		ClientKey:    "ck",
		ClientSecret: "cs",
		RefreshToken: "rft-old",
		BaseURL:      srv.URL,
		Client:       srv.Client(),
		Now:          func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	_, nextState, err := src.Poll(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error from 500 user info")
	}
	var st pollState
	if err := json.Unmarshal(nextState, &st); err != nil {
		t.Fatalf("unmarshal returned state: %v", err)
	}
	if got := st.Accounts["me"].RefreshToken; got != "rft-brand-new" {
		t.Fatalf("rotated refresh_token was lost on poll error: got %q, want rft-brand-new", got)
	}
}

func TestSecretRedactionAndCheck(t *testing.T) {
	const secret = "act.SUPER-SECRET-TOKEN-123"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/user/info/":
			if r.Header.Get("Authorization") == "Bearer bad" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{
						"code":    "access_token_invalid",
						"message": "rejected " + secret,
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":  map[string]any{"user": map[string]any{"open_id": "o1", "username": "nick"}},
				"error": map[string]any{"code": "ok"},
			})
		case "/v2/video/list/":
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"code": "scope_not_authorized", "message": "missing video.list"},
			})
		}
	}))
	defer srv.Close()

	// Check with access_token warns when video.list scope is missing.
	src, err := New(Options{
		AccessToken: secret,
		BaseURL:     srv.URL,
		Client:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := src.Check(context.Background()); !core.IsWarning(err) {
		t.Fatalf("expected warning for missing video.list scope, got %v", err)
	}

	// Check with refresh_token only skips live OAuth call with a Warning so
	// it never rotates/invalidates the user's refresh token outside serve.
	refreshOnly, err := New(Options{
		ClientKey:    "ck",
		ClientSecret: "cs",
		RefreshToken: "rft-1",
		BaseURL:      srv.URL,
		Client:       srv.Client(),
	})
	if err != nil {
		t.Fatalf("new refresh-only: %v", err)
	}
	if err := refreshOnly.Check(context.Background()); !core.IsWarning(err) {
		t.Fatalf("expected warning for refresh-only check, got %v", err)
	}

	// Verify secret redaction on error.
	c := &client{baseURL: srv.URL, http: srv.Client(), now: time.Now}
	err = c.redactErr(errors.New("failed with "+secret), secret)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked in redacted error: %s", err.Error())
	}
}

func TestTikTokRefreshTokenExpiryWarningAndHealth(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/oauth/token/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":       "act-fresh",
				"expires_in":         86400,
				"refresh_token":      "rft-rotated",
				"refresh_expires_in": 10 * 86400, // 10 days left
				"open_id":            "open_123",
			})
		case "/v2/user/info/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"user": map[string]any{
						"open_id":        "open_123",
						"username":       "nick.hirras",
						"follower_count": 24,
					},
				},
				"error": map[string]any{"code": "ok"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	trackFalse := false
	src, err := New(Options{
		ClientKey:    "ck",
		ClientSecret: "cs",
		RefreshToken: "rft-init",
		BaseURL:      srv.URL,
		TrackPosts:   &trackFalse,
		Client:       srv.Client(),
		Now:          func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	evs, state, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	var warnEv *core.Event
	for i := range evs {
		if evs[i].Kind == core.KindTokenExpiring {
			warnEv = &evs[i]
		}
	}
	if warnEv == nil || warnEv.Quantity != 10 {
		t.Fatalf("expected token_expiring event with 10 days left, got %+v", warnEv)
	}
	th := src.TokenHealth(state, now)
	if th == nil || th.DaysLeft != 10 || th.Warning == "" {
		t.Fatalf("expected TokenHealth warning with 10 days left, got %+v", th)
	}
}
