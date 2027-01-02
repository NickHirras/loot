package revenuecat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// These are project-level Charts, independent of overview access. Keep the
// provider's multiple series together, including counts alongside percentages.
type chartSpec struct {
	name, population string
}

var charts = []chartSpec{
	{"customers_new", "new customers by customer cohort date"},
	{"conversion_to_paying", "new customer cohorts, distinct from payment-day first_payers"},
	{"initial_conversion", "new customer cohorts by conversion window"},
	{"trial_conversion", "new customer cohorts through trial and paid conversion"},
	{"subscription_retention", "paying subscription cohorts, distinct from app retention"},
	{"churn", "subscriptions active at period start"},
	{"ltv_per_customer", "new customer cohorts"},
	{"ltv_per_paying_customer", "paying customer cohorts"},
	{"paywall_encounter", "eligible new customers with paywall tracking"},
	{"paywall_conversion", "tracked paywall impressions by first impression date"},
}

type chartSeries struct {
	Label     string `json:"display_name"`
	Unit      string `json:"unit"`
	Scale     string `json:"scale"`
	Timeframe string `json:"timeframe"`
}

type chartData struct {
	Object     string            `json:"object"`
	Resolution string            `json:"resolution"`
	Currency   string            `json:"yaxis_currency"`
	Unit       string            `json:"yaxis"`
	Selectors  map[string]string `json:"user_selectors"`
	Measures   []chartSeries     `json:"measures"`
	Periods    []chartSeries     `json:"periods"`
	Segments   []chartSeries     `json:"segments"`
	Values     []json.RawMessage `json:"values"`
}

type chartPoint struct {
	Cohort     int64    `json:"cohort"`
	Period     *int     `json:"period"`
	Measure    *int     `json:"measure"`
	Value      *float64 `json:"value"`
	Incomplete bool     `json:"incomplete"`
	Scale      string   `json:"scale"`
}

// See https://www.revenuecat.com/docs/api-v2/charts-and-metrics . Never
// interpret the cohort-size column (period zero) as retention at age zero.
func (c chartData) rows(project, chart, population string) ([]core.ReportRow, bool) {
	if c.Object != "chart_data" || c.Resolution == "" || c.Values == nil {
		return nil, false
	}
	var rows []core.ReportRow
	series := c.Measures
	if len(series) == 0 {
		series = c.Segments
	}
	add := func(p chartPoint, columns []chartSeries, idx int) bool {
		if p.Cohort < 1 || p.Cohort > 253402300799 || idx < 0 {
			return false
		}
		if p.Value == nil {
			return true // a missing cell isn't a measured zero
		}
		d := map[string]string{"project": project, "resolution": c.Resolution, "population": population}
		for k, v := range c.Selectors {
			d["selector_"+k] = v
		}
		unit := c.Unit
		if idx < len(columns) {
			col := columns[idx]
			d["series"] = col.Label
			if col.Unit != "" {
				unit = col.Unit
			}
			if col.Scale != "" {
				d["scale"] = col.Scale
			}
			if col.Timeframe != "" {
				d["timeframe"] = col.Timeframe
			}
		} else if idx != 0 || p.Period != nil {
			return false
		}
		if p.Scale != "" {
			d["scale"] = p.Scale
		}
		if p.Period != nil {
			d["period"] = strconv.Itoa(idx)
		} else {
			d["measure"] = strconv.Itoa(idx)
		}
		row := core.ReportRow{
			Day: core.DayOf(time.Unix(p.Cohort, 0)), Metric: chart,
			Unit: unit, Value: *p.Value, Dimensions: d, Status: "measured",
		}
		if unit == "$" || (c.Currency != "" && unit == c.Currency) {
			row.Currency = c.Currency
		}
		if p.Incomplete {
			row.Status = "pending"
			row.Note = "RevenueCat marked this period incomplete."
		}
		rows = append(rows, row)
		return true
	}

	for _, raw := range c.Values {
		var p chartPoint
		if len(raw) > 0 && raw[0] == '[' {
			// Unsegmented standard chart: [timestamp, measure0, ...].
			var cells []json.RawMessage
			if json.Unmarshal(raw, &cells) != nil || len(cells) < 2 || json.Unmarshal(cells[0], &p.Cohort) != nil || len(c.Periods) > 0 {
				return nil, false
			}
			for i, cell := range cells[1:] {
				if json.Unmarshal(cell, &p.Value) != nil || !add(p, series, i) {
					return nil, false
				}
			}
			continue
		}
		if json.Unmarshal(raw, &p) != nil {
			return nil, false
		}
		if p.Period != nil {
			if !add(p, c.Periods, *p.Period) {
				return nil, false
			}
			continue
		}
		idx := 0
		if p.Measure != nil {
			idx = *p.Measure
		} else if len(series) > 1 || len(c.Periods) > 0 {
			return nil, false
		}
		if !add(p, series, idx) {
			return nil, false
		}
	}
	return rows, true
}

