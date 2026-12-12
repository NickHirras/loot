package server

import (
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

func TestDecisionWindows(t *testing.T) {
	s := radarTestServer(t, false)
	ctx := t.Context()
	today := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	day := func(age int) string { return today.AddDate(0, 0, -age).Format(time.DateOnly) }
	p := Plan{Items: []store.PlanItem{
		{ID: 1, App: "Notes", Kind: "experiment", Day: day(8), Metric: "active"},
		{ID: 2, App: "Notes", Kind: "release", Day: day(7)},
		{ID: 3, App: "Other", Kind: "experiment", Day: day(8), Metric: "active"},
	}, Checks: map[int64]PlanCheck{}, Reviews: map[int64]DecisionReview{}}
	for age := 1; age <= 15; age++ {
		n := 100
		if age < 8 {
			n = 75
		} else if age == 8 {
			n = 10000
		}
		if err := s.Store.SaveUsage(ctx, store.UsageDay{App: "Notes", Day: day(age), Active: n}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.reviewDecisions(ctx, &p, today); err != nil {
		t.Fatal(err)
	}
	if len(p.Checks) != 1 || p.Checks[1].Before != 100 || p.Checks[1].After != 75 || p.Reviews[1].Status != "declined" || !p.Reviews[1].Overlap || p.Reviews[2].Status != "pending" || p.Reviews[3].Status != "incomplete" {
		t.Fatal(p.Checks, p.Reviews)
	}
}

func TestDecisionMissingOneFeed(t *testing.T) {
	d := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	var rows []store.BriefDay
	for n := -7; n <= 7; n++ {
		row := store.BriefDay{App: "A", Source: "x", Day: d.AddDate(0, 0, n).Format(time.DateOnly), Revenue: 3, Refunds: 1}
		rows = append(rows, row)
		if n != 3 {
			row.Source = "y"
			rows = append(rows, row)
		}
	}
	c, n := decisionWindow(rows, store.PlanItem{Day: "2026-06-01", Metric: "refunds"}, d)
	if n != 13 || c.Before != 14 || c.After != 13 {
		t.Fatal(c, n)
	}
}
