package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

func TestSocialEndpoint(t *testing.T) {
	h := newHarness(t, false)
	ctx := context.Background()

	t.Run("empty", func(t *testing.T) {
		resp, body := h.get(t, "/api/social")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if body["enabled"] != false {
			t.Errorf("enabled = %v, want false", body["enabled"])
		}
		if days, _ := body["days"].([]any); len(days) != 30 {
			t.Errorf("default window = %d days, want 30", len(days))
		}
		for _, key := range []string{"accounts", "posts", "goals"} {
			if _, ok := body[key].([]any); !ok {
				t.Errorf("%s = %#v, want []", key, body[key])
			}
		}
	})

	t.Run("days validation", func(t *testing.T) {
		for q, want := range map[string]int{"0": 1, "-5": 1, "7": 7, "999": 365} {
			_, body := h.get(t, "/api/social?days="+q)
			if days, _ := body["days"].([]any); len(days) != want {
				t.Errorf("days=%s gave %d days, want %d", q, len(days), want)
			}
		}
		if resp, _ := h.get(t, "/api/social?days=month"); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("days=month status = %d, want 400", resp.StatusCode)
		}
	})

	now := time.Now().UTC()
	today := core.DayOf(now)
	payload, err := json.Marshal(core.SocialProfile{
		Account:   "@nick",
		URL:       "https://x.com/nick",
		Followers: 620,
		Following: 180,
		Posts:     140,
		Listed:    9,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.InsertEvent(ctx, core.Event{
		ID:         core.NewID(),
		Source:     "x",
		Kind:       core.KindSocialProfile,
		App:        "@nick",
		Product:    "Nick",
		Day:        today,
		OccurredAt: now,
		ObservedAt: now,
		Quantity:   620,
		Silent:     true,
		DedupeKey:  core.SocialSnapshotKey("x", core.KindSocialProfile, "nick", today, 620),
		Payload:    payload,
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("populated and scoped", func(t *testing.T) {
		_, all := h.get(t, "/api/social?days=7")
		if all["enabled"] != true {
			t.Fatalf("enabled = %v, want true", all["enabled"])
		}
		totals := all["totals"].(map[string]any)
		if totals["followers"] != 620.0 {
			t.Errorf("followers = %v, want 620", totals["followers"])
		}

		_, nick := h.get(t, "/api/social?days=7&app=Nick")
		if nick["enabled"] != true || nick["product"] != "Nick" {
			t.Errorf("scoped Nick unexpected: %+v", nick)
		}

		_, other := h.get(t, "/api/social?days=7&app=OtherApp")
		if other["enabled"] != false {
			t.Errorf("scoped OtherApp should be disabled, got %+v", other)
		}
	})
}

type expiringSource struct {
	name string
	exp  time.Time
}

func (e expiringSource) Name() string                { return e.name }
func (e expiringSource) PollInterval() time.Duration { return 3 * time.Hour }
func (e expiringSource) Poll(context.Context, []byte) ([]core.Event, []byte, error) {
	return nil, nil, nil
}
func (e expiringSource) TokenHealth(state []byte, now time.Time) *core.TokenHealth {
	if len(state) == 0 {
		return nil
	}
	return &core.TokenHealth{
		Account:   "@nick.hirras",
		ExpiresAt: e.exp,
		DaysLeft:  5,
		Warning:   "@nick.hirras token expires in 5 day(s)",
	}
}

func TestSourcesTokenHealthWarning(t *testing.T) {
	h := newHarness(t, false)
	exp := time.Now().UTC().Add(5 * 24 * time.Hour).Truncate(time.Second)
	h.server.Sources = append(h.server.Sources, expiringSource{name: "threads", exp: exp})
	if err := h.store.SetSourceState(context.Background(), "threads", []byte(`{"accounts":{}}`)); err != nil {
		t.Fatal(err)
	}

	resp, body := h.get(t, "/api/sources")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	sources, _ := body["sources"].([]any)
	found := false
	for _, raw := range sources {
		m, _ := raw.(map[string]any)
		if m["name"] != "threads" {
			continue
		}
		found = true
		if m["token_warning"] != "@nick.hirras token expires in 5 day(s)" {
			t.Errorf("token_warning = %v", m["token_warning"])
		}
		if m["token_expires_at"] != exp.Format(time.RFC3339) {
			t.Errorf("token_expires_at = %v, want %v", m["token_expires_at"], exp.Format(time.RFC3339))
		}
	}
	if !found {
		t.Fatal("threads source not found in /api/sources")
	}
}
