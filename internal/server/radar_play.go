package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/store"
	"golang.org/x/net/html"
)

var playPackage = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z][a-zA-Z0-9_]*)+$`)
var playCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

func playPackageID(u *url.URL) (string, error) {
	ids := u.Query()["id"]
	if u.Scheme != "https" || u.User != nil || !strings.EqualFold(u.Host, "play.google.com") ||
		(u.Path != "/store/apps/details" && !strings.HasPrefix(u.Path, "/store/apps/details/")) ||
		len(ids) != 1 || len(ids[0]) > 255 || !playPackage.MatchString(ids[0]) {
		return "", errors.New("Paste a Google Play app link containing its package ID")
	}
	return ids[0], nil
}

// Rebuild the URL even for previously saved watches. Never forward arbitrary
// parameters, referrers, or user-supplied hosts to the HTTP client.
func playURL(id, country string) string {
	if country == "" {
		country = "US"
	}
	q := url.Values{"id": {id}, "gl": {country}, "hl": {"en"}}
	return "https://play.google.com/store/apps/details?" + q.Encode()
}

func playLookup(ctx context.Context, client *http.Client, t *store.RadarTarget) (string, store.RadarPoint, error) {
	var blank store.RadarPoint
	u, err := url.Parse(t.URL)
	if err != nil || !radarCountry.MatchString(t.Country) {
		return "", blank, errors.New("Invalid Google Play listing")
	}
	id, err := playPackageID(u)
	if err != nil {
		return "", blank, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, playURL(id, t.Country), nil)
	if err != nil {
		return "", blank, err
	}
	req.Header.Set("User-Agent", "Loot (+https://github.com/nickhirras/loot)")
	req.Header.Set("Accept", "text/html")
	resp, err := client.Do(req)
	if err != nil {
		return "", blank, errors.New("Google Play unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", blank, errors.New("Google Play returned HTTP " + strconv.Itoa(resp.StatusCode))
	}
	return parsePlayListing(io.LimitReader(resp.Body, 6<<20), id)
}

// Use public SoftwareApplication metadata. The visible count is rounded,
// and a missing aggregate on a new listing must never become a zero.
func parsePlayListing(r io.Reader, id string) (string, store.RadarPoint, error) {
	z := html.NewTokenizer(r)
	z.SetMaxBuf(2 << 20)
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken {
			continue
		}
		tag, attrs := z.TagName()
		if string(tag) != "script" {
			continue
		}
		ld := false
		for attrs {
			k, v, more := z.TagAttr()
			attrs = more
			if string(k) == "type" && strings.EqualFold(string(v), "application/ld+json") {
				ld = true
			}
		}
		if !ld || z.Next() != html.TextToken {
			continue
		}
		var a struct {
			Type                   string `json:"@type"`
			Name, URL, Description string
			AggregateRating        struct{ RatingCount, RatingValue json.Number }
			Offers                 []struct {
				Price         json.Number
				PriceCurrency string
			}
		}
		if json.Unmarshal(z.Text(), &a) != nil || a.Type != "SoftwareApplication" || strings.TrimSpace(a.Name) == "" || len(a.Name) > 512 {
			continue
		}
		u, err := url.Parse(a.URL)
		if err != nil {
			continue
		}
		listingID, err := playPackageID(u)
		if err != nil || listingID != id {
			continue
		}
		p := store.RadarPoint{Day: time.Now().UTC().Format(time.DateOnly)}
		if n, err := strconv.Atoi(string(a.AggregateRating.RatingCount)); err == nil && n >= 0 && int64(n) <= 1e12 {
			p.Value = &n
		}
		if rating, err := a.AggregateRating.RatingValue.Float64(); err == nil && rating > 0 && rating <= 5 {
			p.Rating = &rating
		}
		if len(a.Offers) > 0 {
			offer := a.Offers[0]
			if n, err := offer.Price.Float64(); err == nil && n >= 0 && n < 1e9 && playCurrency.MatchString(offer.PriceCurrency) {
				p.Price = offer.PriceCurrency + " " + strconv.FormatFloat(n, 'f', -1, 64)
			}
		}
		if p.Value != nil || p.Rating != nil || p.Price != "" {
			p.Title, p.Positioning = strings.TrimSpace(a.Name), listingText(a.Description)
			return p.Title, p, nil
		}
	}
	return "", store.RadarPoint{}, errors.New("Google Play listing data unavailable in this storefront")
}
