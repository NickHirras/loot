package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

const playSample = `<script type="application/ld+json">{"@type":"SoftwareApplication","name":"Notes",
"url":"https://play.google.com/store/apps/details/Notes?id=org.test.notes&hl=en",
"aggregateRating":{"ratingValue":"4.55","ratingCount":"314"},
"offers":[{"price":"0","priceCurrency":"CAD"}]}</script>`

func TestPlayWatch(t *testing.T) {
	for _, bad := range []string{
		"https://play.google.com.example/store/apps/details?id=org.test.notes",
		"https://play.google.com/store/apps/details?id=org.test.notes&id=org.test.other",
		"https://play.google.com/store/apps/details?id=bad%2Fvalue",
		"https://play.google.com/store/apps/details?id=org.test.notes&gl=invalid",
		"https://play.google.com/store/search?id=org.test.notes",
		"https://play.google.com/store/apps/details",
		"https://play.google.com@other.invalid/store/apps/details?id=org.test.notes",
	} {
		if _, err := (radarInput{URL: bad}).target(); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	in := radarInput{URL: "https://play.google.com/store/apps/details?id=org.test.notes&gl=ca&hl=fr&referrer=discard"}
	watch, err := in.target()
	if err != nil || watch.Kind != "googleplay" || watch.Country != "CA" || watch.Metric != "ratings" || watch.URL != "https://play.google.com/store/apps/details?gl=CA&hl=en&id=org.test.notes" {
		t.Fatalf("watch %+v: %v", watch, err)
	}
	in.Country = "us"
	override, err := in.target()
	if err != nil || override.Country != "US" || override.URL == watch.URL {
		t.Fatalf("override %+v: %v", override, err)
	}
	for _, bad := range []string{"blocked", strings.ReplaceAll(playSample, "org.test.notes", "org.test.other"), strings.Replace(playSample, "SoftwareApplication", "Organization", 1)} {
		if _, _, err := parsePlayListing(strings.NewReader(bad), "org.test.notes"); err == nil {
			t.Fatal("accepted invalid listing")
		}
	}
	unrated := strings.Replace(playSample, `"ratingValue":"4.55","ratingCount":"314"`, "", 1)
	if _, p, err := parsePlayListing(strings.NewReader(unrated), "org.test.notes"); err != nil || p.Value != nil || p.Rating != nil || p.Price != "CAD 0" {
		t.Fatalf("unrated %+v %v", p, err)
	}

	s := radarTestServer(t, false)
	old := 290
	watch.Name = "Notes"
	watch.History = []store.RadarPoint{{Day: time.Now().UTC().AddDate(0, 0, -7).Format(time.DateOnly), Value: &old}}
	if err := s.Store.AddRadar(t.Context(), watch); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := &http.Client{Transport: radarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != watch.URL {
			t.Fatalf("wrong URL %s", r.URL)
		}
		status := 200
		if calls == 1 {
			status = 503
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(playSample))}, nil
	})}
	for i := 1; i <= 3; i++ {
		if err := s.pollRadar(t.Context(), client); err != nil {
			t.Fatal(err)
		}
		items, err := s.Store.Radar(t.Context(), "")
		if err != nil || len(items) != 1 {
			t.Fatalf("read %v %+v", err, items)
		}
		item := items[0]
		if i == 1 {
			if item.Error == "" || len(item.History) != 1 || item.Weekly != nil {
				t.Fatal("failure lost history or generated a comparison")
			}
		} else if item.Error != "" || len(item.History) != 2 || item.Weekly == nil || *item.Weekly != 24 || item.History[1].Rating == nil || *item.History[1].Rating != 4.55 || calls != 2 {
			t.Fatalf("retry and daily refresh: %+v (%d calls)", item, calls)
		}
	}
}
