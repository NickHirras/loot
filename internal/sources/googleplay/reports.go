package googleplay

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

const (
	earnings = "play_earnings"
	country  = "play_country"
	traffic  = "play_traffic"
)

var (
	earningsName    = regexp.MustCompile(`^earnings/earnings_(\d{6})(?:[_-][^/]+)?\.zip$`)
	performanceName = regexp.MustCompile(`^stats/store_performance/store_performance_([^/]+)_(\d{6})_(country|traffic_source)\.csv$`)
	amountPattern   = regexp.MustCompile(`^[+-]?(?:\d+|\d{1,3}(?:,\d{3})+)(?:\.\d+)?$`)
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Report files are replaceable units. Track which packages appeared so a
// correction removing one package can retire that slice of the previous file.
type reportFile struct {
	Hash  string   `json:"hash"`
	Scope string   `json:"scope,omitempty"`
	Apps  []string `json:"apps"`
}

// A malformed replacement must never silently zero an amount or erase the
// last good snapshot. Unlike legacy exports, these use Google's strict CSV
// quoting and a stable number of fields within each individual file.
func reportCSV(raw []byte) (header, [][]string, error) {
	r := csv.NewReader(strings.NewReader(DecodeText(raw)))
	names, err := r.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("missing report header")
	}
	h := header{}
	for i, name := range names {
		key := normalizeHeader(name)
		if h.has(key) {
			return nil, nil, fmt.Errorf("duplicate report column")
		}
		h[key] = i
	}
	rows, err := r.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("invalid report CSV: %w", err)
	}
	return h, rows, nil
}

type earningKey struct{ app, day, currency, kind string }

func parseEarnings(raw []byte, month string) (map[string][]core.ReportRow, error) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	totals := map[earningKey]*big.Rat{}
	var keys []earningKey
	remaining := int64(maxObjectBytes)
	for _, f := range z.File {
		if f.FileInfo().IsDir() || lowerExt(f.Name) != ".csv" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, remaining+1))
		rc.Close()
		remaining -= int64(len(data))
		if err != nil || remaining < 0 {
			return nil, fmt.Errorf("invalid or oversized earnings file")
		}
		h, rows, err := reportCSV(data)
		if err != nil {
			return nil, err
		}
		for _, name := range []string{"transaction date", "transaction type", "merchant currency", "amount (merchant currency)", "package id"} {
			if !h.has(name) {
				return nil, fmt.Errorf("missing %s", name)
			}
		}
		for i, row := range rows {
			day, ok := parseReportDate(h.get(row, "transaction date"))
			kind := h.get(row, "transaction type")
			cur := strings.ToUpper(h.get(row, "merchant currency"))
			amount := h.get(row, "amount (merchant currency)")
			if !ok || kind == "" || !currencyPattern.MatchString(cur) || !amountPattern.MatchString(amount) || len(amount) > 48 {
				return nil, fmt.Errorf("invalid earnings row %d", i+2)
			}
			value, ok := new(big.Rat).SetString(strings.ReplaceAll(amount, ",", ""))
			if !ok {
				return nil, fmt.Errorf("invalid merchant amount at row %d", i+2)
			}
			app := h.get(row, "package id")
			// Account-level chargeback fees have no defensible per-app allocation.
			if app == "" {
				app = "googleplay-unallocated"
			}
			key := earningKey{app, day, cur, kind}
			if totals[key] == nil {
				totals[key] = new(big.Rat)
				keys = append(keys, key)
			}
			// Play signs every line, including reversals of fees and tax. Repeated
			// identical amounts may be separate transactions, so retain them all.
			totals[key].Add(totals[key], value)
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("no earnings lines")
	}
	out := map[string][]core.ReportRow{}
	for _, key := range keys {
		value, _ := totals[key].Float64()
		out[key.app] = append(out[key.app], core.ReportRow{
			Day: key.day, Metric: "proceeds", Currency: key.currency, Unit: "money", Value: value, Status: "reported",
			Dimensions: map[string]string{"type": key.kind, "report_month": month},
			Note:       "Signed merchant amount by Pacific transaction date. Payout not confirmed.",
		})
	}
	return out, nil
}

