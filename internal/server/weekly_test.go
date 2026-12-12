package server

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

func weeklySample(t *testing.T, s *Server, event core.Event) {
	t.Helper()
	event.ID = core.NewID()
	event.DedupeKey = event.ID
	if _, err := s.Store.InsertEvent(t.Context(), event); err != nil {
		t.Fatal(err)
	}
}

func TestWeeklyCalendar(t *testing.T) {
	s := radarTestServer(t, false)
	for _, example := range []struct{ now, from, to, previous string }{
		{"2027-01-04T00:00:00Z", "2026-12-28", "2027-01-03", "2026-12-21"},
		{"2027-01-03T23:59:59Z", "2026-12-21", "2026-12-27", "2026-12-14"},
		{"2027-01-03T18:01:00-06:00", "2026-12-28", "2027-01-03", "2026-12-21"},
	} {
		now, err := time.Parse(time.RFC3339, example.now)
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.weeklyAt(t.Context(), "", now)
		if err != nil || r.From != example.from || r.To != example.to || r.PreviousFrom != example.previous || r.HasData || len(r.Priorities) == 0 {
			t.Fatalf("%s: %+v %v", example.now, r, err)
		}
	}
}

func TestWeeklyResultsAndPlan(t *testing.T) {
	s := radarTestServer(t, false)
	ctx := t.Context()
	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	day := func(i int) string { return monday.AddDate(0, 0, i).Format(time.DateOnly) }
	for i := -28; i < 3; i++ {
		amount := 20.0
		active, retained := 100, 8
		if i >= -7 {
			amount = 10
			active, retained = 90, 4
		}
		if i >= 0 {
			amount = 9999999
		}
		weeklySample(t, s, core.Event{Day: day(i), App: "A", Source: "appstore", Kind: "sale", IsLedger: true, Quantity: 1, AmountBase: amount})
		if err := s.Store.SaveUsage(ctx, store.UsageDay{Day: day(i), App: "A", Active: active, Cohort: 10, Retained: retained}); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []store.PlanItem{
		{App: "A", Kind: "goal", Title: "PRIVATE milestone", Day: day(30), Currency: "USD", Amount: 1050},
		{App: "A", Kind: "goal", Title: "Closed", Day: day(-5), Currency: "USD", Amount: 100, Done: true},
		{App: "A", Kind: "context", Title: "Future", Day: day(1)},
		{App: "A", Kind: "context", Title: "PRIVATE retention", Day: day(-2), Note: "SECRET"},
		{Kind: "context", Title: "Portfolio growth", Day: day(-30)},
		{App: "A", Kind: "experiment", Title: "PRIVATE checkout", Day: day(-8), Metric: "revenue"},
		{App: "A", Kind: "experiment", Title: "Too soon", Day: day(-7), Metric: "active"},
		{App: "A", Kind: "experiment", Title: "Too old", Day: day(-15), Metric: "active"},
		{App: "B", Kind: "context", Title: "Excluded", Day: day(-6)},
	} {
		if _, err := s.Store.SavePlanItem(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	weeklySample(t, s, core.Event{Day: day(-1), App: "B", Source: "android", Kind: "sale", IsLedger: true, Quantity: 1, AmountBase: 400})
	r, err := s.weeklyAt(ctx, "A", monday.AddDate(0, 0, 3))
	if err != nil {
		t.Fatal(err)
	}
	if !r.HasData || !strings.Contains(r.Headline, "fell by USD 70.00 to USD 70.00") || !strings.Contains(strings.Join(r.Outcomes, " "), "80.0% (56 of 70) to 40.0%") {
		t.Fatal(r)
	}
	if len(r.Goals) != 1 || !strings.Contains(r.Goals[0], "525.00 (50.0%") || len(r.Context) != 2 || len(r.Experiments) != 1 || !strings.Contains(r.Experiments[0], "140.00 → 70.00") || !strings.Contains(r.Experiments[0], "overlapped") {
		t.Fatal(r)
	}
	if len(r.Priorities) != 3 || !strings.Contains(r.Priorities[0], "onboarding") || !strings.Contains(r.Priorities[2], "revenue gap") {
		t.Fatal(r.Priorities)
	}
	safe := r.Headline + strings.Join(r.Priorities, " ") + strings.Join(r.Outcomes, " ")
	if strings.Contains(safe, "PRIVATE") || strings.Contains(safe, "SECRET") {
		t.Fatal("private Plan data escaped", safe)
	}
	raw, _ := json.Marshal(r)
	for _, term := range []string{"9999999", "Closed", "Future", "Excluded", "SECRET", "Too soon", "Too old"} {
		if strings.Contains(string(raw), term) {
			t.Fatalf("found %q in %s", term, raw)
		}
	}
	again, err := s.weeklyAt(ctx, "A", monday.AddDate(0, 0, 4))
	if err != nil || !reflect.DeepEqual(r, again) {
		t.Fatal("results changed within a week", err, again)
	}
	all, err := s.weeklyAt(ctx, "", monday)
	if err != nil || len(all.Coverage) == 0 || strings.Contains(all.Headline, "fell by") || !strings.Contains(strings.Join(all.Outcomes, " "), "A (USD -70.00)") {
		t.Fatal("incomplete portfolio", all, err)
	}
}

func TestWeeklyPartialAndTracked(t *testing.T) {
	s := radarTestServer(t, false)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	day := func(i int) string { return now.AddDate(0, 0, i).Format(time.DateOnly) }
	for i := -14; i < 0; i++ {
		for _, src := range []string{"ios", "android"} {
			if src == "ios" && i == -3 {
				continue
			}
			weeklySample(t, s, core.Event{App: "A", Day: day(i), Source: src, Kind: "sale", IsLedger: true, AmountBase: 1, Quantity: 1})
		}
	}
	for _, i := range []int{-1, -8} {
		weeklySample(t, s, core.Event{App: "A", Day: day(i), Source: "ios", Kind: "subscription_snapshot", Quantity: 200 - i*10})
	}
	ad, _ := json.Marshal(core.AdDay{AdID: "internalID", Spend: 51, Currency: "USD", Tracked: true})
	weeklySample(t, s, core.Event{App: "A", Source: "ads", Day: day(-1), Kind: core.KindAdDay, Payload: ad})
	r, err := s.weeklyAt(t.Context(), "A", now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Headline, "13.00") || len(r.Coverage) == 0 || !strings.Contains(r.Coverage[0], "6 of 7") || !strings.Contains(r.Priorities[0], "ad destination") || !strings.Contains(strings.Join(r.Outcomes, " "), "210 active subscriptions, previously 280") {
		t.Fatal(r)
	}
}

func TestWeeklyEndpoint(t *testing.T) {
	s := radarTestServer(t, false)
	now := time.Now().UTC().Format(time.DateOnly)
	if _, err := s.Store.SavePlanItem(t.Context(), store.PlanItem{App: "A", Day: now, Kind: "goal", Title: "One", Amount: 500, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"A", "B"} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/weekly?app="+app, nil))
		var r WeeklyReview
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil || r.Priorities == nil || r.Experiments == nil || r.Goals == nil || (len(r.Goals) == 1) != (app == "A") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
}
