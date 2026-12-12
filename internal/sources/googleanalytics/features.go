package googleanalytics

import (
	"context"
	"strconv"
	"strings"

	"github.com/nickhirras/loot/internal/config"
)

type featureDay struct {
	Active   int            `json:"active"`
	Features map[string]int `json:"features"`
}

// featureUsage uses the same date and platform restrictions for numerator
// and denominator. Rolling 7/28-day audiences cannot stand in for daily users.
func (s *Source) featureUsage(ctx context.Context, prop config.GoogleAnalyticsProperty, start, end string) map[string]*featureDay {
	if len(prop.FeatureEvents) == 0 {
		return nil
	}
	allowed := map[string]bool{}
	var events []string
	for _, name := range prop.FeatureEvents {
		name = strings.TrimSpace(name)
		if name != "" && !allowed[name] && len(name) <= 80 && len(events) < 20 {
			events = append(events, name)
			allowed[name] = true
		}
	}
	if len(events) == 0 {
		return nil
	}
	req := runReportRequest{
		DateRanges:      []dateRange{{StartDate: start, EndDate: end}},
		Dimensions:      []dimension{{Name: "date"}},
		Metrics:         []metric{{Name: "activeUsers"}},
		DimensionFilter: platformFilter(prop.Platforms),
		Limit:           reportLimit,
	}
	totals, err := s.runReport(ctx, prop.PropertyID, req)
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("GA4 daily users unavailable", "error", err)
		}
		return nil
	}
	filter := &filterExpression{Filter: &fieldFilter{FieldName: "eventName", InListFilter: &inListFilter{Values: events, CaseSensitive: true}}}
	if req.DimensionFilter != nil {
		filter = &filterExpression{AndGroup: &expressionList{Expressions: []*filterExpression{req.DimensionFilter, filter}}}
	}
	req.Dimensions = append(req.Dimensions, dimension{Name: "eventName"})
	req.DimensionFilter = filter
	rows, err := s.runReport(ctx, prop.PropertyID, req)
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("GA4 feature usage unavailable", "error", err)
		}
		return nil
	}
	out := map[string]*featureDay{}
	for _, r := range totals.Rows {
		if len(r.DimensionValues) != 1 || len(r.MetricValues) != 1 {
			continue
		}
		day, ok := parseGADate(r.DimensionValues[0].Value)
		n, err := strconv.Atoi(r.MetricValues[0].Value)
		if ok && err == nil && n > 0 {
			out[day] = &featureDay{Active: n, Features: map[string]int{}}
		}
	}
	for _, r := range rows.Rows {
		if len(r.DimensionValues) != 2 || len(r.MetricValues) != 1 {
			continue
		}
		day, ok := parseGADate(r.DimensionValues[0].Value)
		name := r.DimensionValues[1].Value
		n, err := strconv.Atoi(r.MetricValues[0].Value)
		if u := out[day]; ok && u != nil && allowed[name] && err == nil && n >= 0 && n <= u.Active {
			u.Features[name] = n
		}
	}
	return out
}
