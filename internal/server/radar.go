package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

func (s *Server) registerRadar(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/radar", s.handleRadar)
	mux.HandleFunc("GET /api/radar/discovery", s.handleDiscovery)
	mux.HandleFunc("GET /api/radar/reviews", s.handleMarketReviews)
	mux.HandleFunc("GET /api/radar/ads", s.handleMarketAds)
	mux.HandleFunc("POST /api/radar", s.createRadar)
	mux.HandleFunc("POST /api/radar/{id}/observations", s.observeRadar)
	mux.HandleFunc("POST /api/radar/{id}", s.updateRadar)
	mux.HandleFunc("DELETE /api/radar/{id}", s.removeRadar)
}

func (s *Server) handleRadar(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.Radar(r.Context(), scopeOf(r))
	if err != nil {
		s.fail(w, "radar", err)
		return
	}
	if r.URL.Query().Get("summary") == "1" {
		for i := range items {
			items[i].History = nil
			items[i].Changes = nil
			items[i].Listing = nil
		}
	}
	writeJSON(w, 200, map[string]any{"targets": items, "demo": s.Cfg.Demo.Enabled})
}

func radarProblem(w http.ResponseWriter, status int, reason string) {
	writeJSON(w, status, map[string]string{"error": reason})
}

func readRadarBody(w http.ResponseWriter, r *http.Request, out any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" || !sameOriginRequest(r) {
		radarProblem(w, 400, "Expected a same-origin JSON request")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(&struct{}{}) != io.EOF {
		radarProblem(w, 400, "Invalid request body")
		return false
	}
	return true
}

