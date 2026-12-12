package server_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/sources/revenuecat"
	"github.com/nickhirras/loot/internal/store"
)

func healthRows(t *testing.T, h *harness, app string) []any {
	t.Helper()
	resp, body := h.get(t, "/api/subscription-health?app="+app)
	raw, _ := json.Marshal(body)
	rows, ok := body["apps"].([]any)
	if resp.StatusCode != 200 || !ok || strings.Contains(string(raw), "private-") {
		t.Fatalf("bad response %s", raw)
	}
	return rows
}

func TestSubscriptionHealthSnapshots(t *testing.T) {
	h := newHarness(t, false)
	snap := func(name, id, currency string, age, n int) {
		payload := fmt.Sprintf(`{"project_id":"private-%s","mrr":%d,"mrr_currency":"%s","active_subscriptions":13,"active_trials":0}`, id, n, currency)
		insertBrief(t, h, core.Event{App: name, Source: "revenuecat", Kind: "audience", Day: briefDay(age), Payload: []byte(payload)})
	}
	snap("Notes", "one", "USD", 30, 31)
	snap("Notes", "one", "USD", 2, 47)
	snap("Notes", "one", "USD", 0, 500)
	snap("Clock", "one", "USD", 2, 100)
	snap("Clock", "two", "USD", 1, 100)
	snap("Expired", "one", "USD", 15, 12)
	snap("Weather", "one", "EUR", 2, 13)
	snap("Moved", "old", "USD", 29, 15)
	snap("Moved", "new", "USD", 1, 18)
	if b := healthRows(t, h, "Moved")[0].(map[string]any); b["mrr_delta"] != nil || b["mrr"] != 18. {
		t.Fatal("combined two projects", b)
	}
	if rows := healthRows(t, h, ""); len(rows) != 4 {
		t.Fatalf("unexpected products: %v", rows)
	}
	for name, key := range map[string]string{"Weather": "currency_mismatch", "Clock": "ambiguous"} {
		a := healthRows(t, h, name)[0].(map[string]any)
		if a[key] != true || a["mrr"] != nil || a["arr"] != nil || a["mrr_delta"] != nil {
			t.Fatal(a)
		}
	}
	a := healthRows(t, h, "Notes")[0].(map[string]any)
	if a["source"] != "revenuecat" || a["mrr"] != 47. || a["arr"] != 564. || a["mrr_delta"] != 16. || a["trials"] != 0. || a["subscriptions"] != 13. || a["outcomes"] != nil {
		t.Fatal(a)
	}
	zero := 0.
	if err := h.store.SaveUsage(t.Context(), store.UsageDay{App: "Notes", Day: briefDay(2), MRR: &zero, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	a = healthRows(t, h, "Notes")[0].(map[string]any)
	if a["source"] != "usage" || a["mrr"] != 0. || a["arr"] != 0. || a["mrr_delta"] != nil {
		t.Fatal(a)
	}
	if len(healthRows(t, h, "Unknown")) != 0 {
		t.Fatal("scope leak")
	}
}

func TestSubscriptionHealthWebhooks(t *testing.T) {
	h := newHarness(t, false)
	now := time.Now().UTC().Truncate(24 * time.Hour)
	add := func(chain, event string, age, expires int, extra string) {
		t.Helper()
		body := fmt.Sprintf(`{"event":{"id":"%s","app_id":"Notes","environment":"PRODUCTION","original_transaction_id":"private-%s","original_app_user_id":"private-user","store":"APP_STORE","type":"%s","event_timestamp_ms":%d,"expiration_at_ms":%d,%s}}`, core.NewID(), chain, event, now.AddDate(0, 0, -age).UnixMilli(), now.AddDate(0, 0, expires).UnixMilli(), extra)
		ev, err := revenuecat.ParseEvent([]byte(body), now)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := h.store.InsertEvent(t.Context(), ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Late delivery and duplicate delivery must preserve event-time order.
	add("lost", "EXPIRATION", 6, -6, `"period_type":"NORMAL"`)
	add("lost", "INITIAL_PURCHASE", 36, -6, `"price":10`)
	add("paid", "RENEWAL", 9, 21, `"price":8,"is_trial_conversion":true`)
	add("trial", "EXPIRATION", 8, -8, `"period_type":"TRIAL"`)
	add("paused", "INITIAL_PURCHASE", 33, 12, `"price":4`)
	add("paused", "CANCELLATION", 5, 12, `"cancel_reason":"UNSUBSCRIBE"`)
	add("paused", "UNCANCELLATION", 3, 12, `"price":0`)
	add("billing", "INITIAL_PURCHASE", 32, -2, `"price":11`)
	add("billing", "BILLING_ISSUE", 2, -2, fmt.Sprintf(`"grace_period_expiration_at_ms":%d`, now.AddDate(0, 0, 2).UnixMilli()))
	add("billing", "CANCELLATION", 2, -2, `"cancel_reason":"BILLING_ERROR"`)
	add("cancel", "INITIAL_PURCHASE", 10, 20, `"price":5`)
	add("cancel", "CANCELLATION", 9, 20, `"cancel_reason":"UNSUBSCRIBE"`)
	add("late", "INITIAL_PURCHASE", 4, 60, `"price":25`)
	add("late", "CANCELLATION", 2, 60, `"cancel_reason":"UNSUBSCRIBE"`)
	add("sandbox", "INITIAL_PURCHASE", 12, 18, `"price":999,"environment":"SANDBOX"`)
	add("today", "INITIAL_PURCHASE", 0, 30, `"price":999`)
	add("one-off", "NON_RENEWING_PURCHASE", 1, 30, `"price":999`)
	a := healthRows(t, h, "Notes")[0].(map[string]any)
	if a["mrr"] != nil || a["arr"] != nil {
		t.Fatalf("invented recurring revenue: %v", a)
	}
	o := a["outcomes"].(map[string]any)
	for key, want := range map[string]float64{"opening": 3, "churned": 1, "unresolved": 1, "billing": 1, "cancelled": 1, "exposed_usd": 16, "trials_paid": 1, "trials_expired": 1, "paid_subscriptions": 6, "per_subscription_usd": 10.5} {
		if o[key] != want {
			t.Errorf("%s: want %v, got %+v", key, want, o)
		}
	}
	add("billing", "RENEWAL", 1, 28, `"price":11`)
	o = healthRows(t, h, "Notes")[0].(map[string]any)["outcomes"].(map[string]any)
	if o["unresolved"] != 0. || o["billing"] != 0. || o["exposed_usd"] != 5. || o["per_subscription_usd"] != 12.33 {
		t.Fatalf("recovery: %v", o)
	}
}