func parsePerformance(raw []byte, app, month, report string) ([]core.ReportRow, error) {
	h, rows, err := reportCSV(raw)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("no listing rows")
	}
	var out []core.ReportRow
	for i, row := range rows {
		day, ok := parseReportDate(h.get(row, "date"))
		dims := map[string]string{}
		if report == country {
			dims["country"] = h.get(row, "country", "country/region", "country / region")
			ok = ok && dims["country"] != ""
		} else {
			dims["traffic_source"] = h.get(row, "traffic source")
			ok = ok && dims["traffic_source"] != ""
			for _, field := range []string{"search term", "utm source", "utm campaign"} {
				if value := h.get(row, field); value != "" {
					dims[strings.ReplaceAll(field, " ", "_")] = value
				}
			}
		}
		if !ok || strings.ReplaceAll(day[:7], "-", "") != month || h.get(row, "package name") != app {
			return nil, fmt.Errorf("invalid listing dimensions at row %d", i+2)
		}
		note := "Country and traffic describe overlapping visitors. Do not add across breakdowns."
		for _, v := range dims {
			if strings.EqualFold(v, "Other") {
				note += " Other may pool values below Google's reporting threshold."
				break
			}
		}
		for _, metric := range []string{"visitors", "acquisitions", "conversion"} {
			field := "store listing " + metric
			unit := "count"
			if metric == "conversion" {
				field += " rate"
				unit = "fraction"
			}
			if !h.has(field) {
				return nil, fmt.Errorf("missing %s", field)
			}
			cell := h.get(row, field)
			r := core.ReportRow{Day: day, Metric: "listing_" + metric, Unit: unit, Dimensions: dims, Status: "measured", Note: note}
			if cell == "" || cell == "-" || cell == "—" {
				r.Status = "unavailable"
			} else {
				v, err := strconv.ParseFloat(cell, 64)
				if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || (unit == "fraction" && v > 1) || (unit == "count" && v != math.Trunc(v)) {
					return nil, fmt.Errorf("invalid %s at row %d", field, i+2)
				}
				r.Value = v
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// pollReports reads independently replaceable snapshots. Keep supplemental
// earnings files distinct from the base month, including late adjustments to
// a previously imported month that has moved outside the backfill window.
func (s *Source) pollReports(ctx context.Context, st *state, months []string, now time.Time) []core.Event {
	if st.ReportFiles == nil {
		st.ReportFiles = map[string]reportFile{}
	}
	scope := strings.Join(s.Packages, ",")
	var events []core.Event
	issues := map[string]map[string]string{}
	fail := func(report, app string, err error) {
		status := "unavailable"
		if e, ok := err.(*responseError); ok && (e.code == 401 || e.code == 403) {
			status = "permission"
		}
		s.Log.Warn("googleplay: report unavailable", "report", report, "status", status)
		apps := []string{app}
		if app == "" {
			apps = s.Packages
			if len(apps) == 0 {
				for _, file := range st.ReportFiles {
					apps = append(apps, file.Apps...)
				}
				if len(apps) == 0 {
					apps = []string{"googleplay"}
				}
			}
		}
		if issues[report] == nil {
			issues[report] = map[string]string{}
		}
		for _, pkg := range apps {
			issues[report][pkg] = status
		}
	}
	earnedMonths := map[string]bool{}
	for _, month := range s.EarningsMonths {
		earnedMonths[month] = true
	}
	for _, month := range months {
		earnedMonths[month] = true
	}
	// Even a one-month statistics window needs last month's earnings, which
	// Google normally publishes around the fifth.
	pt := now.In(s.location())
	earnedMonths[time.Date(pt.Year(), pt.Month(), 1, 0, 0, 0, 0, pt.Location()).AddDate(0, -1, 0).Format(monthLayout)] = true
	for name := range st.ReportFiles {
		if m := earningsName.FindStringSubmatch(name); m != nil {
			earnedMonths[m[1]] = true
		}
	}
	for _, prefix := range []string{"earnings/", "stats/store_performance/"} {
		objects, err := s.List(ctx, prefix, 0)
		if err != nil {
			if prefix == "earnings/" {
				fail(earnings, "", err)
			} else {
				fail(country, "", err)
				fail(traffic, "", err)
			}
			continue
		}
		for _, obj := range objects {
			var report, app, month string
			if m := earningsName.FindStringSubmatch(obj.Name); m != nil && earnedMonths[m[1]] {
				report, month = earnings, m[1]
			} else if m := performanceName.FindStringSubmatch(obj.Name); m != nil && s.wantPackage(m[1]) && slices.Contains(months, m[2]) {
				report, app, month = traffic, m[1], m[2]
				if m[3] == "country" {
					report = country
				}
			} else {
				continue
			}
			old := st.ReportFiles[obj.Name]
			if obj.MD5Hash != "" && old.Hash == obj.MD5Hash && old.Scope == scope {
				continue
			}
			raw, err := s.Download(ctx, obj.Name)
			if err != nil {
				fail(report, app, err)
				continue
			}
			data := map[string][]core.ReportRow{}
			if report == earnings {
				data, err = parseEarnings(raw, month)
			} else {
				data[app], err = parsePerformance(raw, app, month, report)
			}
			if err != nil {
				fail(report, app, err)
				continue
			}
			next := reportFile{Hash: obj.MD5Hash, Scope: scope}
			for pkg := range data {
				if s.wantPackage(pkg) {
					next.Apps = append(next.Apps, pkg)
				}
			}
			slices.Sort(next.Apps)
			for _, pkg := range next.Apps {
				events = append(events, core.ReportEvent(Name, pkg, report, obj.Name, now, data[pkg]))
			}
			for _, pkg := range old.Apps {
				if !s.wantPackage(pkg) {
					next.Apps = append(next.Apps, pkg)
					continue
				}
				if _, ok := data[pkg]; !ok {
					events = append(events, core.ReportEvent(Name, pkg, report, obj.Name, now, nil))
				}
			}
			st.ReportFiles[obj.Name] = next
		}
	}
	// A successful listing alone doesn't imply coverage. Record diagnostics
	// separately from data, clearing a failure only when its scope recovers.
	for report, apps := range st.ReportIssues {
		for app := range apps {
			if issues[report][app] == "" && (app == "googleplay" || s.wantPackage(app)) {
				events = append(events, core.ReportEvent(Name, app, report, "status", now, []core.ReportRow{{Day: core.DayOf(now), Metric: "status", Status: "measured", Note: "Report check succeeded."}}))
			}
		}
	}
	for report, apps := range issues {
		for app, status := range apps {
			if st.ReportIssues[report][app] == status {
				continue
			}
			note := "Check the Play report format and bucket availability. Previous successful snapshots are retained."
			if status == "permission" {
				note = "Check Play Console access to bulk reports."
				if report == earnings {
					note = "Check Play Console financial data access."
				}
			}
			events = append(events, core.ReportEvent(Name, app, report, "status", now, []core.ReportRow{{Day: core.DayOf(now), Metric: "status", Status: status, Note: note}}))
		}
	}
	st.ReportIssues = issues
	return events
}
