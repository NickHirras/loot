package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

type Plan struct {
	App    string              `json:"app"`
	Items  []store.PlanItem    `json:"items"`
	Usage  []store.UsageDay    `json:"usage"`
	Checks map[int64]PlanCheck `json:"checks"`
}

func (s *Server) buildPlan(ctx context.Context, app string) (Plan, error) {
	now := time.Now().UTC()
	items, err := s.Store.PlanItems(ctx, app, now.AddDate(0, 0, -90).Format(time.DateOnly), now.Format(time.DateOnly))
	if err != nil {
		return Plan{}, err
	}
	days, err := s.Store.Usage(ctx, app, now.AddDate(0, 0, -56).Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly))
	if err != nil {
		return Plan{}, err
	}
	result := Plan{App: app, Items: items, Usage: days, Checks: map[int64]PlanCheck{}}
	// Fetch the ledger once, only for timelines containing a recent test or release.
	var ledger []store.BriefDay
	queried := false
	for _, item := range items {
		if item.Kind != "experiment" && item.Kind != "release" {
			continue
		}
		date, err := time.Parse(time.DateOnly, item.Day)
		if err != nil || date.Before(now.AddDate(0, 0, -90).Truncate(24*time.Hour)) || !date.AddDate(0, 0, 7).Before(now.Truncate(24*time.Hour)) {
			continue
		}
		if !queried {
			ledger, err = s.Store.Scoped(app).BriefLedger(ctx, now.AddDate(0, 0, -97).Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly))
			if err != nil {
				return Plan{}, err
			}
			queried = true
		}
		if check, ok := checkPlan(ledger, item.App, date); ok {
			result.Checks[item.ID] = check
		}
	}
	return result, nil
}

func (s *Server) registerPlan(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/plan", func(w http.ResponseWriter, r *http.Request) {
		p, err := s.buildPlan(r.Context(), strings.TrimSpace(r.URL.Query().Get("app")))
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "Could not read plan"})
			return
		}
		writeJSON(w, 200, p)
	})
	mux.HandleFunc("POST /api/plan", s.savePlan)
	mux.HandleFunc("DELETE /api/plan/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "invalid id", 400)
			return
		}
		if err := s.Store.DeletePlanItem(r.Context(), id); err != nil {
			http.Error(w, "could not delete", 500)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/usage", s.saveUsage)
}

func readPlanning(w http.ResponseWriter, r *http.Request, v any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if media != "application/json" || !sameOriginRequest(r) || dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		writeJSON(w, 400, map[string]string{"error": "Expected one JSON object with known fields"})
		return false
	}
	return true
}

func (s *Server) savePlan(w http.ResponseWriter, r *http.Request) {
	var i store.PlanItem
	if !readPlanning(w, r, &i) {
		return
	}
	i.Title = strings.TrimSpace(i.Title)
	i.App = strings.TrimSpace(i.App)
	_, err := time.Parse(time.DateOnly, i.Day)
	valid := i.ID >= 0 && i.Title != "" && len(i.Title) <= 600 && len(i.App) <= 256 && len(i.Note) <= 8000 && len(i.Outcome) <= 8000 && err == nil
	switch i.Kind {
	case "context", "note", "release", "experiment":
		i.Amount = 0
	case "expense", "goal":
		valid = valid && i.Amount > 0 && i.Amount <= 1e12
	default:
		valid = false
	}
	if !valid {
		writeJSON(w, 400, map[string]string{"error": "Check the date, title, entry type and amount"})
		return
	}
	i.Currency = s.displayCurrency()
	i.ID, err = s.Store.SavePlanItem(r.Context(), i)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, 409, map[string]string{"error": "Entry no longer matches this app, type or currency"})
		return
	}
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "Could not save entry"})
		return
	}
	writeJSON(w, 200, i)
}

func (s *Server) saveUsage(w http.ResponseWriter, r *http.Request) {
	var u store.UsageDay
	if !readPlanning(w, r, &u) {
		return
	}
	u.App = strings.TrimSpace(u.App)
	d, err := time.Parse(time.DateOnly, u.Day)
	if u.App == "" || len(u.App) > 256 || err != nil || !d.Before(time.Now().UTC().Truncate(24*time.Hour)) || u.Active < 0 || u.Active > 1e10 || u.Activated < 0 || u.Activated > u.Active || u.Cohort < 0 || u.Cohort > 1e10 || u.Retained < 0 || u.Retained > u.Cohort || u.Retained > u.Active {
		writeJSON(w, 400, map[string]string{"error": "Supply the app, a completed UTC day and consistent counts"})
		return
	}
	u.Currency = strings.ToUpper(strings.TrimSpace(u.Currency))
	if u.MRR != nil {
		if *u.MRR < 0 || *u.MRR > 1e12 || (u.Currency != "" && u.Currency != s.displayCurrency()) {
			writeJSON(w, 400, map[string]string{"error": "Supply nonnegative MRR in the display currency"})
			return
		}
		u.Currency = s.displayCurrency()
	} else {
		u.Currency = ""
	}
	if err := s.Store.SaveUsage(r.Context(), u); err != nil {
		writeJSON(w, 500, map[string]string{"error": "Could not save usage"})
		return
	}
	writeJSON(w, 200, u)
}

// PlanCheck compares two complete weeks around a change. The change day
// itself may contain both versions, so it belongs to neither week.
type PlanCheck struct {
	Before float64 `json:"before"`
	After  float64 `json:"after"`
}

func checkPlan(ledger []store.BriefDay, app string, date time.Time) (PlanCheck, bool) {
	from, to, day := date.AddDate(0, 0, -7).Format(time.DateOnly), date.AddDate(0, 0, 7).Format(time.DateOnly), date.Format(time.DateOnly)
	coverage := map[[2]string]int{}
	var c PlanCheck
	for _, d := range ledger {
		if (app != "" && app != d.App) || d.Day < from || d.Day > to || d.Day == day {
			continue
		}
		coverage[[2]string{d.App, d.Source}]++
		if d.Day < day {
			c.Before += d.Revenue
		} else {
			c.After += d.Revenue
		}
	}
	for _, count := range coverage {
		if count != 14 {
			return PlanCheck{}, false
		}
	}
	return PlanCheck{Before: cents(c.Before), After: cents(c.After)}, len(coverage) > 0
}
