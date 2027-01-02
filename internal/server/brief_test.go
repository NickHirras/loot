package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/server"
)

func readBrief(t *testing.T, h *harness, app string) server.Brief {
	t.Helper()
	resp, body := h.get(t, "/api/brief?app="+app)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, body=%v", resp.StatusCode, body)
	}
	for _, key := range []string{"alerts", "warnings", "apps"} {
		if _, ok := body[key].([]any); !ok {
			t.Fatalf("%s should be a list, got %v", key, body[key])
		}
	}
	buf, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(buf), "private_example") {
		t.Fatal("brief leaked raw event details")
	}
	var b server.Brief
	if err := json.Unmarshal(buf, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func briefDay(age int) string {
	return core.DayOf(time.Now().UTC().AddDate(0, 0, -age))
}

func insertBrief(t *testing.T, h *harness, e core.Event) {
	t.Helper()
	e.ID = core.NewID()
	e.DedupeKey = e.ID
	e.ObservedAt = time.Now().UTC()
	e.OccurredAt = e.ObservedAt
	if _, err := h.store.InsertEvent(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

func TestBriefComparisonAndScope(t *testing.T) {
	h := newHarness(t, false)
	if b := readBrief(t, h, ""); b.Total.HasLedger || b.Total.Pace30 != nil || b.Total.Active != nil || b.Social != nil || b.Ads != nil || len(b.Alerts) != 0 {
		t.Fatalf("empty: %+v", b)
	}
	// The second source is two days behind. The portfolio should stop at
	// that source's last complete day while Alpha can use newer reports.
	for age := 0; age <= 58; age++ {
		price := 10.0
		if age <= 30 {
			price = 5
		}
		if age == 0 {
			price = 999
		}
		insertBrief(t, h, core.Event{App: "Alpha", Source: "appstore", Day: briefDay(age), Kind: "sale", IsLedger: true, Quantity: 1, AmountBase: price})
		if age >= 3 {
			insertBrief(t, h, core.Event{App: "Beta", Source: "googleplay", Day: briefDay(age), Kind: "sale", IsLedger: true, Quantity: 1, AmountBase: 23})
			insertBrief(t, h, core.Event{App: "Beta", Source: "googleplay", Day: briefDay(age), Kind: "play_earnings", IsLedger: true, AmountBase: 20})
		}
	}
	for _, e := range []core.Event{
		{App: "Alpha", Source: "appstore", Day: briefDay(3), Kind: "refund", IsLedger: true, Quantity: -1, AmountBase: -1},
		{App: "Alpha", Source: "appstore", Day: briefDay(3), Kind: "sales_day", IsLedger: true, Quantity: 200, AmountBase: 130},
		{App: "Alpha", Source: "revenuecat", Day: briefDay(3), Kind: "renewal", AmountBase: 999},
		{App: "Alpha", Source: "revenuecat", Day: briefDay(3), Kind: "cancellation"},
		{App: "Alpha", Source: "revenuecat", Day: briefDay(3), Kind: "expiration"},
		{App: "Alpha", Source: "revenuecat", Day: briefDay(3), Kind: "purchase", AmountBase: 999},
		{App: "Alpha", Source: "appstore", Day: briefDay(4), Kind: "subscription_snapshot", Quantity: 12},
		{App: "Alpha", Source: "appstore", Day: briefDay(3), Kind: "subscription_snapshot", Quantity: 14},
		{App: "Alpha", Source: "appstore", Day: briefDay(31), Kind: "subscription_snapshot", Quantity: 9},
		{App: "Beta", Source: "googleplay", Day: briefDay(3), Kind: "install", Quantity: 15},
		{App: "Beta", Source: "googleplay", Day: briefDay(3), Kind: "install", Country: "DE", Quantity: 5},
	} {
		insertBrief(t, h, e)
	}
	b := readBrief(t, h, "")
	a := b.Total
	if b.From != briefDay(30) || b.To != briefDay(3) || b.PreviousFrom != briefDay(58) || b.PreviousTo != briefDay(31) {
		t.Fatalf("bad dates: %+v", b)
	}
	if !a.Comparable || a.Revenue != 699 || a.PreviousRevenue != 840 || a.Refunds != 1 || a.Units != 56 || a.Weeks[7] != 174 || a.Weeks[0] != 210 || a.Pace30 == nil || *a.Pace30 != 748.93 {
		t.Fatalf("incorrect totals: %+v", a)
	}
	if a.Active == nil || *a.Active != 14 || a.PreviousActive == nil || *a.PreviousActive != 9 || a.Renewals == nil || *a.Renewals != 1 || a.Expirations == nil || *a.Expirations != 1 || a.Cancellations == nil || *a.Cancellations != 1 || a.NewPurchases == nil || *a.NewPurchases != 1 {
		t.Fatalf("lifecycle: %+v", a)
	}
	if a.Downloads == nil || *a.Downloads != 43 {
		t.Fatalf("download precedence: %+v", a.Downloads)
	}
	if len(b.Alerts) != 1 || b.Alerts[0].App != "Alpha" || !strings.Contains(b.Alerts[0].Evidence, "App Store") {
		t.Fatalf("wrong driver: %+v", b.Alerts)
	}
	scoped := readBrief(t, h, "Alpha")
	if scoped.To != briefDay(1) || scoped.Total.Revenue != 139 || scoped.Total.PreviousRevenue != 270 || len(scoped.Apps) != 1 || len(scoped.Total.Sources) != 1 {
		t.Fatalf("scoped: %+v", scoped)
	}
	if b := readBrief(t, h, "Missing"); b.Total.HasLedger || len(b.Apps) != 0 {
		t.Fatal("unknown scope leaked other apps")
	}
}

func TestBriefCoverageAndPrivacy(t *testing.T) {
	h := newHarness(t, false)
	for _, e := range []core.Event{
		{App: "A", Source: "appstore", Day: briefDay(1), Kind: "sale", IsLedger: true, Quantity: 4, AmountBase: 15},
		{App: "A", Source: "appstore", Day: briefDay(16), Kind: "subscription_snapshot", Quantity: 12},
		{App: "A", Source: "appstore", Day: briefDay(1), Kind: "review", Quantity: 1, Payload: []byte(`{"rating":1,"author":"private_example"}`)},
		funnelAd(t, "A", briefDay(1), "private_example", 25, "USD", 45),
	} {
		insertBrief(t, h, e)
	}
	profile := func(age, n int) {
		p, err := json.Marshal(core.SocialProfile{Account: "private_example", Followers: n})
		if err != nil {
			t.Fatal(err)
		}
		insertBrief(t, h, core.Event{App: "B", Source: "x", Day: briefDay(age), Kind: core.KindSocialProfile, Payload: p})
	}
	profile(1, 125)
	profile(29, 100)
	b := readBrief(t, h, "A")
	if b.Total.RecordedDays != 1 || b.Total.PreviousRecordedDays != 0 || b.Total.Comparable || b.Total.Pace30 != nil || b.Total.Active != nil || len(b.Warnings) == 0 || b.Total.LowReviews != 1 || b.Total.Rating == nil || *b.Total.Rating != 1 {
		t.Fatalf("incomplete ledger: %+v", b)
	}
	if b.Social != nil || b.Ads == nil || b.Ads.Spend == nil || *b.Ads.Spend != 25 || b.Ads.Conversions != nil || len(b.Alerts) != 1 || b.Alerts[0].Tab != "road" {
		t.Fatalf("tracking: %+v", b)
	}
	b = readBrief(t, h, "B")
	if b.Ads != nil || b.Social == nil || b.Social.Comparable || b.Social.NetFollowers != 25 || len(b.Alerts) > 0 {
		t.Fatalf("incomplete audience coverage: %+v", b)
	}
	profile(57, 90)
	b = readBrief(t, h, "B")
	if !b.Social.Comparable || b.Social.PreviousNetFollowers != 10 || len(b.Alerts) != 1 || b.Alerts[0].Tab != "brand" {
		t.Fatalf("complete audience coverage: %+v", b)
	}
}

func TestBriefCurrentOnlyPaceAndRecentAd(t *testing.T) {
	h := newHarness(t, false)
	for age := 1; age <= 28; age++ {
		insertBrief(t, h, core.Event{App: "A", Source: "googleplay", Day: briefDay(age), Kind: "sale", IsLedger: true, Quantity: 2, AmountBase: 15})
		insertBrief(t, h, core.Event{App: "A", Source: "googleplay", Day: briefDay(age), Kind: "play_earnings", IsLedger: true, AmountBase: 12.5})
		ad := funnelAd(t, "A", briefDay(age), "x", 10, "USD", 30)
		d := core.AdDay{AdID: "x", Currency: "USD", Spend: 10, Tracked: true}
		if age > 7 {
			d.Conversions = 1
		}
		ad.Payload, _ = json.Marshal(d)
		insertBrief(t, h, ad)
	}
	b := readBrief(t, h, "")
	if b.Total.Comparable || b.Total.Pace30 == nil || *b.Total.Pace30 != 375 || b.Total.ReportedDays != 28 {
		t.Fatalf("pace needs only four weeks of data: %+v", b.Total)
	}
	if b.Ads == nil || b.Ads.Conversions == nil || *b.Ads.Conversions != 21 || len(b.Alerts) != 1 || !strings.Contains(b.Alerts[0].Evidence, "seven days") {
		t.Fatalf("week-long gap hidden by monthly conversions: %+v", b)
	}
	insertBrief(t, h, core.Event{App: "A", Source: "appstore", Day: briefDay(1), Kind: "sale", IsLedger: true, Quantity: 1, AmountBase: 2})
	b = readBrief(t, h, "")
	if b.Total.ReportedDays != 1 || b.Total.Pace30 != nil {
		t.Fatalf("missing appstore data was masked by googleplay: %+v", b.Total)
	}
}

func TestBriefUsageAndMRR(t *testing.T) {
	h := newHarness(t, false)
	for _, bad := range []string{`"mrr":-1`, `"mrr":45,"currency":"EUR"`, `"mrr":1e25`} {
		resp, _ := h.post(t, "/api/usage", fmt.Sprintf(`{"app":"A","day":"%s",%s}`, briefDay(1), bad))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("accepted %s", bad)
		}
	}
	for age := 1; age <= 56; age++ {
		mrr, retained := 120.50, 3
		if age > 28 {
			mrr, retained = 120, 5
		}
		payload := fmt.Sprintf(`{"app":"A","day":"%s","active":100,"activated":10,"cohort":10,"retained":%d,"mrr":%.2f}`, briefDay(age), retained, mrr)
		resp, data := h.post(t, "/api/usage", payload)
		if resp.StatusCode != http.StatusOK || data["currency"] != "USD" {
			t.Fatalf("save: %d %+v", resp.StatusCode, data)
		}
	}
	b := readBrief(t, h, "A")
	a := b.Total
	if a.MRR == nil || *a.MRR != 120.5 || a.PreviousMRR == nil || *a.PreviousMRR != 120 || a.HasLedger || a.Revenue != 0 {
		t.Fatalf("MRR vs ledger: %+v", a)
	}
	if a.Usage == nil || a.Usage.Activated != 280 || a.Usage.Active != 100 || a.Usage.Retention == nil || *a.Usage.Retention != 30 || a.Usage.PreviousRetention == nil || *a.Usage.PreviousRetention != 50 || len(b.Alerts) != 1 || b.Alerts[0].Tab != "apps" {
		t.Fatalf("retention: %+v %+v", a.Usage, b.Alerts)
	}
	// A correction for this day replaces its old counts and a real zero MRR
	// must win over yesterday's positive snapshot.
	resp, _ := h.post(t, "/api/usage", fmt.Sprintf(`{"app":"A","day":"%s","active":25,"activated":3,"cohort":30,"retained":0,"mrr":0}`, briefDay(1)))
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}
	b = readBrief(t, h, "")
	if b.Total.MRR == nil || *b.Total.MRR != 0 || *b.Total.Usage.Retention != 27 || b.Total.Usage.Active != 25 {
		t.Fatalf("correction: %+v", b.Total)
	}
	b = readBrief(t, h, "B")
	if b.Total.MRR != nil || b.Total.Usage != nil || len(b.Apps) != 0 {
		t.Fatal("usage escaped scope")
	}
}

func TestBriefSnapshotCoverage(t *testing.T) {
	h := newHarness(t, false)
	for _, e := range []core.Event{
		{App: "A", Source: "appstore", Day: briefDay(1), Kind: "subscription_snapshot", Quantity: 7},
		{App: "A", Source: "appstore", Day: briefDay(29), Kind: "subscription_snapshot", Quantity: 12},
		{App: "A", Source: "googleplay", Day: briefDay(1), Kind: "subscription_snapshot", Quantity: 28},
	} {
		insertBrief(t, h, e)
	}
	b := readBrief(t, h, "A")
	if b.Total.Active == nil || *b.Total.Active != 35 || b.Total.PreviousActive != nil || b.Apps[0].PreviousActive != nil {
		t.Fatalf("the apparent subscriber gain is a new feed, not a matched comparison: %+v", b)
	}
}

func TestBriefPriorityCap(t *testing.T) {
	h := newHarness(t, false)
	for _, app := range []string{"A", "B", "C", "D"} {
		for range 3 {
			insertBrief(t, h, core.Event{App: app, Source: "appstore", Day: briefDay(1), Kind: "review", Quantity: 1, Payload: []byte(`{"rating":1,"author":"private_example"}`)})
		}
	}
	insertBrief(t, h, funnelAd(t, "A", briefDay(1), "private_example", 12, "USD", 45))
	b := readBrief(t, h, "")
	if len(b.Alerts) != 3 || b.Alerts[0].Kind != "attention" || b.Alerts[0].Tab != "road" || b.Alerts[1].Tab != "reviews" || b.Alerts[1].Action == "" {
		t.Fatalf("priority order and cap: %+v", b.Alerts)
	}
}

func TestConnectedActivity(t *testing.T) {
	h := newHarness(t, false)
	for _, e := range []core.Event{
		{App: "A", Source: "googleanalytics", Day: briefDay(1), Kind: core.KindAudience, Quantity: 42, Payload: []byte(`{"window_days":7}`)},
		{App: "A", Source: "googleanalytics", Day: briefDay(1), Kind: core.KindAudience, Country: "US", Quantity: 30, Payload: []byte(`{"window_days":7}`)},
		{App: "A", Source: "googleanalytics", Day: briefDay(0), Kind: core.KindAudience, Quantity: 9999},
		{App: "A", Source: "revenuecat", Day: briefDay(2), Kind: core.KindAudience, Quantity: 87, Payload: []byte(`{"window_days":28,"mrr":43.5,"mrr_currency":"USD"}`)},
		{App: "B", Source: "revenuecat", Day: briefDay(1), Kind: core.KindAudience, Quantity: 39, Payload: []byte(`{"mrr":70,"mrr_currency":"EUR"}`)},
		{App: "A", Source: "googleplay", Day: briefDay(17), Kind: core.KindAudience, Quantity: 111},
	} {
		insertBrief(t, h, e)
	}
	b := readBrief(t, h, "A")
	if len(b.Apps) != 1 || len(b.Total.Activity) != 2 || b.Total.Activity[0].Count != 42 || b.Total.Activity[0].WindowDays != 7 || b.Total.Activity[1].Count != 87 || b.Total.MRR == nil || *b.Total.MRR != 43.5 || b.Total.Usage != nil || b.Total.HasLedger {
		t.Fatalf("scoped activity %+v", b)
	}
	if b := readBrief(t, h, "B"); b.Total.MRR != nil {
		t.Fatal("foreign currency MRR included")
	}
}

func TestBriefSeparatesNoChargeUnits(t *testing.T) {
	h := newHarness(t, false)
	for _, e := range []core.Event{
		{App: "A", Source: "appstore", Day: briefDay(1), Kind: "iap", Quantity: 24, IsLedger: true},
		{App: "A", Source: "appstore", Day: briefDay(1), Kind: "download", Quantity: 30, IsLedger: true},
		{App: "A", Source: "appstore", Day: briefDay(1), Kind: "iap", Quantity: 2, AmountBase: 7, IsLedger: true},
		{App: "A", Source: "appstore", Day: briefDay(1), Kind: "refund", Quantity: -1, AmountBase: -7, IsLedger: true},
		{App: "A", Source: "appstore", Day: briefDay(29), Kind: "iap", Quantity: 1, AmountBase: 5, IsLedger: true},
		{App: "B", Source: "appstore", Day: briefDay(1), Kind: "iap", Quantity: 5, AmountBase: 13, IsLedger: true},
	} {
		insertBrief(t, h, e)
	}
	b := readBrief(t, h, "A")
	for _, a := range []server.Business{b.Total, b.Apps[0]} {
		if a.PaidUnits != 2 || a.FreeUnits != 24 || a.PreviousPaidUnits != 1 || a.PreviousFreeUnits != 0 || a.Units != 26 || a.Refunds != 1 || a.Revenue != 0 {
			t.Fatal(a)
		}
	}
	if readBrief(t, h, "").Total.PaidUnits != 7 {
		t.Fatal("missing portfolio units")
	}
}
