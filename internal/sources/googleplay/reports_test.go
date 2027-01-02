package googleplay_test

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

func snapshot(t *testing.T, e core.Event) core.ReportSnapshot {
	t.Helper()
	var snap core.ReportSnapshot
	if e.Kind != "report_snapshot" || e.IsLedger || !e.Silent || e.Amount != 0 || bytes.Contains(e.Payload, []byte("order-private")) || json.Unmarshal(e.Payload, &snap) != nil {
		t.Fatalf("invalid report envelope for %q", e.App)
	}
	return snap
}

func TestPlayReportSnapshots(t *testing.T) {
	f := newFakeGCS(t)
	const base = "earnings/earnings_202607.zip"
	csv := readFixture(t, "earnings_202607.csv")
	f.put(base, zipOf(t, "earnings.csv", csv))
	for _, name := range []string{"store_performance_com.example.app_202608_country.csv", "store_performance_com.example.app_202608_traffic_source.csv"} {
		f.put("stats/store_performance/"+name, readFixture(t, name))
	}
	src := newSource(f, "com.example.app")
	src.BackfillMonths = 1
	ctx := context.Background()
	events, state, err := src.Poll(ctx, []byte(`{"audience_seeded":true}`))
	if err != nil || len(events) != 3 {
		t.Fatalf("poll returned %d reports: %v", len(events), err)
	}
	var earningsKey string
	seen := map[string]bool{}
	for _, e := range events {
		if e.App != "com.example.app" {
			t.Fatal("package scope lost")
		}
		snap := snapshot(t, e)
		seen[snap.Report] = true
		switch snap.Report {
		case "play_earnings":
			earningsKey = e.DedupeKey
			totals := map[string]float64{}
			if len(snap.Rows) != 7 {
				t.Fatalf("unexpected components %v", snap.Rows)
			}
			for _, r := range snap.Rows {
				if r.Day != "2026-07-02" || r.Status != "reported" || r.Metric != "proceeds" || r.Dimensions["report_month"] != "202607" {
					t.Fatalf("wrong proceeds row %+v", r)
				}
				if r.Dimensions["type"] == "Adjustment" && r.Value != 0.30 {
					t.Fatalf("decimal addition = %g", r.Value)
				}
				totals[r.Currency] += r.Value
			}
			if math.Abs(totals["USD"]-3.55) > 1e-9 || totals["EUR"] != 2.99 {
				t.Fatalf("wrong proceeds %v", totals)
			}
		case "play_country":
			if len(snap.Rows) != 3 || snap.Rows[0].Dimensions["country"] != "US" || snap.Rows[0].Value != 10 || snap.Rows[1].Value != 1 || snap.Rows[2].Value != 0.1 {
				t.Fatalf("country %+v", snap.Rows)
			}
		case "play_traffic":
			rows := snap.Rows
			if len(rows) != 9 || rows[0].Dimensions["search_term"] != "Other" || !strings.Contains(rows[0].Note, "threshold") ||
				rows[3].Dimensions["utm_source"] != "newsletter" || rows[3].Dimensions["utm_campaign"] != "one, two" || rows[5].Status != "measured" || rows[8].Status != "unavailable" {
				t.Fatalf("traffic %+v", rows)
			}
		}
	}
	if !seen["play_earnings"] || !seen["play_country"] || !seen["play_traffic"] {
		t.Fatalf("missing reports %v", seen)
	}
	events, state, err = src.Poll(ctx, state)
	if err != nil || len(events) != 0 || f.totalDownloads() != 3 {
		t.Fatal("unchanged reports replayed")
	}
	// A failed rewrite leaves the old snapshot and cursor intact.
	f.put(base, zipOf(t, "earnings.csv", bytes.ReplaceAll(csv, []byte("-1.50"), []byte("oops"))))
	events, state, err = src.Poll(ctx, state)
	if err != nil || len(events) != 1 || snapshot(t, events[0]).Key != "status" || snapshot(t, events[0]).Rows[0].Status != "unavailable" {
		t.Fatalf("malformed rewrite: %v (%v)", len(events), err)
	}
	// A correction and a supplemental adjustment to an old month must not
	// become two versions of the base file.
	src.Now = func() time.Time { return fixtureNow.AddDate(0, 3, 0) }
	f.put(base, zipOf(t, "earnings.csv", bytes.ReplaceAll(csv, []byte("-1.50"), []byte("-2.50"))))
	adjustment := strings.Split(string(csv), "\n")
	f.put("earnings/earnings_202607_adjustment.zip", zipOf(t, "adjustment.csv", []byte(adjustment[0]+"\n"+adjustment[6])))
	events, state, err = src.Poll(ctx, state)
	if err != nil || len(events) != 3 {
		t.Fatalf("expected replacement, supplement and recovery, got %d (%v)", len(events), err)
	}
	for _, e := range events {
		snap := snapshot(t, e)
		switch snap.Key {
		case base:
			if e.DedupeKey != earningsKey || snap.Rows[1].Value != -2.5 {
				t.Fatal("correction did not replace base file")
			}
		case "status":
			if snap.Rows[0].Status != "measured" {
				t.Fatal("did not clear previous failure")
			}
		default:
			if e.DedupeKey == earningsKey || len(snap.Rows) != 1 || snap.Rows[0].Value != 0.1 {
				t.Fatal("invalid additional earnings file")
			}
		}
	}
	f.put(base, zipOf(t, "earnings.csv", []byte(adjustment[0]+"\n"+adjustment[9])))
	events, _, err = src.Poll(ctx, state)
	if err != nil || len(events) != 1 || events[0].DedupeKey != earningsKey || len(snapshot(t, events[0]).Rows) != 0 {
		t.Fatal("removed app was left in corrected file")
	}
}

