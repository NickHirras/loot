package server

import (
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/fx"
	"github.com/nickhirras/loot/internal/store"
)

func (s *Server) handleAcquisition(w http.ResponseWriter, r *http.Request) {
	days := defaultFunnelDays
	if v := strings.TrimSpace(r.URL.Query().Get("days")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": "days must be a whole number"})
			return
		}
		days = min(max(n, 1), maxFunnelDays)
	}

	now := time.Now().UTC()
	display := s.displayCurrency()
	conv := fx.New(fx.Options{Base: display, Store: s.Store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := conv.LoadCached(r.Context()); err != nil {
		s.fail(w, "read cached rates", err)
		return
	}
	rep, err := s.scoped(r).Acquisition(r.Context(), core.DayOf(now.AddDate(0, 0, 1-days)), core.DayOf(now),
		store.FunnelOptions{DisplayCurrency: display, Convert: conv.ToBase})
	if err != nil {
		s.fail(w, "read acquisition", err)
		return
	}
	writeJSON(w, 200, rep)
}

var acquisitionSource = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
var acquisitionAsset = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,256}$`)

// Accept daily, aggregate outcomes from a billing or attribution backend. A
// missing count must never erase an earlier report with an implicit zero.
func (s *Server) putAcquisition(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.Demo.Enabled {
		writeJSON(w, 403, map[string]string{"error": "Demo mode uses sample acquisition data"})
		return
	}
	var in struct {
		store.AcquisitionDay
		Payers *int `json:"payers"`
	}
	if !readPlanning(w, r, &in) {
		return
	}
	d := in.AcquisitionDay
	d.App = strings.TrimSpace(d.App)
	d.Title = strings.TrimSpace(d.Title)
	d.Source = strings.ToLower(strings.TrimSpace(d.Source))
	d.AssetID = strings.TrimSpace(d.AssetID)
	day, err := time.Parse(time.DateOnly, d.Day)
	if err != nil || day.After(time.Now().UTC()) || d.App == "" || len(d.App) > 256 ||
		(scopeOf(r) != "" && scopeOf(r) != d.App) ||
		(d.Channel != "ad" && d.Channel != "post") || !acquisitionSource.MatchString(d.Source) ||
		!acquisitionAsset.MatchString(d.AssetID) || len(d.Title) > 512 ||
		in.Payers == nil || *in.Payers < 0 || *in.Payers > 1_000_000_000 {
		writeJSON(w, 400, map[string]string{"error": "Provide an app, UTC acquisition day, source, channel (ad or post), asset_id and nonnegative payer count"})
		return
	}
	d.Payers = *in.Payers
	if err := s.Store.SaveAcquisition(r.Context(), d); err != nil {
		s.fail(w, "save acquisition", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
