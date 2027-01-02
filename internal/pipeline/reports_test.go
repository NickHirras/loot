package pipeline_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/pipeline"
	"github.com/nickhirras/loot/internal/store"
)

type reportResolver string

func (r reportResolver) Resolve(_, app string) string {
	if app == "com.example.app" || app == "Example iOS" {
		return string(r)
	}
	return app
}

func ingestSilent(t *testing.T, p *pipeline.Pipeline, e core.Event) {
	t.Helper()
	drop, err := p.Ingest(context.Background(), e)
	if err != nil || drop != nil {
		t.Fatalf("ingest %s: drop=%v err=%v", e.DedupeKey, drop, err)
	}
}

func TestMerchantSnapshotsReplaceAtomically(t *testing.T) {
	p, st, _ := newPipeline(t)
	p.Products = reportResolver("Example")
	ctx := context.Background()
	const day = "2026-07-02"
	const app = "com.example.app"
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	for _, e := range []core.Event{
		{Source: "appstore", App: "Example iOS", Kind: "sale", Day: day, Amount: 50.61, Currency: "USD", Quantity: 1, DedupeKey: "apple"},
		{Source: "googleplay", App: app, Kind: "iap", Day: day, Amount: 2.99, Currency: "USD", Quantity: 1, DedupeKey: "play"},
		{Source: "googleplay", App: app, Kind: "refund", Day: day, Amount: -1, Currency: "USD", Quantity: -1, DedupeKey: "refund"},
	} {
		e.IsLedger = true
		e.Silent = true
		ingestSilent(t, p, e)
	}
	view := st.Scoped("Example")
	check := func(wantRevenue float64, history int) {
		t.Helper()
		v, err := view.VaultSummary(ctx, day, day, "USD", day)
		if err != nil {
			t.Fatal(err)
		}
		if v.Totals.RevenueBase != wantRevenue || v.Totals.Units != 2 || v.Totals.Refunds != 1 || v.Totals.Drops != 0 || v.Series[0].RevenueBase != wantRevenue {
			t.Fatalf("vault totals %+v, series %+v, expected %.2f with 2 units and 1 refund", v.Totals, v.Series, wantRevenue)
		}
		var n int
		if err := st.DB().QueryRow("SELECT COUNT(*) FROM earnings_history").Scan(&n); err != nil || n != history {
			t.Fatalf("got %d archived versions, want %d (%v)", n, history, err)
		}
	}
	check(50.61, 0)
	row := func(kind, currency string, value float64) core.ReportRow {
		return core.ReportRow{Day: day, Metric: "proceeds", Status: "reported", Unit: "money", Currency: currency, Value: value, Dimensions: map[string]string{"type": kind}}
	}
	lineItems := []core.ReportRow{row("Charge", "USD", 2.99), row("Google fee", "USD", -0.45), row("Charge refund", "USD", -1), row("Google fee refund", "USD", 0.15)}
	const base = "earnings/earnings_202607.zip"
	snap := core.ReportEvent("googleplay", app, "play_earnings", base, now, lineItems)
	ingestSilent(t, p, snap)
	ingestSilent(t, p, snap)
	ingestSilent(t, p, core.ReportEvent("googleplay", "different.app", "play_earnings", base, now, []core.ReportRow{row("Charge", "USD", 1000)}))
	check(52.30, 0)

	supplement := core.ReportEvent("googleplay", app, "play_earnings", "earnings/earnings_202607_adjustment.zip", now, []core.ReportRow{row("Adjustment", "EUR", 0.8), row("Adjustment", "XYZ", 40)})
	ingestSilent(t, p, supplement)
	ingestSilent(t, p, supplement)
	check(53.30, 0)
	money, err := view.MoneyByBasis(ctx, day, day)
	if err != nil || len(money) != 5 {
		t.Fatalf("separate bases and currencies: %+v (%v)", money, err)
	}
	for _, m := range money {
		switch {
		case m.Product != "Example":
			t.Fatalf("scope leak: %+v", m)
		case m.Source == "appstore":
			if m.Basis != "developer_proceeds" || m.Status != "provisional" || m.Amount != 50.61 {
				t.Fatal(m)
			}
		case m.Basis == "customer_gross":
			if m.Status != "estimated" || m.Currency != "USD" || m.Amount < 1.989 || m.Amount > 1.991 {
				t.Fatal(m)
			}
		case m.Currency == "XYZ":
			if m.MissingFX != 1 || m.Amount != 40 {
				t.Fatal(m)
			}
		case m.Status != "reported" || m.Basis != "developer_proceeds":
			t.Fatal(m)
		}
	}

	// Force a failure after the old entries were retired and the first new
	// entry inserted. Neither the archive nor the visible ledger may change.
	lineItems[1].Value = -0.35
	corrected := core.ReportEvent("googleplay", app, "play_earnings", base, now.Add(time.Hour), lineItems)
	if _, err := st.DB().Exec(`CREATE TRIGGER fail_report BEFORE INSERT ON events
 WHEN NEW.kind='play_earnings' AND NEW.amount<0 BEGIN SELECT RAISE(ABORT,'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ingest(ctx, corrected); err == nil {
		t.Fatal("accepted a partial replacement")
	}
	check(53.30, 0)
	if _, err := st.DB().Exec("DROP TRIGGER fail_report"); err != nil {
		t.Fatal(err)
	}
	ingestSilent(t, p, corrected)
	ingestSilent(t, p, corrected)
	ingestSilent(t, p, snap) // an older response must not revert a correction
	check(53.40, 1)
	var old []byte
	if err := st.DB().QueryRow("SELECT payload FROM earnings_history").Scan(&old); err != nil {
		t.Fatal(err)
	}
	var previous core.ReportSnapshot
	if json.Unmarshal(old, &previous) != nil || len(previous.Rows) != 4 || previous.Rows[1].Value != -0.45 {
		t.Fatal("archive lost original fee")
	}
	ingestSilent(t, p, core.ReportEvent("googleplay", app, "play_earnings", base, now.Add(2*time.Hour), nil))
	check(51.61, 2)
	if len(listDrops(t, st)) != 0 {
		t.Fatal("reported proceeds generated drops")
	}
}

func TestCoverageRetainsMeasuredRowsAndScopesProviderStatus(t *testing.T) {
	p, st, _ := newPipeline(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	const report = "apple_analytics"
	rows := []core.ReportRow{
		{Day: "2026-07-01", Metric: "impressions", Unit: "count", Status: "measured", Value: 8},
		{Day: "2026-07-02", Metric: "sessions", Unit: "count", Status: "measured", Value: 0},
		{Day: "2026-07-02", Metric: "downloads", Unit: "count", Status: "suppressed", Note: "Below threshold"},
	}
	for _, app := range []string{"Example iOS", "Other"} {
		e := core.ReportEvent("appstore", app, report, "monthly", now, rows)
		ingestSilent(t, p, e)
		ingestSilent(t, p, e)
	}
	ingestSilent(t, p, core.ReportEvent("revenuecat", "com.example.app", "rc_trial_conversion", "project:2026-07-02", now, []core.ReportRow{{
		Day: "2026-07-02", Metric: "trial_conversion", Unit: "%", Status: "measured", Value: 10, Dimensions: map[string]string{"population": "trial starters", "period": "2"},
	}}))
	if _, err := st.RemapProducts(ctx, reportResolver("Example")); err != nil {
		t.Fatal(err)
	}
	view := st.Scoped("Example")
	check := func(status string) {
		t.Helper()
		c, err := view.Coverage(ctx, "2026-07-02", "2026-07-02", report, 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		if !c.More || len(c.Observations) != 1 || c.Observations[0].Metric != "sessions" || c.Observations[0].Value != 0 || c.Observations[0].Status != "measured" {
			t.Fatalf("first page %+v", c.Observations)
		}
		var apple *store.CoverageItem
		for _, m := range c.Reports {
			if m.Product != "Example" {
				t.Fatalf("wrong scope %+v", m)
			}
			if m.Report == report {
				apple = m
			}
		}
		if apple == nil || apple.First != "2026-07-01" || apple.Last != "2026-07-02" || apple.Rows != 2 || apple.Suppressed != 1 || apple.Status != status {
			t.Fatalf("Apple coverage %+v", apple)
		}
		c, err = view.Coverage(ctx, "2026-07-02", "2026-07-02", report, 1, 1)
		if err != nil || c.More || len(c.Observations) != 1 || c.Observations[0].Status != "suppressed" {
			t.Fatalf("second page %+v (%v)", c.Observations, err)
		}
	}
	p.Products = reportResolver("Example")
	for i, status := range []string{"permission", "measured"} {
		ingestSilent(t, p, core.ReportEvent("appstore", "Example iOS", report, "status", now.Add(time.Duration(i+1)*time.Hour), []core.ReportRow{{Metric: "status", Day: core.DayOf(now), Status: status}}))
		check(status)
	}
	c, err := view.Coverage(ctx, "2026-07-02", "2026-07-02", "rc_trial_conversion", 0, 10)
	if err != nil || len(c.Observations) != 1 || c.Observations[0].Dimensions["period"] != "2" || c.Observations[0].Dimensions["population"] != "trial starters" || len(c.Money) != 0 {
		t.Fatalf("cohort details %+v (%v)", c.Observations, err)
	}
}

func TestFailedSnapshotRetriesBeforeAdvancingCursor(t *testing.T) {
	ctx := context.Background()
	p, st, _ := newPipeline(t)
	const day = "2026-07-02"
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	e := core.ReportEvent("googleplay", "app", "play_earnings", "file", now, []core.ReportRow{{Day: day, Metric: "proceeds", Status: "reported", Unit: "money", Currency: "USD", Value: 2}})
	src := &stubSource{events: []core.Event{e}, state: []byte(`{"file":"new"}`)}
	sched := pipeline.NewScheduler(p, st, []core.Source{src}, quietLogger())
	const prev = `{"file":"old"}`
	if err := st.SetSourceState(ctx, src.Name(), []byte(prev)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`CREATE TRIGGER fail_snapshot BEFORE INSERT ON provider_reports BEGIN SELECT RAISE(ABORT,'write failed'); END`); err != nil {
		t.Fatal(err)
	}
	sched.PollOnce(ctx, src)
	if cursor, err := st.GetSourceState(ctx, src.Name()); err != nil || string(cursor) != prev {
		t.Fatalf("failed snapshot advanced the cursor to %s (%v)", cursor, err)
	}
	if _, err := st.DB().Exec("DROP TRIGGER fail_snapshot"); err != nil {
		t.Fatal(err)
	}
	sched.PollOnce(ctx, src)
	if cursor, err := st.GetSourceState(ctx, src.Name()); err != nil || string(cursor) != string(src.state) {
		t.Fatalf("retry failed: %s (%v)", cursor, err)
	}
	ingestSilent(t, p, core.Event{Source: "googleplay", App: "app", Kind: "sale", Day: day, Amount: 3, Currency: "USD", Quantity: 1, DedupeKey: "gross", IsLedger: true, Silent: true})
	series, err := st.DailySeries(ctx, store.SeriesRevenue, day, day)
	if err != nil || series[store.SeriesKey{Source: "googleplay", App: "app"}][day] != 2 {
		t.Fatalf("daily series mixed estimated gross with proceeds: %+v (%v)", series, err)
	}
}