const chartPermission = "Check charts_metrics:charts:read separately from overview access."

func (s *Source) getChart(ctx context.Context, project, path string) ([]byte, int) {
	endpoint := s.baseURL() + "/v2/projects/" + url.PathEscape(project) + "/charts/" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(s.APIKey))
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	const limit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return nil, 0
	}
	return body, http.StatusOK
}

func (s *Source) checkCharts(ctx context.Context) error {
	for _, p := range s.Projects {
		if _, code := s.getChart(ctx, strings.TrimSpace(p.ID), "customers_new/options"); code != http.StatusOK {
			return core.Warning{Msg: fmt.Sprintf("RevenueCat project %s chart options unavailable (HTTP %d). %s", p.ID, code, chartPermission)}
		}
	}
	return nil
}

func chartStatus(code int) (string, string) {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "permission", chartPermission
	case http.StatusTooManyRequests:
		return "pending", "RevenueCat rate limit reached. Retrying next poll."
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return "unavailable", "Check chart support for this project in RevenueCat Charts v3."
	default:
		return "pending", "Could not fetch this chart. Retrying next poll."
	}
}

// All-zero custom paywall series can be uninstrumented. A positive count of
// eligible customers alone does not establish that a paywall was ever tracked.
func hasExposure(rows []core.ReportRow) bool {
	for _, row := range rows {
		label := strings.ToLower(row.Dimensions["series"])
		if row.Value > 0 && (strings.Contains(label, "impression") || strings.Contains(label, "encounter") || strings.Contains(label, "viewed")) {
			return true
		}
	}
	return false
}

func (spec chartSpec) snapshots(project, app string, now time.Time, code int, body []byte) []core.Event {
	var events []core.Event
	report := "rc_" + spec.name
	finish := func(status, note string) []core.Event {
		return append(events, core.ReportEvent(Name, app, report, "status", now, []core.ReportRow{{
			Day: core.DayOf(now), Metric: "availability", Status: status, Note: note, Dimensions: map[string]string{"project": project},
		}}))
	}
	if code != http.StatusOK {
		return finish(chartStatus(code))
	}
	var data chartData
	if json.Unmarshal(body, &data) != nil {
		return finish("unavailable", "Could not decode the RevenueCat chart.")
	}
	rows, ok := data.rows(project, spec.name, spec.population)
	if !ok {
		return finish("unavailable", "Unrecognized RevenueCat series format.")
	}
	if strings.HasPrefix(spec.name, "paywall_") && !hasExposure(rows) {
		return finish("unavailable", "No tracked exposure confirmed. Custom paywalls require impression tracking.")
	}
	if len(rows) == 0 {
		return finish("unavailable", "RevenueCat returned no observations in this window.")
	}

	// Refresh a whole cohort together as later conversions mature.
	// Preserve cohorts outside the rolling window.
	byDay := make(map[string][]core.ReportRow)
	var days []string
	complete := false
	for _, row := range rows {
		complete = complete || row.Status == "measured"
		if byDay[row.Day] == nil {
			days = append(days, row.Day)
		}
		byDay[row.Day] = append(byDay[row.Day], row)
	}
	sort.Strings(days)
	for _, day := range days {
		events = append(events, core.ReportEvent(Name, app, report, project+":"+day, now, byDay[day]))
	}
	if !complete {
		return finish("pending", "All returned periods are still incomplete.")
	}
	return finish("measured", "")
}

func (s *Source) pollCharts(ctx context.Context, now time.Time) []core.Event {
	var events []core.Event
	today := core.DayOf(now)
	// Charts and overview share 25 requests/minute per key. Reserve the
	// overview requests already made and pause between batches of charts.
	remaining := 25 - len(s.Projects)
	limited := false
	for _, proj := range s.Projects {
		project, app := strings.TrimSpace(proj.ID), strings.TrimSpace(proj.App)
		if project == "" || app == "" {
			continue
		}
		for _, chart := range charts {
			if ctx.Err() != nil {
				return events
			}
			start := now.AddDate(0, 0, -89)
			if chart.name == "subscription_retention" {
				start = time.Date(now.Year()-1, now.Month(), 1, 0, 0, 0, 0, time.UTC)
			}
			query := url.Values{
				"start_date": {core.DayOf(start)}, "end_date": {today}, "realtime": {"true"},
			}
			code := http.StatusTooManyRequests
			var body []byte
			if !limited {
				if remaining <= 0 {
					select {
					case <-ctx.Done():
						return events
					case <-time.After(time.Minute):
						remaining = 25
					}
				}
				remaining--
				body, code = s.getChart(ctx, project, chart.name+"?"+query.Encode())
				limited = code == http.StatusTooManyRequests
			}
			events = append(events, chart.snapshots(project, app, now, code, body)...)
		}
	}
	return events
}
