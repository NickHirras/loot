package server

import "testing"

func TestForecastEvidence(t *testing.T) {
	a := Business{Comparable: true, ReportedDays: 28, Weeks: [8]float64{100, 200, 100, 200, 100, 200, 100, 200}}
	ranges := forecastRevenue(a)
	if len(ranges) != 3 || ranges[0].Expected != 642.86 || ranges[1].Expected != 1928.57 || ranges[2].Days != 365 {
		t.Fatalf("forecast %v", ranges)
	}
	for _, v := range ranges {
		if !(v.Low < v.Expected && v.Expected < v.High) {
			t.Fatal(v)
		}
	}
	a.Comparable = false
	if forecastRevenue(a) != nil {
		t.Fatal("incomplete history")
	}
	a.Comparable = true
	for _, weeks := range [][8]float64{{}, {0, 0, 500}, {1, 1, 1, 1, 1, 1, 1, 1}} {
		a.Weeks = weeks
		if forecastRevenue(a) != nil {
			t.Fatal("unsupported forecast", weeks)
		}
	}
}

func TestReportChecksIdentifyGaps(t *testing.T) {
	n := 8
	b := Brief{To: "2026-05-28", Total: Business{RecordedDays: 20}, Apps: []Business{{App: "Journal", HasLedger: true, ReportedDays: 19, Downloads: &n, Active: &n}}, Social: &BriefSocial{}, Ads: &BriefAds{Untracked: 3, AsOf: "2026-05-28"}}
	b.checkCoverage()
	tabs := map[string]int{}
	for _, issue := range b.Diagnostics {
		if issue.Action == "" || issue.Evidence == "" {
			t.Fatal(issue)
		}
		tabs[issue.Tab]++
	}
	if tabs["road"] != 2 || tabs["apps"] != 1 || tabs["vault"] != 2 || tabs["brand"] != 1 {
		t.Fatal(b.Diagnostics)
	}
}
