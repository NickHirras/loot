package store_test

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

func TestAcquisitionCohorts(t *testing.T) {
	ctx := t.Context()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "loot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const d1, d2, d3 = "2026-01-01", "2026-01-02", "2026-01-03"
	index := 0
	ad := func(day, app, source, cur string, spend float64, tracked bool) {
		t.Helper()
		body, err := json.Marshal(core.AdDay{AdID: "a", Ad: "Launch", Spend: spend, Currency: cur, Tracked: tracked, Conversions: map[bool]int{true: 7}[tracked]})
		if err != nil {
			t.Fatal(err)
		}
		id := core.NewID()
		index++
		_, err = s.InsertEvent(ctx, core.Event{ID: id, DedupeKey: id, Kind: core.KindAdDay, Source: source, App: app, Day: day,
			ObservedAt: time.Unix(int64(index), 0), Silent: true, Payload: body})
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(scope string) []store.AcquisitionRow {
		t.Helper()
		r, err := s.Scoped(scope).Acquisition(ctx, d1, d3, store.FunnelOptions{DisplayCurrency: "USD"})
		if err != nil {
			t.Fatal(err)
		}
		return r.Rows
	}
	save := func(d store.AcquisitionDay) {
		t.Helper()
		if err := s.SaveAcquisition(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	ad(d1, "A", "metaads", "USD", 99, true)
	ad(d1, "A", "metaads", "USD", 10, true)
	ad(d2, "A", "metaads", "USD", 20, true)
	ad(d1, "B", "metaads", "USD", 4, false)
	ad(d1, "B", "other", "USD", 9, true)
	rows := read("A")
	if len(rows) != 1 || rows[0].Payers != nil || rows[0].Untracked || *rows[0].Spend != 30 {
		t.Fatalf("ad taps became payers or revisions summed: %+v", rows)
	}
	out := store.AcquisitionDay{App: "A", Day: d1, Source: "metaads", Channel: "ad", AssetID: "a", Payers: 2}
	save(out)
	row := read("A")[0]
	if row.CostPerPayer != nil || row.MatchedDays != 1 || row.SpendDays != 2 {
		t.Fatalf("partial spend coverage: %+v", row)
	}
	out.Day = d2
	out.Payers = 0
	save(out)
	row = read("A")[0]
	if row.CostPerPayer == nil || *row.CostPerPayer != 15 || row.MatchedDays != 2 {
		t.Fatalf("explicit zero missing: %+v", row)
	}
	out.Payers = 1
	save(out)
	save(out)
	row = read("A")[0]
	if *row.Payers != 3 || *row.CostPerPayer != 10 || row.ReportedDays != 2 {
		t.Fatalf("revised outcomes double counted: %+v", row)
	}
	out.Day = d3
	save(out)
	if read("A")[0].CostPerPayer != nil {
		t.Fatal("payer without corresponding spend day included in unit cost")
	}
	ad(d3, "A", "metaads", "ZZZ", 1, true)
	row = read("A")[0]
	if row.CostPerPayer != nil || row.Spend != nil {
		t.Fatal("missing exchange rate counted as zero")
	}
	out.Channel = "post"
	out.Title = "Demo"
	out.Payers = 8
	save(out)
	rows = read("")
	if len(rows) != 4 || rows[0].Title != "Demo" || rows[0].Spend != nil || *rows[0].Payers != 8 || rows[1].Channel != "ad" || *rows[1].Payers != 4 {
		t.Fatalf("merged identities or ranking error: %+v", rows)
	}
	rows = read("B")
	if len(rows) != 2 || rows[0].Payers != nil || rows[1].Payers != nil || !rows[1].Untracked || rows[0].Untracked {
		t.Fatalf("scope leak: %+v", rows)
	}
	if yes, err := s.Scoped("B").HasAcquisition(ctx); err != nil || yes {
		t.Fatal("scope leak", err)
	}
	if yes, err := s.Scoped("A").HasAcquisition(ctx); err != nil || !yes {
		t.Fatal("missing enabled scope", err)
	}
}

func TestAnalyticsCannotCreateBillablePayers(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	const day = "2026-03-01"
	const id = "123456789012345678"
	ad := core.AdDay{AdID: id, Spend: 5, Currency: "USD"}
	insertAll(t, s, adDay(t, "A", day, t0, ad))
	snapshot := func(app, property string, delta time.Duration, n int) core.Event {
		return funnelEvent(t, "googleanalytics", core.KindMetaCohorts, app, "2026-03-03", property, t0.Add(delta), core.MetaCohorts{
			PropertyID: property, From: "2026-01-01", AsOf: "2026-03-03", Currency: "USD",
			Rows: []core.MetaCohort{
				{FirstSession: day, AdID: id, NewUsers: 10, FirstPurchasers: n, GrossRevenue: 0},
				{FirstSession: "2026-02-28", AdID: id, NewUsers: 9},
				{FirstSession: day, AdID: "0000000001", NewUsers: 1},
			},
		})
	}
	insertAll(t, s, snapshot("A", "1", 0, 99), snapshot("A", "1", time.Hour, 3), snapshot("B", "2", 0, 4))
	read := func(app string) store.AcquisitionReport {
		r, err := s.Scoped(app).Acquisition(ctx, day, "2026-03-04", store.FunnelOptions{DisplayCurrency: "USD"})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := read("A")
	if len(r.GA4Meta) != 1 || len(r.GA4Meta[0].Rows) != 1 || r.GA4Meta[0].Rows[0].FirstPurchasers != 3 || len(r.Rows) != 1 || r.Rows[0].Payers != nil || r.Rows[0].CostPerPayer != nil {
		t.Fatalf("observations misreported as paid or scope leak: %+v", r)
	}
	if found, err := s.HasAdOutcomes(ctx, day, "2026-03-04"); found || err != nil {
		t.Fatal("observations became coverage", err)
	}
	if all := read(""); len(all.GA4Meta) != 2 || len(all.GA4Meta[1].Rows) != 0 {
		t.Fatalf("ad ID misassigned to another product: %+v", all)
	}
	if err := s.SaveAcquisition(ctx, store.AcquisitionDay{App: "A", Source: "metaads", Channel: "ad", AssetID: id, Day: day, Payers: 1}); err != nil {
		t.Fatal(err)
	}
	if row := read("A").Rows[0]; *row.Payers != 1 || *row.CostPerPayer != 5 {
		t.Fatalf("billing report conflated with analytics: %+v", row)
	}
}
