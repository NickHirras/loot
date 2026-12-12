package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

func TestDiscoveryQueries(t *testing.T) {
	owner := store.RadarTarget{ID: "self", Name: "Private alias", Kind: "apple", Role: "own", App: "Portfolio", Country: "CA", AppleID: "1"}
	if q := discoveryQueries(owner, nil); len(q) != 0 {
		t.Fatal("used a private label", q)
	}
	owner.History = []store.RadarPoint{{Title: "Blue — Daily Journal", Positioning: "Capture a happy moment each morning.", GenreID: "6007", Genre: "Productivity"}, {Note: "ignored"}}
	makePeer := func(id, country, kind, role, title string) store.RadarTarget {
		return store.RadarTarget{ID: id, AppleID: id, Name: "Private peer", Country: country, Kind: kind, Role: role, App: "Portfolio", History: []store.RadarPoint{{Title: title}}}
	}
	ms := discoveryMarkets([]store.RadarTarget{owner,
		makePeer("2", "CA", "apple", "competitor", "A happy moment"),
		makePeer("3", "US", "apple", "competitor", "Capture morning"),
		makePeer("4", "CA", "apple", "inspiration", "Capture morning"),
		makePeer("5", "CA", "googleplay", "competitor", "Capture morning"),
	}, false)
	if len(ms) != 1 || len(ms[0].peers) != 2 || len(ms[0].queries) != 3 {
		t.Fatalf("%+v", ms)
	}
	q := ms[0].queries
	if q[0].Label != "daily journal" || q[1].Label != "happy moment" || q[2].GenreID != "6007" {
		t.Fatalf("wrong search terms %v", q)
	}
}

