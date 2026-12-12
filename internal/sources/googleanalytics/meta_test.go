package googleanalytics

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/core"
)

func TestMetaCohorts(t *testing.T) {
	const data = `{"metadata":{"currencyCode":"USD","timeZone":"America/Chicago"},"rowCount":3,"rows":[
 {"dimensionValues":[{"value":"20261201"},{"value":"123456789012345678"}],"metricValues":[{"value":"4"},{"value":"1"},{"value":"0"}]},
 {"dimensionValues":[{"value":"20261201"},{"value":"(not set)"}],"metricValues":[{"value":"25"},{"value":"7"},{"value":"77"}]},
 {"dimensionValues":[{"value":"20250801"},{"value":"123456789012345678"}],"metricValues":[{"value":"10"},{"value":"1"},{"value":"10"}]}
 ]}`
	for _, tc := range []struct {
		name, report string
	}{
		{"ok", data},
		{"thresholded", strings.Replace(data, `"metadata":{`, `"metadata":{"subjectToThresholding":true,`, 1)},
		{"truncated", strings.Replace(data, `"rowCount":3`, `"rowCount":4`, 1)},
		{"bad count", strings.Replace(data, `"value":"4"`, `"value":"-1"`, 1)},
		{"restricted", strings.Replace(data, `"metadata":{`, `"metadata":{"schemaRestrictionResponse":{"activeMetricRestrictions":[{}]},`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req runReportRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if len(req.Dimensions) != 2 || req.Dimensions[0].Name != "firstSessionDate" || req.Dimensions[1].Name != "firstUserManualAdContent" || req.DateRanges[0].StartDate != "2026-09-13" || req.DateRanges[0].EndDate != "2026-12-11" || len(req.Metrics) != 3 || req.Metrics[1].Name != "firstTimePurchasers" {
					t.Errorf("unexpected request: %+v", req)
					return
				}
				want := map[string]string{"platform": "Android", "firstUserManualSource": "meta", "firstUserManualMedium": "paid"}
				for _, expr := range req.DimensionFilter.AndGroup.Expressions {
					f := expr.Filter
					if len(f.InListFilter.Values) != 1 || want[f.FieldName] != f.InListFilter.Values[0] {
						t.Errorf("unexpected filter: %+v", f)
					}
					delete(want, f.FieldName)
				}
				if len(want) != 0 {
					t.Errorf("missing restrictions: %v", want)
				}
				fmt.Fprint(w, tc.report)
			}))
			defer srv.Close()
			s := &Source{Properties: []config.GoogleAnalyticsProperty{
				{PropertyID: "123", App: "App", MetaAttribution: true},
				{PropertyID: "124", App: "iOS only", MetaAttribution: true, Platforms: []string{"iOS"}},
				{PropertyID: "125", App: "Other"},
			}, BaseURL: srv.URL, Client: srv.Client(), Now: func() time.Time { return time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC) }}
			events, _, err := s.Poll(t.Context(), []byte(`{"cursor":{"123":"2026-12-11","124":"2026-12-11","125":"2026-12-11"}}`))
			if tc.name != "ok" {
				if err == nil || len(events) != 0 {
					t.Fatalf("accepted bad data: %v %v", events, err)
				}
				return
			}
			if err != nil || len(events) != 1 {
				t.Fatalf("expected one refreshed report: %v %v", events, err)
			}
			ev := events[0]
			if ev.IsLedger || !ev.Silent || ev.Amount != 0 || ev.Quantity != 0 || ev.App != "App" || ev.Kind != core.KindMetaCohorts {
				t.Fatalf("unsafe event: %+v", ev)
			}
			var report core.MetaCohorts
			if err := json.Unmarshal(ev.Payload, &report); err != nil {
				t.Fatal(err)
			}
			if report.TimeZone != "America/Chicago" || report.Currency != "USD" || len(report.Rows) != 1 || report.Rows[0] != (core.MetaCohort{AdID: "123456789012345678", FirstSession: "2026-12-01", NewUsers: 4, FirstPurchasers: 1, GrossRevenue: 0}) {
				t.Fatalf("unexpected rows: %+v", report)
			}
		})
	}
}
