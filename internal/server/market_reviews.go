package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

// Names of topics in lower-rated reviews, not sentiment or intent. These
// narrow English patterns run locally. One review can mention several topics.
var marketTopics = map[string]*regexp.Regexp{
	"sync":      regexp.MustCompile(`(?i)\b(sync(?:s|ed|ing|hroni[sz](?:ation|e|ing|ed))?|backups?|back up|lost (?:my |all )?(?:data|progress|entries|notes)|data loss)\b`),
	"stability": regexp.MustCompile(`(?i)\b(crash(?:es|ed|ing)?|freez(?:es?|ing)|frozen|lag(?:s|gy|ging)?|unresponsive)\b`),
	"billing":   regexp.MustCompile(`(?i)\b(paywalls?|subscriptions?|subscribed|overcharged|charged|billing|refunds?|free trial|too expensive)\b`),
	"access":    regexp.MustCompile(`(?i)\b(log[ -]?in|log (?:me )?out|sign[ -]?in|passwords?|locked out|verification code|account recovery)\b`),
	"workflow":  regexp.MustCompile(`(?i)\b(too many (?:taps|steps|clicks)|hard to use|confusing|complicated|clunky|not intuitive|cumbersome)\b`),
	"ads":       regexp.MustCompile(`(?i)\b(ads|advertisements?|pop[ -]?ups?|full[ -]?screen ad|ad[ -]?free)\b`),
}

type rssLabel struct {
	Label string `json:"label"`
}

type marketReviewFeed struct {
	Feed struct {
		ID    rssLabel `json:"id"`
		Entry []struct {
			ID      rssLabel `json:"id"`
			Updated rssLabel `json:"updated"`
			Rating  rssLabel `json:"im:rating"`
			Title   rssLabel `json:"title"`
			Content rssLabel `json:"content"`
		} `json:"entry"`
	} `json:"feed"`
}

var marketReviewID = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

func fetchMarketReviews(ctx context.Context, client *http.Client, listing store.MarketReviewListing, now time.Time) (*store.MarketReviewSample, error) {
	if !marketReviewID.MatchString(listing.AppleID) || !radarCountry.MatchString(listing.Country) {
		return nil, errors.New("invalid review listing")
	}
	endpoint := "https://itunes.apple.com/" + strings.ToLower(listing.Country) + "/rss/customerreviews/page=1/id=" + listing.AppleID + "/sortby=mostrecent/json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Loot (+https://github.com/nickhirras/loot)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("review feed unavailable")
	}
	var out marketReviewFeed
	// Apple omits 'entry' for a valid empty feed. Require the feed identity
	// even in that case to avoid interpreting error payloads as zero reviews.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.Feed.ID.Label != endpoint {
		return nil, errors.New("unexpected review feed")
	}
	sample := &store.MarketReviewSample{Themes: map[string]int{}}
	first := now.UTC().AddDate(0, 0, -29).Truncate(24 * time.Hour)
	seen := map[string]bool{}
	for _, entry := range out.Feed.Entry {
		stars, err := strconv.Atoi(entry.Rating.Label)
		when, parseErr := time.Parse(time.RFC3339, entry.Updated.Label)
		if err != nil || stars < 1 || stars > 5 || parseErr != nil || entry.ID.Label == "" || strings.TrimSpace(entry.Content.Label) == "" || when.After(now) || seen[entry.ID.Label] {
			continue
		}
		seen[entry.ID.Label] = true
		if when.Before(first) {
			continue
		}
		sample.Total++
		if stars <= 3 {
			sample.Low++
			text := entry.Title.Label + " " + entry.Content.Label
			for theme, re := range marketTopics {
				if re.MatchString(text) {
					sample.Themes[theme]++
				}
			}
		}
		if sample.Total == 50 {
			break
		}
	}
	if len(out.Feed.Entry) > 0 && len(seen) == 0 {
		return nil, errors.New("unreadable review entries")
	}
	return sample, nil
}

