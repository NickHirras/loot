package revenuecat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// Synthetic, using the realtime ChartData and ChartSeries OpenAPI schemas.
const retentionFixture = `{
  "object":"chart_data","resolution":"month","yaxis":"%",
  "periods":[{"display_name":"New paying subscriptions","unit":"#"},
             {"display_name":"Month 0","unit":"%","scale":"relative"},
             {"display_name":"Month 1","unit":"%","scale":"relative"}],
  "values":[{"cohort":1704067200,"period":0,"value":40},
            {"cohort":1704067200,"period":1,"value":95},
            {"cohort":1704067200,"period":2,"value":0,"incomplete":true}]
}`

const conversionFixture = `{
  "object":"chart_data","resolution":"day","yaxis":"%",
  "measures":[{"display_name":"New customers","unit":"#"},
              {"display_name":"Conversion","unit":"%","timeframe":"7 days"}],
  "user_selectors":{"conversion_timeframe":"7_days"},
  "values":[[1704067200,35,20],[1704153600,0,null]]
}`

func TestChartSeries(t *testing.T) {
	var c chartData
	if err := json.Unmarshal([]byte(conversionFixture), &c); err != nil {
		t.Fatal(err)
	}
	rows, ok := c.rows("proj", "initial_conversion", "new customers")
	if !ok || len(rows) != 3 || rows[0].Unit != "#" || rows[0].Value != 35 ||
		rows[1].Dimensions["selector_conversion_timeframe"] != "7_days" ||
		rows[1].Dimensions["timeframe"] != "7 days" || rows[1].Value != 20 ||
		rows[2].Value != 0 || rows[2].Day != "2024-01-02" {
		t.Fatalf("conversion rows: %+v", rows)
	}
	c = chartData{}
	if err := json.Unmarshal([]byte(retentionFixture), &c); err != nil {
		t.Fatal(err)
	}
	rows, ok = c.rows("proj", "subscription_retention", "paying subscriptions")
	if !ok || len(rows) != 3 || rows[0].Unit != "#" || rows[0].Value != 40 ||
		rows[1].Dimensions["series"] != "Month 0" || rows[1].Dimensions["scale"] != "relative" ||
		rows[2].Status != "pending" || rows[2].Value != 0 {
		t.Fatalf("retention rows: %+v", rows)
	}
	c.Periods = c.Periods[:1]
	if _, ok := c.rows("proj", "subscription_retention", "paying subscriptions"); ok {
		t.Fatal("accepted unknown period")
	}
}

