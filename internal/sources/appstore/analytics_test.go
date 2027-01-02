package appstore

import (
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

func TestAnalyticsMeasures(t *testing.T) {
	body, err := os.ReadFile("testdata/analytics_discovery.tsv")
	if err != nil {
		t.Fatal(err)
	}
	report, _ := analyticsType("App Store Discovery and Engagement Standard")
	counts := analyticsCounts{}
	if err := report.addSegment(body, "123", counts); err != nil {
		t.Fatal(err)
	}
	days := counts.byDay("2026-08-18")
	rows := days["2026-08-15"]
	if len(rows) != 2 || rows[0].Metric != "impressions" || rows[0].Value != 33 || rows[1].Metric != "product_page_views" || rows[1].Value != 12 || rows[1].Note != "" {
		t.Fatalf("discovery: %+v", rows)
	}
	if got := days["2026-08-16"]; len(got) != 1 || got[0].Status != "suppressed" || !strings.Contains(got[0].Note, "Provisional") {
		t.Fatalf("suppression: %+v", got)
	}
	for _, test := range []struct {
		name, header, data, metric, note string
		n                                float64
	}{
		{"App Sessions Standard", "Sessions\tUnique Devices", "14\t8", "sessions", "opt-ins", 14},
		{"App Store Installations and Deletions Standard", "Counts\tEvent", "2\tInstall", "installations", "opt-ins", 2},
		{"App Store Installations and Deletions Standard", "Counts\tEvent", "3\tDelete", "deletions", "opt-ins", 3},
		{"App Store Purchases Standard", "Purchases\tPurchase Type", "-1\tApp purchase", "purchases", "", -1},
		{"App Store Downloads Detailed", "Counts\tDownload Type\tCampaign", "4\tFirst-time Download\tlaunch", "campaign_downloads", "thresholds", 4},
		{"App Store Downloads Standard", "Counts\tDownload Type", "9\tRedownload", "downloads", "", 9},
		{"App Store Downloads Standard", "Counts\tDownload Type", "100\tAuto-update", "", "", 0},
	} {
		r, _ := analyticsType(test.name)
		counts := analyticsCounts{}
		raw := "App Apple Identifier\tDate\t" + test.header + "\n123\t2026-08-15\t" + test.data
		if err := r.addSegment([]byte(raw), "123", counts); err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		rows := counts.byDay("2026-08-21")["2026-08-15"]
		if test.metric == "" && len(rows) == 0 {
			continue
		}
		if len(rows) != 1 || rows[0].Metric != test.metric || rows[0].Value != test.n || !strings.Contains(rows[0].Note, test.note) {
			t.Errorf("%s: %+v", test.name, rows)
		}
		if r.detailed && (rows[0].Dimensions["campaign"] != "launch" || rows[0].Status != "estimated") {
			t.Errorf("campaign: %+v", rows)
		}
	}
	if report.addSegment(body, "999", counts) == nil {
		t.Error("accepted another app")
	}
}

func TestAnalyticsPoll(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	denied, broken := true, true
	var downloads int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected %s", r.Method)
		}
		signed := strings.HasPrefix(r.URL.Path, "/signed/")
		if signed != (r.Header.Get("Authorization") == "") {
			t.Error("unexpected authorization handling")
		}
		base := "https://" + r.Host
		switch r.URL.Path {
		case "/v1/apps":
			fmt.Fprint(w, `{"data":[{"id":"123","attributes":{"name":"Journal"}},{"id":"456"}]}`)
		case "/v1/apps/123/analyticsReportRequests":
			if denied {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"cur","attributes":{"accessType":"ONGOING"}},{"id":"hist","attributes":{"accessType":"ONE_TIME_SNAPSHOT"}}]}`)
		case "/v1/analyticsReportRequests/cur/reports", "/v1/analyticsReportRequests/hist/reports":
			fmt.Fprintf(w, `{"data":[{"id":%q,"attributes":{"name":"App Sessions Standard"}}]}`, strings.Split(r.URL.Path, "/")[3])
		case "/v1/analyticsReports/cur/instances", "/v1/analyticsReports/hist/instances":
			if r.URL.Query().Get("filter[granularity]") != "DAILY" {
				t.Error("missing daily filter")
			}
			id := strings.Split(r.URL.Path, "/")[3]
			date := "2026-08-18"
			if id == "hist" {
				date = "2026-08-16"
			}
			fmt.Fprintf(w, `{"data":[{"id":%q,"attributes":{"processingDate":%q,"granularity":"DAILY"}}]}`, id, date)
		case "/v1/analyticsReportInstances/cur/segments":
			if r.URL.Query().Get("cursor") == "2" {
				fmt.Fprintf(w, `{"data":[{"attributes":{"url":%q}}]}`, base+"/signed/b?private=1")
				return
			}
			fmt.Fprintf(w, `{"data":[{"attributes":{"url":%q}}],"links":{"next":%q}}`, base+"/signed/a", base+r.URL.Path+"?cursor=2")
		case "/v1/analyticsReportInstances/hist/segments":
			fmt.Fprintf(w, `{"data":[{"attributes":{"url":%q}}]}`, base+"/signed/history")
		case "/signed/a", "/signed/b", "/signed/history":
			downloads++
			if broken && r.URL.Path == "/signed/b" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			z := gzip.NewWriter(w)
			fmt.Fprint(z, "Date\tApp Apple Identifier\tSessions\n")
			if r.URL.Path == "/signed/history" {
				fmt.Fprint(z, "2026-08-14\t123\t2\n2026-08-15\t123\t1\n")
			} else {
				fmt.Fprint(z, "2026-08-15\t123\t3\n")
			}
			if err := z.Close(); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	now := time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)
	s := Source{BaseURL: srv.URL, Client: srv.Client(), Apps: []string{"123"}, Now: func() time.Time { return now }, tokens: &tokenCache{keyID: "KEY", issuerID: "ISS", key: key}}
	var st analyticsState
	run := func(want string) map[string]float64 {
		t.Helper()
		events := s.pollAnalytics(context.Background(), &st, now)
		raw, err := json.Marshal(st)
		if err != nil || strings.Contains(string(raw), "signed") {
			t.Fatalf("state error %v", err)
		}
		st = analyticsState{}
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatal(err)
		}
		values := map[string]float64{}
		var status string
		for _, ev := range events {
			if ev.IsLedger || !ev.Silent || ev.App != "Journal" || strings.Contains(string(ev.Payload), "private") {
				t.Fatal("invalid event")
			}
			var snap core.ReportSnapshot
			if err := json.Unmarshal(ev.Payload, &snap); err != nil {
				t.Fatal(err)
			}
			if snap.Key == "status" {
				status = snap.Rows[0].Status
				continue
			}
			values[snap.Key] = snap.Rows[0].Value
		}
		if status != want {
			t.Fatalf("status %q, want %q", status, want)
		}
		now = now.Add(6 * time.Hour)
		return values
	}
	run("permission")
	denied = false
	got := run("unavailable")
	if len(got) != 2 || got["123/sessions/2026-08-14"] != 2 || got["123/sessions/2026-08-15"] != 1 {
		t.Fatalf("partial current instance displaced history: %+v", got)
	}
	broken = false
	got = run("measured")
	if len(got) != 1 || got["123/sessions/2026-08-15"] != 6 {
		t.Fatalf("correction: %+v", got)
	}
	before := downloads
	if len(run("measured")) != 0 || downloads != before {
		t.Error("duplicate download or observations")
	}
}
