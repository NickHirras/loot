package googleanalytics

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/config"
)

func TestFeatureEvents(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("unavailable=", fail), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req runReportRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					http.Error(w, "bad", 400)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if req.Metrics[0].Name == "activeUsers" {
					if len(req.Dimensions) == 1 {
						if req.DimensionFilter.Filter.FieldName != "platform" {
							t.Error("lost platform restriction")
						}
						fmt.Fprint(w, `{"rows":[{"dimensionValues":[{"value":"20260210"}],"metricValues":[{"value":"23"}]}]}`)
						return
					}
					filters := req.DimensionFilter.AndGroup.Expressions
					if len(filters) != 2 || filters[0].Filter.FieldName != "platform" || filters[1].Filter.FieldName != "eventName" || !filters[1].Filter.InListFilter.CaseSensitive {
						t.Error("incorrect feature filters")
					}
					if fail {
						http.Error(w, "unavailable", 503)
						return
					}
					fmt.Fprint(w, `{"rows":[
 {"dimensionValues":[{"value":"20260210"},{"value":"share"}],"metricValues":[{"value":"21"}]},
 {"dimensionValues":[{"value":"20260210"},{"value":"other"}],"metricValues":[{"value":"4"}]},
 {"dimensionValues":[{"value":"20260210"},{"value":"save"}],"metricValues":[{"value":"24"}]}
 ]}`)
					return
				}
				if len(req.Dimensions) == 1 {
					fmt.Fprint(w, `{"rows":[{"dimensionValues":[{"value":"20260210"}],"metricValues":[{"value":"455"}]}]}`)
					return
				}
				fmt.Fprint(w, `{"rows":[{"dimensionValues":[{"value":"20260210"},{"value":"US"}],"metricValues":[{"value":"110"}]}]}`)
			}))
			defer srv.Close()
			s := &Source{Properties: []config.GoogleAnalyticsProperty{{PropertyID: "123", App: "A", Platforms: []string{"Android"}, FeatureEvents: []string{"share", "save"}}}, BaseURL: srv.URL, Client: srv.Client(), Now: func() time.Time { return time.Date(2026, 2, 11, 0, 0, 0, 0, time.UTC) }}
			events, _, err := s.Poll(t.Context(), nil)
			if err != nil || len(events) != 2 || events[0].Quantity != 455 {
				t.Fatalf("original audience lost %v %v", events, err)
			}
			for _, e := range events {
				var v struct {
					Usage *featureDay `json:"feature_usage"`
				}
				if err := json.Unmarshal(e.Payload, &v); err != nil {
					t.Fatal(err)
				}
				if e.Country != "" || fail {
					if v.Usage != nil {
						t.Fatal("unexpected coverage")
					}
					continue
				}
				if v.Usage == nil || v.Usage.Active != 23 || len(v.Usage.Features) != 1 || v.Usage.Features["share"] != 21 {
					t.Fatalf("wrong feature reading: %+v", v.Usage)
				}
			}
		})
	}
}