func TestReportPermissionAndRecovery(t *testing.T) {
	f := newFakeGCS(t)
	src := newSource(f, "com.example.app")
	f.status = http.StatusForbidden
	events, state, _ := src.Poll(context.Background(), nil)
	if len(events) != 3 {
		t.Fatalf("got %d reports", len(events))
	}
	for _, e := range events {
		if s := snapshot(t, e); s.Key != "status" || s.Rows[0].Status != "permission" {
			t.Fatal("missing permission diagnostic")
		}
	}
	f.mu.Lock()
	f.status = 0
	f.mu.Unlock()
	events, _, err := src.Poll(context.Background(), state)
	if err != nil || len(events) != 3 {
		t.Fatal("missing recovery")
	}
	for _, e := range events {
		if s := snapshot(t, e); s.Key != "status" || s.Rows[0].Status != "measured" {
			t.Fatal("missing recovery diagnostic")
		}
	}
}

func TestPlayEarningsScopeChangeAndUnallocatedFees(t *testing.T) {
	f := newFakeGCS(t)
	const base = "earnings/earnings_202607.zip"
	f.put(base, zipOf(t, "earnings.csv", readFixture(t, "earnings_202607.csv")))
	src := newSource(f, "com.example.app")
	ctx := context.Background()
	_, state, err := src.Poll(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	src.Packages = nil
	events, state, err := src.Poll(ctx, state)
	if err != nil || len(events) != 3 {
		t.Fatalf("expected 3 partitions after widening scope, got %d (%v)", len(events), err)
	}
	found := false
	for _, e := range events {
		if e.App == "googleplay-unallocated" {
			rows := snapshot(t, e).Rows
			found = len(rows) == 1 && rows[0].Dimensions["type"] == "Chargeback fee" && rows[0].Value == -2
		}
	}
	if !found {
		t.Fatal("unassigned fee lost or attached to an app")
	}
	events, _, err = src.Poll(ctx, state)
	if err != nil || len(events) != 0 {
		t.Fatal("scope change did not stabilize")
	}
}

func TestPlayReconcilesHistoricalOrdersOutsideBackfill(t *testing.T) {
	f := newFakeGCS(t)
	f.put("earnings/earnings_202607_123-1.zip", zipOf(t, "earnings.csv", readFixture(t, "earnings_202607.csv")))
	src := newSource(f, "com.example.app")
	src.BackfillMonths = 1
	src.Now = func() time.Time { return fixtureNow.AddDate(0, 5, 0) }
	src.EarningsMonths = []string{"202607"}
	events, _, err := src.Poll(context.Background(), []byte(`{"audience_seeded":true}`))
	if err != nil || len(events) != 1 || snapshot(t, events[0]).Report != "play_earnings" {
		t.Fatalf("missing historical statement: %d %v", len(events), err)
	}
}