func TestChartsPolling(t *testing.T) {
	const noTracking = `{"object":"chart_data","resolution":"day","measures":[{"display_name":"Eligible customers"},{"display_name":"Paywall encounters"}],"values":[[1704067200,200,0]]}`
	const tracked = `{"object":"chart_data","resolution":"day","measures":[{"display_name":"Impressions"},{"display_name":"Conversion","unit":"%"}],"values":[[1704067200,40,0]]}`
	const ltv = `{"object":"chart_data","resolution":"day","yaxis_currency":"EUR","measures":[{"display_name":"Realized LTV","scale":"30 days","unit":"$"}],"values":[{"cohort":1704067200,"measure":0,"value":1.24}]}`
	const overview = `{"metrics":[{"id":"active_users","value":9}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer sk_test" {
			t.Error("expected authenticated GET")
		}
		path := strings.TrimPrefix(r.URL.Path, "/v2/projects/proj/")
		switch path {
		case "metrics/overview":
			_, _ = w.Write([]byte(overview))
			return
		case "charts/customers_new/options":
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Query().Get("realtime") != "true" || r.URL.Query().Get("end_date") != "2024-01-03" || r.URL.Query().Get("start_date") == "" {
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
		switch path {
		case "charts/subscription_retention":
			_, _ = w.Write([]byte(retentionFixture))
		case "charts/conversion_to_paying", "charts/initial_conversion":
			_, _ = w.Write([]byte(conversionFixture))
		case "charts/ltv_per_customer", "charts/ltv_per_paying_customer":
			_, _ = w.Write([]byte(ltv))
		case "charts/paywall_encounter":
			_, _ = w.Write([]byte(noTracking))
		case "charts/paywall_conversion":
			_, _ = w.Write([]byte(tracked))
		case "charts/customers_new":
			http.Error(w, "do not persist", http.StatusForbidden)
		case "charts/trial_conversion":
			w.WriteHeader(http.StatusNotFound)
		case "charts/churn":
			_, _ = w.Write([]byte("invalid"))
		default:
			t.Errorf("unexpected request %s", path)
		}
	}))
	defer srv.Close()
	s := New("whsec", nil)
	s.BaseURL, s.APIKey = srv.URL, "sk_test"
	s.Projects = []Project{{ID: "proj", App: "Sample"}}
	s.Now = func() time.Time { return time.Date(2024, 1, 3, 12, 0, 0, 0, time.UTC) }
	if err := s.Check(context.Background()); !core.IsWarning(err) || !strings.Contains(err.Error(), "charts_metrics:charts:read") {
		t.Fatalf("check without charts permission: %v", err)
	}
	seen := map[string]string{}
	for i := 0; i < 2; i++ {
		events, _, err := s.Poll(context.Background(), nil)
		if err != nil || len(events) != 21 || events[0].Kind != core.KindAudience {
			t.Fatalf("poll: %d events, %v", len(events), err)
		}
		for _, e := range events[1:] {
			if e.IsLedger || !e.Silent || e.Kind != "report_snapshot" || strings.Contains(string(e.Payload), "do not persist") {
				t.Fatalf("unexpected event: %+v", e)
			}
			if i == 1 && seen[e.DedupeKey] != string(e.Payload) {
				t.Errorf("unstable partition %s", e.DedupeKey)
			}
			seen[e.DedupeKey] = string(e.Payload)
			var snap core.ReportSnapshot
			if err := json.Unmarshal(e.Payload, &snap); err != nil {
				t.Fatal(err)
			}
			row := snap.Rows[0]
			if snap.Key == "status" {
				want := "measured"
				switch snap.Report {
				case "rc_customers_new":
					want = "permission"
				case "rc_trial_conversion", "rc_churn", "rc_paywall_encounter":
					want = "unavailable"
				}
				if row.Status != want {
					t.Errorf("%s status = %s, want %s", snap.Report, row.Status, want)
				}
			} else if strings.HasPrefix(snap.Report, "rc_ltv_") && (row.Currency != "EUR" || row.Dimensions["scale"] != "30 days") {
				t.Fatalf("LTV lost context: %+v", row)
			}
		}
	}
	if len(seen) != 20 {
		t.Fatalf("unexpected partition count %d", len(seen))
	}
}

func TestChartsIndependentOfOverviewAndRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/projects/proj/metrics/overview":
			w.WriteHeader(http.StatusForbidden)
		case "/v2/projects/proj/charts/customers_new":
			_, _ = w.Write([]byte(`{"object":"chart_data","resolution":"day","yaxis":"#","values":[[1704067200,10]]}`))
		case "/v2/projects/proj/charts/conversion_to_paying":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			t.Error("continued after 429")
		}
	}))
	defer srv.Close()
	s := New("whsec", nil)
	s.BaseURL, s.APIKey = srv.URL, "sk_test"
	s.Projects = []Project{{ID: "proj", App: "Sample"}}
	events, _, err := s.Poll(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "charts_metrics:overview:read") {
		t.Fatalf("missing overview error: %v", err)
	}
	if len(events) != len(charts)+2 {
		t.Fatalf("got %d events", len(events))
	}
	for _, event := range events {
		var snap core.ReportSnapshot
		if err := json.Unmarshal(event.Payload, &snap); err != nil {
			t.Fatal(err)
		}
		want := "pending"
		switch snap.Report {
		case "rc_overview":
			want = "permission"
		case "rc_customers_new":
			want = "measured"
		}
		if snap.Rows[0].Status != want {
			t.Errorf("%s: wanted %s, got %+v", snap.Report, want, snap.Rows[0])
		}
	}
}
