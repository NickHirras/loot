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
