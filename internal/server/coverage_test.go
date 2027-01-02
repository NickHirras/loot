package server_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

func TestCoverageReadsSeparateCohorts(t *testing.T) {
	h := newHarness(t, false)
	day := briefDay(1)
	usage := fmt.Sprintf(`{"app":"A","day":"%s","active":20,"activated":3,"cohort":10,"retained":2}`, day)
	if r, _ := h.post(t, "/api/usage", usage); r.StatusCode != 200 {
		t.Fatal(r.Status)
	}
	for _, app := range []string{"A", "B"} {
		ev := core.ReportEvent("revenuecat", app, "rc_subscription_retention", "cohort", time.Now(), []core.ReportRow{
			{Day: day, Metric: "subscribers", Value: 5, Status: "measured"}, {Day: day, Metric: "renewals", Value: 3, Status: "measured"},
		})
		ev.Product = app
		if err := h.store.ReplaceReport(context.Background(), ev, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{"offset=-1", "limit=501", "from=abc", "from=2026-06-02&to=2026-06-01"} {
		if r, _ := h.get(t, "/api/coverage?"+q); r.StatusCode != 400 {
			t.Errorf("accepted %s", q)
		}
	}
	for i := 0; i < 2; i++ {
		r, v := h.get(t, fmt.Sprintf("/api/coverage?app=A&limit=1&offset=%d&report=rc_subscription_retention", i))
		if r.StatusCode != 200 || v["more"] != (i == 0) {
			t.Fatal(r.Status, v)
		}
		obs := v["observations"].([]any)
		if len(obs) != 1 || obs[0].(map[string]any)["product"] != "A" || obs[0].(map[string]any)["value"] != float64(5-2*i) {
			t.Fatal(obs)
		}
	}
	if r, _ := h.post(t, "/api/usage", fmt.Sprintf(`{"app":"A","day":"%s","period":7,"measure":"subscription_retention"}`, day)); r.StatusCode != 400 {
		t.Fatal("chart input accepted")
	}
	rows, err := h.store.Usage(context.Background(), "A", day, day)
	if err != nil || len(rows) != 1 || rows[0].Cohort != 10 || rows[0].Retained != 2 {
		t.Fatal(rows, err)
	}
}