func (s *Server) pollMarketReviews(ctx context.Context, client *http.Client) error {
	if s.Cfg.Demo.Enabled {
		return nil
	}
	listings, err := s.Store.MarketReviewListings(ctx, "")
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	day := now.Format(time.DateOnly)
	// An app can be watched for multiple products. Reuse its public sample
	// within this batch. Limit distinct requests per hourly pass.
	type source struct{ appID, country string }
	checked := map[source]*store.MarketReviewSample{}
	for _, l := range listings {
		if l.Attempted == day || l.AppleID == "" {
			continue
		}
		key := source{l.AppleID, l.Country}
		sample, ok := checked[key]
		if !ok {
			if len(checked) >= 60 {
				continue
			}
			if len(checked) > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(4 * time.Second):
				}
			}
			// A nil sample records a failed attempt without erasing prior evidence.
			sample, _ = fetchMarketReviews(ctx, client, l, now)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			checked[key] = sample
		}
		if err := s.Store.SaveMarketReviews(ctx, l.ID, day, sample); err != nil {
			return err
		}
	}
	return nil
}

type reviewEvidence struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Total int    `json:"total"`
	Day   string `json:"day"`
}

type reviewOpportunity struct {
	App     string          `json:"app"`
	Country string          `json:"country"`
	Theme   string          `json:"theme"`
	Peer    reviewEvidence  `json:"peer"`
	Own     *reviewEvidence `json:"own,omitempty"`
}

func reviewOpportunities(listings []store.MarketReviewListing, now time.Time) []reviewOpportunity {
	type topic struct{ app, country, theme string }
	peers, owners := map[topic]reviewEvidence{}, map[topic]reviewEvidence{}
	first := now.UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	for _, l := range listings {
		if l.Day < first || l.Day != l.Attempted || l.App == "" {
			continue
		}
		for theme, count := range l.Themes {
			key := topic{strings.ToLower(l.App), l.Country, theme}
			dst := peers
			if l.Role == "own" {
				dst = owners
			}
			if count > dst[key].Count {
				dst[key] = reviewEvidence{l.ID, l.Name, count, l.Total, l.Day}
			}
		}
	}
	out := []reviewOpportunity{}
	// Iterate listings in stable display order and only show the strongest
	// example per product, storefront and topic. Never pool denominators.
	for _, l := range listings {
		if l.Role != "competitor" {
			continue
		}
		for theme := range l.Themes {
			key := topic{strings.ToLower(l.App), l.Country, theme}
			p := peers[key]
			if p.ID != l.ID || p.Count < 3 {
				continue
			}
			o := reviewOpportunity{App: l.App, Country: l.Country, Theme: theme, Peer: p}
			if own := owners[key]; own.Count >= 2 {
				o.Own = &own
			}
			out = append(out, o)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Own != nil) != (b.Own != nil) {
			return a.Own != nil
		}
		if a.Peer.Count != b.Peer.Count {
			return a.Peer.Count > b.Peer.Count
		}
		return a.Theme < b.Theme
	})
	return out
}

func (s *Server) marketReviewListings(ctx context.Context, app string, now time.Time) ([]store.MarketReviewListing, error) {
	listings, err := s.Store.MarketReviewListings(ctx, app)
	if err != nil {
		return nil, err
	}
	if s.Cfg.Demo.Enabled {
		for i := range listings {
			l := &listings[i]
			switch l.URL {
			case "https://demo.invalid/0":
				l.MarketReviewSample = store.MarketReviewSample{Total: 24, Low: 5, Themes: map[string]int{"sync": 3, "access": 1}}
			case "https://demo.invalid/1":
				l.MarketReviewSample = store.MarketReviewSample{Total: 32, Low: 12, Themes: map[string]int{"sync": 7, "billing": 4, "workflow": 2}}
			default:
				continue
			}
			l.Day = now.Format(time.DateOnly)
			l.Attempted = l.Day
		}
	}
	return listings, nil
}

func (s *Server) handleMarketReviews(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	listings, err := s.marketReviewListings(r.Context(), scopeOf(r), now)
	if err != nil {
		s.fail(w, "radar reviews", err)
		return
	}
	writeJSON(w, 200, map[string]any{"opportunities": reviewOpportunities(listings, now), "listings": listings, "day": now.Format(time.DateOnly)})
}