type radarInput struct {
	URL     string `json:"url"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Metric  string `json:"metric"`
	App     string `json:"app"`
	Kind    string `json:"kind"`
	Country string `json:"country"`
}

var radarPath = regexp.MustCompile(`^/(?:([a-zA-Z]{2})/)?app/(?:[^/]+/)?id([1-9][0-9]{0,17})/?$`)
var radarCountry = regexp.MustCompile(`^[A-Z]{2}$`)

func (in radarInput) target() (store.RadarTarget, error) {
	t := store.RadarTarget{ID: core.NewID(), Name: strings.TrimSpace(in.Name), App: strings.TrimSpace(in.App), Kind: in.Kind, Role: in.Role, Metric: in.Metric}
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(in.URL) > 2048 {
		return t, errors.New("Use an HTTPS link without credentials")
	}
	if len(t.App) > 200 || len(t.Name) > 200 {
		return t, errors.New("Name too long")
	}
	if t.Role == "" {
		t.Role = "competitor"
	}
	if t.Role != "competitor" && t.Role != "own" && t.Role != "inspiration" {
		return t, errors.New("Choose a valid relationship")
	}
	if t.Kind == "" {
		t.Kind = "apple"
		if strings.EqualFold(u.Host, "play.google.com") {
			t.Kind = "googleplay"
		}
	}
	switch t.Kind {
	case "manual":
		switch t.Metric {
		case "ratings", "followers", "subscribers", "ads", "views", "reviews":
		default:
			return t, errors.New("Choose a metric")
		}
		t.URL = u.String()
		if t.Name == "" {
			t.Name = u.Hostname()
		}
		return t, nil
	case "apple", "googleplay":
	default:
		return t, errors.New("Unsupported tracking method")
	}
	t.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	if t.Kind == "googleplay" {
		id, err := playPackageID(u)
		if err != nil {
			return t, err
		}
		if t.Country == "" {
			t.Country = strings.ToUpper(u.Query().Get("gl"))
		}
		t.URL = playURL(id, t.Country)
	} else {
		m := radarPath.FindStringSubmatch(u.Path)
		if !strings.EqualFold(u.Host, "apps.apple.com") || m == nil {
			return t, errors.New("Paste an Apple App Store or Google Play app link")
		}
		if t.Country == "" {
			t.Country = strings.ToUpper(m[1])
		}
		t.AppleID = m[2]
	}
	if t.Country == "" {
		t.Country = "US"
	}
	if !radarCountry.MatchString(t.Country) {
		return t, errors.New("Use a two-letter country code")
	}
	t.Metric = "ratings"
	if t.Kind == "apple" {
		t.URL = "https://apps.apple.com/" + strings.ToLower(t.Country) + "/app/id" + t.AppleID
	}
	return t, nil
}

func (s *Server) createRadar(w http.ResponseWriter, r *http.Request) {
	var in radarInput
	if !readRadarBody(w, r, &in) {
		return
	}
	t, err := in.target()
	if err != nil {
		radarProblem(w, 400, err.Error())
		return
	}
	if t.Kind != "manual" {
		if s.Cfg.Demo.Enabled {
			radarProblem(w, 400, "Demo mode uses sample listings and cannot contact the stores.")
			return
		}
		name, point, err := radarLookup(r.Context(), radarClient, &t)
		if err != nil {
			radarProblem(w, 502, err.Error())
			return
		}
		t.Name = name
		t.History = []store.RadarPoint{point}
	}
	if err = s.Store.AddRadar(r.Context(), t); errors.Is(err, store.ErrDuplicateRadar) {
		radarProblem(w, 409, err.Error())
		return
	} else if err != nil {
		s.fail(w, "add to radar", err)
		return
	}
	writeJSON(w, 201, map[string]string{"id": t.ID})
}

func (s *Server) updateRadar(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name       string  `json:"name"`
		App        *string `json:"app"`
		Role       string  `json:"role"`
		URL        string  `json:"url"`
		Country    string  `json:"country"`
		ReplaceURL string  `json:"replace_url"`
	}
	if !readRadarBody(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.App == nil || len(*in.App) > 200 || in.Name == "" || len(in.Name) > 512 ||
		(in.Role != "own" && in.Role != "competitor" && in.Role != "inspiration") {
		radarProblem(w, 400, "Provide a display name, related product and valid relationship")
		return
	}
	id, app := r.PathValue("id"), strings.TrimSpace(*in.App)
	if in.URL != "" || in.Country != "" || in.ReplaceURL != "" {
		if s.Cfg.Demo.Enabled || in.ReplaceURL == "" {
			radarProblem(w, 400, "Confirm the previous listing before replacing its history. Demo listings cannot be replaced.")
			return
		}
		next, err := (radarInput{URL: in.URL, Country: in.Country}).target()
		if err != nil {
			radarProblem(w, 400, err.Error())
			return
		}
		if next.URL != in.ReplaceURL {
			_, point, err := radarLookup(r.Context(), radarClient, &next)
			if err != nil {
				radarProblem(w, 502, err.Error())
				return
			}
			next.Name, next.App, next.Role = in.Name, app, in.Role
			next.History = []store.RadarPoint{point}
			ok, err := s.Store.ReplaceRadar(r.Context(), id, in.ReplaceURL, next)
			switch {
			case errors.Is(err, store.ErrDuplicateRadar):
				radarProblem(w, 409, err.Error())
			case err != nil:
				s.fail(w, "replace watch", err)
			case !ok:
				radarProblem(w, 409, "Listing changed or unavailable. Refresh Radar and try again.")
			default:
				writeJSON(w, 200, map[string]string{"id": next.ID})
			}
			return
		}
	}
	ok, err := s.Store.UpdateRadar(r.Context(), id, in.Name, app, in.Role)
	switch {
	case errors.Is(err, store.ErrDuplicateRadar):
		radarProblem(w, 409, err.Error())
	case err != nil:
		s.fail(w, "edit watch", err)
	case !ok:
		radarProblem(w, 404, "Unknown watch")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) observeRadar(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Day   string `json:"day"`
		Value *int   `json:"value"`
		Note  string `json:"note"`
	}
	if !readRadarBody(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Note == "" && in.Value == nil || len(in.Note) > 3000 || in.Value != nil && (*in.Value < 0 || int64(*in.Value) > 1e12) {
		radarProblem(w, 400, "Enter a non-negative count or a short research note")
		return
	}
	now := time.Now().UTC()
	if in.Day == "" {
		in.Day = now.Format(time.DateOnly)
	}
	if d, err := time.Parse(time.DateOnly, in.Day); err != nil || d.After(now) {
		radarProblem(w, 400, "Choose a valid date through today (UTC)")
		return
	}
	id := r.PathValue("id")
	kind, err := s.Store.RadarKind(r.Context(), id)
	if err != nil {
		s.fail(w, "radar", err)
		return
	}
	if kind == "" {
		radarProblem(w, 404, "Unknown watch")
		return
	}
	if kind != "manual" && in.Value != nil {
		radarProblem(w, 400, "The store supplies the count. Only notes can be added.")
		return
	}
	p := store.RadarPoint{Day: in.Day, Value: in.Value, Note: in.Note}
	if err := s.Store.RecordRadar(r.Context(), id, p); err != nil {
		s.fail(w, "save observation", err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) removeRadar(w http.ResponseWriter, r *http.Request) {
	if !sameOriginRequest(r) {
		radarProblem(w, 403, "Cross-origin request rejected")
		return
	}
	ok, err := s.Store.DeleteRadar(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, "remove watch", err)
		return
	}
	if !ok {
		radarProblem(w, 404, "Unknown watch")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Only a validated listing identifier and territory leave Loot. No outbound
// request follows a user-provided URL or a redirect from the lookup service.
var radarClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func radarLookup(ctx context.Context, client *http.Client, t *store.RadarTarget) (string, store.RadarPoint, error) {
	if t.Kind == "googleplay" {
		return playLookup(ctx, client, t)
	}
	var p store.RadarPoint
	q := url.Values{"country": {strings.ToLower(t.Country)}, "id": {t.AppleID}, "entity": {"software"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://itunes.apple.com/lookup?"+q.Encode(), nil)
	if err != nil {
		return "", p, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Loot (+https://github.com/nickhirras/loot)")
	resp, err := client.Do(req)
	if err != nil {
		return "", p, errors.New("Apple lookup unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", p, fmt.Errorf("Apple lookup returned HTTP %d", resp.StatusCode)
	}
	var out struct {
		Results []struct {
			Description      string
			PrimaryGenreID   int64
			PrimaryGenreName string
			TrackID          int64    `json:"trackId"`
			TrackName        string   `json:"trackName"`
			Count            *int     `json:"userRatingCount"`
			Rating           *float64 `json:"averageUserRating"`
			Version          string   `json:"version"`
			Price            string   `json:"formattedPrice"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return "", p, errors.New("Unreadable Apple response")
	}
	for _, a := range out.Results {
		if strconv.FormatInt(a.TrackID, 10) != t.AppleID || strings.TrimSpace(a.TrackName) == "" || len(a.TrackName) > 512 {
			continue
		}
		if a.Rating != nil && *a.Rating == 0 {
			a.Rating = nil
		}
		p = store.RadarPoint{Day: time.Now().UTC().Format(time.DateOnly), Value: a.Count, Rating: a.Rating, Price: a.Price, Version: a.Version}
		p.Title = strings.TrimSpace(a.TrackName)
		p.Positioning = listingText(a.Description)
		if a.PrimaryGenreID > 0 {
			p.GenreID = strconv.FormatInt(a.PrimaryGenreID, 10)
			p.Genre = listingText(a.PrimaryGenreName)
		}
		return p.Title, p, nil
	}
	return "", p, errors.New("Listing not found in that storefront")
}

