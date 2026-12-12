package googleanalytics

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

var metaAdID = regexp.MustCompile(`^[1-9][0-9]{9,23}$`)

// metaReport uses the original acquisition dimensions, not the session
// when the customer returned to buy. Restricting to Android avoids counting
// visitors to an associated marketing site as app installations.
func (s *Source) metaReport(ctx context.Context, property, app string, now time.Time) (core.Event, error) {
	start, end := core.DayOf(now.AddDate(0, 0, -90)), core.DayOf(now.AddDate(0, 0, -1))
	filter := func(field, value string) *filterExpression {
		return &filterExpression{Filter: &fieldFilter{FieldName: field, InListFilter: &inListFilter{Values: []string{value}}}}
	}
	report, err := s.runReport(ctx, property, runReportRequest{
		DateRanges: []dateRange{{StartDate: start, EndDate: end}},
		Dimensions: []dimension{{Name: "firstSessionDate"}, {Name: "firstUserManualAdContent"}},
		Metrics:    []metric{{Name: "newUsers"}, {Name: "firstTimePurchasers"}, {Name: "grossPurchaseRevenue"}},
		DimensionFilter: &filterExpression{AndGroup: &expressionList{Expressions: []*filterExpression{
			platformFilter([]string{"Android"}), filter("firstUserManualSource", "meta"), filter("firstUserManualMedium", "paid"),
		}}},
		Limit: reportLimit,
	})
	if err != nil {
		return core.Event{}, fmt.Errorf("GA4 Meta cohorts: %w", err)
	}
	meta := report.Metadata
	if meta.DataLoss || meta.Thresholded || len(meta.Sampling) > 0 || len(meta.Restrictions.Active) > 0 || report.RowCount != len(report.Rows) || len(meta.Currency) != 3 || meta.TimeZone == "" {
		return core.Event{}, fmt.Errorf("GA4 Meta cohorts for %s: incomplete, restricted or sampled report", property)
	}
	out := core.MetaCohorts{PropertyID: property, From: start, AsOf: end, Currency: meta.Currency, TimeZone: meta.TimeZone, Rows: []core.MetaCohort{}}
	for _, r := range report.Rows {
		if len(r.DimensionValues) != 2 || len(r.MetricValues) != 3 {
			return core.Event{}, fmt.Errorf("GA4 Meta cohorts for %s: malformed report", property)
		}
		day, ok := parseGADate(r.DimensionValues[0].Value)
		id := r.DimensionValues[1].Value
		if !ok || day < start || day > end || !metaAdID.MatchString(id) {
			continue
		}
		n, err1 := strconv.Atoi(r.MetricValues[0].Value)
		p, err2 := strconv.Atoi(r.MetricValues[1].Value)
		g, err3 := strconv.ParseFloat(r.MetricValues[2].Value, 64)
		if err1 != nil || err2 != nil || err3 != nil || n < 0 || p < 0 || g < 0 || math.IsNaN(g) || math.IsInf(g, 0) {
			return core.Event{}, fmt.Errorf("GA4 Meta cohorts for %s: invalid metrics", property)
		}
		out.Rows = append(out.Rows, core.MetaCohort{FirstSession: day, AdID: id, NewUsers: n, FirstPurchasers: p, GrossRevenue: g})
	}
	payload, err := json.Marshal(out)
	if err != nil {
		return core.Event{}, err
	}
	// One revision per poll. The newest complete snapshot supersedes older
	// counts, including a late correction back to the original value.
	return core.Event{ID: core.NewIDAt(now), Source: Name, Kind: core.KindMetaCohorts, App: app, Day: end,
		OccurredAt: now.AddDate(0, 0, -1), ObservedAt: now, Silent: true, Payload: payload,
		DedupeKey: core.FunnelSnapshotKey(Name, core.KindMetaCohorts, property, end, now.Format(time.RFC3339Nano))}, nil
}
