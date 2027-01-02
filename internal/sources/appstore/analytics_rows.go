package appstore

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// Standard reports cover more users. Detailed reports overlap those counts,
// so take only the campaign breakdown from them, under separate metric names.
type analyticsReport struct {
	family   string
	detailed bool
}

func analyticsType(name string) (analyticsReport, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	detailed := strings.HasSuffix(name, " detailed")
	name = strings.TrimSuffix(strings.TrimSuffix(name, " detailed"), " standard")
	family := map[string]string{
		"app store discovery and engagement":    "discovery",
		"app store downloads":                   "downloads",
		"app store purchases":                   "purchases",
		"app sessions":                          "sessions",
		"app store installations and deletions": "installs",
		"app installations and deletions":       "installs",
	}[name]
	if detailed && family != "" {
		family = "campaign_" + family
	}
	return analyticsReport{family, detailed}, family != ""
}

// Collapse device, OS and version only for additive measures. Per-slice
// unique devices, unique counts and paying users can't be summed safely.
type analyticsSlice struct {
	day, metric, source, campaign, kind, status string
}

type analyticsCounts map[analyticsSlice]int64

var errBadAnalytics = errors.New("invalid Apple analytics data")

func (r analyticsReport) addSegment(data []byte, appID string, counts analyticsCounts) error {
	t, err := parseTSV(data)
	if err != nil {
		return errBadAnalytics
	}
	family := strings.TrimPrefix(r.family, "campaign_")
	column := "Counts"
	switch family {
	case "sessions":
		column = "Sessions"
	case "purchases":
		column = "Purchases"
	}
	required := []string{"Date", "App Apple Identifier", column}
	switch family {
	case "discovery":
		required = append(required, "Event", "Page Type")
	case "installs":
		required = append(required, "Event")
	case "downloads":
		required = append(required, "Download Type")
	}
	for _, col := range required {
		if _, ok := t.columns[normalizeColumn(col)]; !ok {
			return errBadAnalytics
		}
	}
	for _, row := range t.rows {
		if len(row) != len(t.header) || t.get(row, "App Apple Identifier") != appID {
			return errBadAnalytics
		}
		k := analyticsSlice{day: t.get(row, "Date"), metric: family, source: t.get(row, "Source Type"), status: "measured"}
		if _, err := time.Parse(core.DayLayout, k.day); err != nil {
			return errBadAnalytics
		}
		// An updated partition may now contain only taps, updates or
		// untagged downloads. Remember that day so it can clear old rows.
		counts[analyticsSlice{day: k.day}] = 0
		if r.detailed {
			k.campaign = t.get(row, "Campaign")
			if k.campaign == "" || k.campaign == "-" {
				continue
			}
		}
		switch family {
		case "discovery":
			switch strings.ToLower(t.get(row, "Event")) {
			case "impression":
				k.metric = "impressions"
			case "page view":
				if !strings.EqualFold(t.get(row, "Page Type"), "Product page") {
					continue
				}
				k.metric = "product_page_views"
			default:
				continue
			}
		case "installs":
			switch strings.ToLower(t.get(row, "Event")) {
			case "install":
				k.metric = "installations"
			case "delete":
				k.metric = "deletions"
			default:
				continue
			}
		case "downloads":
			k.kind = strings.ToLower(t.get(row, "Download Type"))
			if k.kind != "first-time download" && k.kind != "redownload" {
				continue
			}
		case "purchases":
			k.kind = strings.ToLower(t.get(row, "Purchase Type"))
		}
		if r.detailed {
			k.metric = "campaign_" + k.metric
			k.status = "estimated"
		}
		raw := t.get(row, column)
		if raw == "" || raw == "-" || raw == "—" || strings.EqualFold(raw, "suppressed") {
			k.status = "suppressed"
			counts[k] = 0
			continue
		}
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return errBadAnalytics
		}
		counts[k] += n
	}
	return nil
}

func (counts analyticsCounts) byDay(processed string) map[string][]core.ReportRow {
	days := map[string][]core.ReportRow{}
	for k, n := range counts {
		if k.metric == "" {
			if _, ok := days[k.day]; !ok {
				days[k.day] = []core.ReportRow{}
			}
			continue
		}
		dims := map[string]string{"processing_date": processed}
		if k.source != "" {
			dims["source_type"] = k.source
		}
		if k.kind != "" {
			dims["type"] = k.kind
		}
		metric := strings.TrimPrefix(k.metric, "campaign_")
		delay := 2
		note := ""
		switch metric {
		case "impressions", "product_page_views":
			delay = 3
		case "sessions", "installations", "deletions":
			delay = 5
			note = "Analytics sharing opt-ins only. "
		}
		if k.campaign != "" {
			dims["campaign"] = k.campaign
			note += "Detailed subset with privacy thresholds and added noise. Do not add to Standard. "
		}
		if k.day > addDays(processed, -delay) {
			dims["provisional"] = "true"
			note += "Provisional. "
		}
		if k.status == "suppressed" {
			note += "Missing count excluded. "
		}
		days[k.day] = append(days[k.day], core.ReportRow{
			Day: k.day, Metric: k.metric, Value: float64(n), Unit: "count", Status: k.status, Dimensions: dims, Note: strings.TrimSpace(note),
		})
	}
	for _, rows := range days {
		slices.SortFunc(rows, func(a, b core.ReportRow) int {
			return cmp.Or(cmp.Compare(a.Metric, b.Metric), cmp.Compare(a.Dimensions["source_type"], b.Dimensions["source_type"]), cmp.Compare(a.Dimensions["campaign"], b.Dimensions["campaign"]), cmp.Compare(a.Dimensions["type"], b.Dimensions["type"]), cmp.Compare(a.Status, b.Status))
		})
	}
	return days
}
