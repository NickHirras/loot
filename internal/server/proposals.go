package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nickhirras/loot/internal/store"
)

func (s *Server) registerProposals(mux *http.ServeMux, auth *authRuntime) {
	mux.HandleFunc("GET /api/proposals", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.Store.Proposals(r.Context())
		if err != nil {
			s.fail(w, "proposals", err)
			return
		}
		if r.URL.Query().Get("summary") == "1" {
			writeJSON(w, 200, map[string]int{"pending": len(items)})
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})
	mux.HandleFunc("POST /api/proposals", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ App, Title, Note, Metric string }
		if !readPlanning(w, r, &in) {
			return
		}
		p := store.Proposal{App: strings.TrimSpace(in.App), Title: strings.TrimSpace(in.Title), Note: strings.TrimSpace(in.Note), Metric: in.Metric, Created: time.Now().UTC().Format(time.DateOnly)}
		if p.Title == "" || p.Note == "" || utf8.RuneCountInString(p.Title) > 150 || utf8.RuneCountInString(p.Note) > 2000 || len(p.App) > 256 ||
			!(p.Metric == "units" || p.Metric == "revenue" || p.Metric == "refunds" || p.Metric == "active" && p.App != "") {
			writeJSON(w, 400, map[string]string{"error": "Provide a short experiment title, supporting evidence and a valid metric. Daily activity needs a product."})
			return
		}
		id, err := s.Store.Propose(r.Context(), p)
		if errors.Is(err, store.ErrProposalLimit) {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			s.fail(w, "propose", err)
			return
		}
		writeJSON(w, 201, map[string]any{"pending": true, "id": id})
	})
	mux.HandleFunc("POST /api/proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		// MCP never receives this tool. On a protected instance a token cannot
		// act as the website owner, even if it permits other writes.
		if extractAPIToken(r) != "" || auth.enabled() && !auth.hasValidSession(r) || r.Header.Get("Origin") == "" || !sameOriginRequest(r) {
			writeJSON(w, 403, map[string]string{"error": "Review proposals in the Loot website"})
			return
		}
		var in struct{ Decision string }
		if !readPlanning(w, r, &in) {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 || in.Decision != "approve" && in.Decision != "dismiss" {
			writeJSON(w, 400, map[string]string{"error": "Choose approve or dismiss"})
			return
		}
		saved, err := s.Store.DecideProposal(r.Context(), id, in.Decision == "approve", time.Now().UTC().Format(time.DateOnly), s.displayCurrency())
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, 409, map[string]string{"error": "This proposal is no longer pending"})
			return
		}
		if err != nil {
			s.fail(w, "review proposal", err)
			return
		}
		writeJSON(w, 200, map[string]int64{"plan_id": saved})
	})
}

func (s *Server) seedProposal(ctx context.Context) error {
	const key = "demo-experiment-proposal-v1"
	if done, err := s.Store.GetSourceState(ctx, key); err != nil || done != nil {
		return err
	}
	_, err := s.Store.Propose(ctx, store.Proposal{App: "Lumen Notes", Title: "Test a visible sync status", Note: "Sync keeps coming up in recent reviews. Show when notes last synced, then check whether daily activity rises over the next week.", Metric: "active", Created: time.Now().UTC().Format(time.DateOnly)})
	if err != nil && !errors.Is(err, store.ErrProposalLimit) {
		return err
	}
	return s.Store.SetSourceState(ctx, key, []byte("1"))
}