func TestDiscoveryCollection(t *testing.T) {
	ctx := t.Context()
	s := radarTestServer(t, false)
	now := time.Now().UTC()
	add := func(id, app, role, title string) string {
		t.Helper()
		x, err := (radarInput{URL: "https://apps.apple.com/ca/app/id" + id, App: app, Role: role}).target()
		if err != nil {
			t.Fatal(err)
		}
		x.Name = "Private " + id
		x.History = []store.RadarPoint{{Day: now.Format(time.DateOnly), Title: title, GenreID: "6007", Genre: "Productivity"}}
		if err := s.Store.AddRadar(ctx, x); err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	self := add("1", "Notes", "own", "Example: Daily journal")
	add("2", "Notes", "competitor", "Peer")
	add("3", "Notes", "inspiration", "Inspiration")
	add("4", "Other", "own", "Second: Daily journal")
	add("5", "", "own", "Unassigned")
	calls := 0
	outage := false
	client := &http.Client{Transport: radarTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		endpoint := req.URL.String()
		var body string
		switch endpoint {
		case "https://itunes.apple.com/search?country=ca&entity=software&limit=50&media=software&term=daily+journal":
			body = `{"resultCount":5,"results":[{"trackName":"Mine","trackId":1},{"trackName":"Peer","trackId":2},{"trackName":"Inspiration","trackId":3},{"trackName":"Other","trackId":4},{"trackName":"Potential","trackId":10}]}`
		case "https://itunes.apple.com/ca/rss/topfreeapplications/limit=50/genre=6007/json":
			body = fmt.Sprintf(`{"feed":{"id":{"label":%q},"entry":[{"im:name":{"label":"Peer"},"id":{"attributes":{"im:id":"2"}}}]}}`, endpoint)
		default:
			t.Fatalf("unexpected external request %q", endpoint)
		}
		if outage {
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	collect := func(day int, expected int) {
		t.Helper()
		if err := s.collectDiscovery(ctx, client, now.AddDate(0, 0, day), 0); err != nil {
			t.Fatal(err)
		}
		if calls != expected {
			t.Fatalf("made %d requests, want %d", calls, expected)
		}
	}
	collect(-8, 2)
	collect(-7, 4)
	collect(-7, 4)
	group := func() discoveryGroup {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/radar/discovery?app=Notes", nil)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		var data struct {
			Markets []discoveryGroup `json:"markets"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data.Markets) != 1 || len(data.Markets[0].Series) != 2 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return data.Markets[0]
	}
	if got := group().Series[0]; !got.Failed || len(got.Candidates) != 0 {
		t.Fatal("stale recommendation", got)
	}
	collect(-1, 6)
	search, chart := group().Series[0], group().Series[1]
	if search.Failed || search.PriorDay != now.AddDate(0, 0, -7).Format(time.DateOnly) || len(search.Watched) != 2 || search.Watched[0].Rank != 1 || search.Watched[1].Rank != 2 {
		t.Fatal("wrong comparison", search)
	}
	if len(search.Candidates) != 1 || search.Candidates[0].URL != "https://apps.apple.com/ca/app/id10" || search.Candidates[0].Rank != 5 {
		t.Fatal("wrong candidates", search)
	}
	if !chart.Chart || chart.Failed || chart.Watched[0].Rank != 0 || chart.Watched[1].Rank != 1 {
		t.Fatal("wrong chart", chart)
	}
	outage = true
	collect(0, 8)
	collect(0, 8)
	if got := group().Series[0]; !got.Failed || len(got.Candidates) != 0 || got.Day != search.Day {
		t.Fatal("failed poll should preserve the prior observation", got)
	}
	var count int
	if err := s.Store.DB().QueryRow("SELECT count(*) FROM radar_discovery WHERE target=?", self).Scan(&count); err != nil || count != 6 {
		t.Fatal("expected only days -7,-1,0 for two series", count, err)
	}
	if ok, err := s.Store.DeleteRadar(ctx, self); !ok || err != nil {
		t.Fatal(err)
	}
	if err := s.Store.DB().QueryRow("SELECT count(*) FROM radar_discovery WHERE target=?", self).Scan(&count); err != nil || count != 0 {
		t.Fatal("orphaned discovery history", count, err)
	}
}

func TestDiscoveryRejectsBrokenSamples(t *testing.T) {
	for _, body := range []string{
		`{}`,
		`{"resultCount":1,"results":[]}`,
		`{"resultCount":1,"results":[{"trackName":"X"}]}`,
		`{"resultCount":2,"results":[{"trackId":1,"trackName":"X"},{"trackId":1,"trackName":"Y"}]}`,
		`{"resultCount":0,"results":[]}{}`,
		`{"feed":{"id":{"label":"wrong chart"},"entry":[{"im:name":{"label":"X"},"id":{"attributes":{"im:id":"3"}}}]}}`,
		`{"resultCount":0,"results":[]}`,
	} {
		cl := &http.Client{Transport: radarTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		items := fetchDiscovery(t.Context(), cl, "https://itunes.apple.com/search", strings.Contains(body, "chart"))
		if (items != nil) != (body == `{"resultCount":0,"results":[]}`) {
			t.Fatalf("incorrect handling of %q", body)
		}
	}
}

func TestDiscoveryDemo(t *testing.T) {
	s := radarTestServer(t, true)
	s.RunRadar(t.Context())
	if err := s.pollDiscovery(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/radar/discovery?app=Lumen%20Notes", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	var data struct {
		Markets []discoveryGroup `json:"markets"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data.Markets) != 1 || len(data.Markets[0].Series) != 2 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	top := data.Markets[0].Series[0].Candidates[0]
	if top.URL != "" || top.Name != "Daybreak Diary" || top.Prior != 9 || top.Rank != 2 {
		t.Fatal("missing rising candidate", top)
	}
}

func TestDiscoveryHourlyBudget(t *testing.T) {
	s := radarTestServer(t, false)
	now := time.Now().UTC()
	for i := 1; i <= 25; i++ {
		watch, err := (radarInput{URL: fmt.Sprintf("https://apps.apple.com/us/app/id%d", i), App: "Notes", Role: "own"}).target()
		if err != nil {
			t.Fatal(err)
		}
		watch.History = []store.RadarPoint{{Day: now.Format(time.DateOnly), Title: fmt.Sprintf("Journal %d", i)}}
		if err := s.Store.AddRadar(t.Context(), watch); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	cl := &http.Client{Transport: radarTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	})}
	for _, expected := range []int{24, 25, 25} {
		if err := s.collectDiscovery(t.Context(), cl, now, 0); err != nil || calls != expected {
			t.Fatalf("expected %d requests, received %d (%v)", expected, calls, err)
		}
	}
}