// Ignore layout changes in a store description and retain only the lead.
func listingText(text string) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	if len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return string(r)
}

// RunRadar checks store listings and their markets, one observation per
// UTC date. A failed lookup preserves history and retries the following hour.
func (s *Server) RunRadar(ctx context.Context) {
	if s.Cfg.Demo.Enabled {
		if err := s.seedRadar(ctx); err != nil {
			s.Logger.Warn("demo radar", "error", err)
		}
		return
	}
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		// Refresh public metadata before using it to query other sources.
		// Serialize collectors to avoid competing bursts of store requests.
		for _, source := range []struct {
			name string
			poll func(context.Context, *http.Client) error
		}{
			{"listings", s.pollRadar}, {"discovery", s.pollDiscovery},
			{"reviews", s.pollMarketReviews}, {"ads", s.pollMarketAds},
		} {
			if ctx.Err() != nil {
				return
			}
			if err := source.poll(ctx, radarClient); err != nil && ctx.Err() == nil {
				s.Logger.Warn("radar", "source", source.name, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) pollRadar(ctx context.Context, client *http.Client) error {
	list, err := s.Store.RadarDue(ctx, time.Now().UTC().Format(time.DateOnly))
	if err != nil {
		return err
	}
	for i, t := range list {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(4 * time.Second):
			}
		}
		_, point, err := radarLookup(ctx, client, &t)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := ""
		if err != nil {
			msg = err.Error()
		} else if err = s.Store.RecordRadar(ctx, t.ID, point); err != nil {
			msg = "Could not save observation"
		}
		if err := s.Store.SetRadarError(ctx, t.ID, msg); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) seedRadar(ctx context.Context) error {
	const key = "demo-radar-v2"
	if b, err := s.Store.GetSourceState(ctx, key); err != nil {
		return err
	} else if b != nil {
		// Enrich existing demo watches without recreating deleted listings,
		// resetting the user's edits or sending requests to either store.
		items, err := s.Store.Radar(ctx, "")
		if err != nil {
			return err
		}
		for _, t := range items {
			if t.Listing != nil || len(t.History) == 0 {
				continue
			}
			for i, original := range t.History {
				p := store.RadarPoint{Day: original.Day}
				demoListing(t.URL, i-len(t.History)+1, &p)
				if p.Title != "" {
					if err := s.Store.RecordRadar(ctx, t.ID, p); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	now := time.Now().UTC()
	for i, card := range []struct {
		title, role, kind    string
		start, prior, weekly int
	}{
		{"Lumen Notes", "own", "apple", 845, 21, 28},
		{"Sunbeam Journal", "competitor", "apple", 132, 7, 56},
		{"Leafpad Daily", "competitor", "googleplay", 267, 14, 17},
	} {
		t := store.RadarTarget{
			ID: core.NewID(), Name: card.title, Role: card.role, App: "Lumen Notes",
			Metric: "ratings", Kind: card.kind, Country: "US", URL: fmt.Sprintf("https://demo.invalid/%d", i),
		}
		for day := 0; day <= 14; day++ {
			n := card.start + min(day, 7)*card.prior/7 + max(day-7, 0)*card.weekly/7
			rating := 4.8 - float64(i)*0.2
			p := store.RadarPoint{
				Day: now.AddDate(0, 0, day-14).Format(time.DateOnly), Value: &n,
				Rating: &rating, Price: "Free", Version: "1.2",
			}
			if card.kind == "googleplay" {
				p.Version = ""
				p.Price = "USD 0"
			} else if i == 1 && day >= 7 {
				p.Version = "1.3"
			}
			demoListing(t.URL, day-14, &p)
			t.History = append(t.History, p)
		}
		if err := s.Store.AddRadar(ctx, t); err != nil && !errors.Is(err, store.ErrDuplicateRadar) {
			return err
		}
	}
	return s.Store.SetSourceState(ctx, key, []byte("1"))
}

func demoListing(url string, offset int, p *store.RadarPoint) {
	switch url {
	case "https://demo.invalid/0":
		p.Title, p.Positioning = "Lumen Notes", "Capture notes and ideas on all your devices."
	case "https://demo.invalid/1":
		p.Title, p.Positioning = "Sunbeam Journal", "Build a daily writing habit."
		if offset >= -4 {
			p.Positioning = "Write offline and sync your journal across devices."
		}
	case "https://demo.invalid/2":
		p.Title, p.Positioning = "Leafpad Daily", "Reflect on your day with guided prompts."
	}
}
