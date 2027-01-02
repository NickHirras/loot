// Package server exposes Loot over HTTP: the JSON API, the websocket drop
// stream, source webhooks, and the embedded single-page app.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nickhirras/loot/internal/bosses"
	"github.com/nickhirras/loot/internal/bus"
	"github.com/nickhirras/loot/internal/codex"
	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/mysteries"
	"github.com/nickhirras/loot/internal/pipeline"
	"github.com/nickhirras/loot/internal/quests"
	"github.com/nickhirras/loot/internal/rules"
	"github.com/nickhirras/loot/internal/store"
)

// Server holds everything the HTTP layer needs.
type Server struct {
	Cfg      config.Config
	Store    *store.Store
	Bus      *bus.Bus
	Pipeline *pipeline.Pipeline
	Sources  []core.Source
	Static   fs.FS
	Logger   *slog.Logger
	Version  string

	// Quests and Mysteries are optional: without them the endpoints answer
	// empty rather than 404, so a UI built against them never has to ask
	// whether this server has Quest 5 in it.
	Quests    *quests.Service
	Mysteries *mysteries.Service
	// Codex is optional in the same way: without it /api/codex answers an
	// empty wall rather than 404.
	Codex *codex.Service
	// Bosses is optional too: without it /api/bosses answers "peace in the
	// realm" rather than 404.
	Bosses *bosses.Service
	// Rules is the same engine the pipeline classifies with. The API borrows
	// it read-only, to re-render a drop's sentence in the reader's language on
	// the way out; without it every response is the stored English. See
	// lang.go.
	Rules *rules.Engine

	// index is the app shell with the configured language stamped into it,
	// built once by indexBytes(); see spa.go.
	indexOnce sync.Once
	index     []byte

	// hearth memoizes the globe aggregate; see hearth.go.
	hearth hearthCache
	// codex memoizes the trophy wall; see codex.go.
	codex codexCache
	// bosses memoizes the boss board; see bosses.go.
	bosses bossCache
}

// New returns a server.
func New(cfg config.Config, st *store.Store, b *bus.Bus, p *pipeline.Pipeline, sources []core.Source, static fs.FS, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{Cfg: cfg, Store: st, Bus: b, Pipeline: p, Sources: sources, Static: static, Logger: log}
}

// Handler builds the router. Routing uses net/http's Go 1.22 method+pattern
// matching, so Loot needs no third-party router.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	authRT := s.buildAuthRuntime()

	mux.HandleFunc("GET /login", s.handleLoginGet(authRT))
	mux.HandleFunc("POST /login", s.handleLoginPost(authRT))
	mux.HandleFunc("POST /logout", s.handleLogout(authRT))
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus(authRT))
	mux.HandleFunc("GET /api/healthz", s.handleHealth)
	mux.HandleFunc("GET /api/report", s.handleReport)
	mux.HandleFunc("GET /api/brief", s.handleBrief)
	s.registerPlan(mux)
	mux.HandleFunc("GET /api/weekly", s.handleWeekly)
	s.registerProposals(mux, authRT)
	s.registerNotifications(mux)
	mux.HandleFunc("GET /api/coverage", s.handleCoverage)
	mux.HandleFunc("GET /api/product-health", s.handleProductHealth)
	mux.HandleFunc("GET /api/subscription-health", s.handleSubscriptionHealth)
	mux.HandleFunc("GET /api/acquisition", s.handleAcquisition)
	mux.HandleFunc("POST /api/acquisition", s.putAcquisition)
	s.registerRadar(mux)
	s.registerAI(mux)
	mux.HandleFunc("GET /api/drops", s.handleDrops)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	mux.HandleFunc("GET /api/sources", s.handleSources)
	mux.HandleFunc("GET /api/apps", s.handleApps)
	mux.HandleFunc("GET /api/vault/summary", s.handleVaultSummary)
	mux.HandleFunc("GET /api/funnel", s.handleFunnel)
	mux.HandleFunc("GET /api/social", s.handleSocial)
	mux.HandleFunc("GET /api/hearth", s.handleHearth)
	mux.HandleFunc("GET /api/hearth/trend", s.handleHearthTrend)
	mux.HandleFunc("GET /api/reviews", s.handleReviews)
	mux.HandleFunc("GET /api/chest", s.handleChest)
	mux.HandleFunc("POST /api/chest/open", s.handleChestOpen)
	mux.HandleFunc("GET /api/quests", s.handleQuests)
	mux.HandleFunc("POST /api/quests", s.handleQuestCreate)
	mux.HandleFunc("DELETE /api/quests/{id}", s.handleQuestDelete)
	mux.HandleFunc("GET /api/mysteries", s.handleMysteries)
	mux.HandleFunc("POST /api/mysteries/{id}/solve", s.handleMysterySolve)
	mux.HandleFunc("POST /api/mysteries/{id}/dismiss", s.handleMysteryDismiss)
	mux.HandleFunc("GET /api/bosses", s.handleBosses)
	mux.HandleFunc("POST /api/bosses/{id}/slay", s.handleBossSlay)
	mux.HandleFunc("GET /api/codex", s.handleCodex)
	mux.HandleFunc("GET /api/recap", s.handleRecap)
	mux.HandleFunc("GET /ws", s.handleWS)
	// Method-scoped so it does not collide with the catch-all SPA route below.
	mux.HandleFunc("POST /hooks/{source}", s.handleWebhook)

	if s.Cfg.Dev.Enabled {
		mux.HandleFunc("POST /api/dev/fake", s.handleDevFake)
	}

	mux.Handle("GET /", s.spaHandler())

	return logRequests(s.Logger, s.authMiddleware(authRT, mux))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "time": time.Now().UTC()})
}

func (s *Server) handleDrops(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	// Clamp here, with the same rule the store uses, because next_before is
	// decided by comparing the page against the limit: asking for 1000 got a
	// page of 500, which never equalled 1000, so the cursor was never issued
	// and the feed simply stopped at the first page.
	limit = store.ClampDropLimit(limit)
	before := r.URL.Query().Get("before")

	// Drops waiting in an unopened chest are deliberately absent: the feed is
	// the "already happened" list, and a chest has not happened yet.
	//
	// `?app=` narrows the feed to one product *plus* Loot's own realm-wide
	// drops — an achievement is about the whole hoard, and hiding it because
	// you were looking at one app would be hiding your own news from you.
	drops, err := s.scoped(r).ListDrops(r.Context(), store.DropQuery{Limit: limit, Before: before})
	if err != nil {
		s.fail(w, "list drops", err)
		return
	}

	// Titles are stored in the language they were minted in and re-rendered
	// per reader; nothing here is cached, so the page is rewritten in place.
	s.localizeDrops(r, s.requestLang(r), drops)
	// And where each drop came from, worked out from the event rather than
	// read back from a column; see links.go.
	s.linkDrops(drops)

	next := ""
	if len(drops) == limit && len(drops) > 0 {
		next = drops[len(drops)-1].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"drops": drops, "next_before": next})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	scope := scopeOf(r)
	scoped := s.scoped(r)

	st, err := scoped.Stats(r.Context())
	if err != nil {
		s.fail(w, "stats", err)
		return
	}
	// Two counts the header needs on every page: what is still unexplained,
	// and how much is running. Both are one indexed COUNT.
	openMysteries, err := s.countOpenMysteries(r.Context(), scope)
	if err != nil {
		s.fail(w, "stats", err)
		return
	}
	// Every active row, closed windows included: the badge should agree with
	// the board beside it, and the board lists a quest until expiry retires it.
	activeQuests, err := scoped.CountActiveQuests(r.Context(), "", "")
	if err != nil {
		s.fail(w, "stats", err)
		return
	}
	// And one the Quests tab needs so its badge can turn red before the board
	// itself has been fetched: how many monsters are still standing.
	aliveBosses, err := s.countAliveBosses(r.Context(), scope)
	if err != nil {
		s.fail(w, "stats", err)
		return
	}

	// The selector's own options travel with every stats read, so the header
	// can draw the scope picker from the response it already makes rather
	// than from a second request on every page load.
	pairs, err := s.Store.ProductPairs(r.Context())
	if err != nil {
		s.fail(w, "stats", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_drops":      st.TotalDrops,
		"total_events":     st.TotalEvents,
		"total_xp":         st.TotalXP,
		"by_rarity":        st.ByRarity,
		"by_source":        st.BySource,
		"countries":        st.Countries,
		"countries_count":  st.CountriesCount,
		"unrevealed_count": st.UnrevealedCount,
		"chest_dates":      st.ChestDates,
		"open_mysteries":   openMysteries,
		"active_quests":    activeQuests,
		"bosses_alive":     aliveBosses,
		"display_currency": s.displayCurrency(),
		// The language the dashboard was configured with, or "" when each
		// reader's browser decides. The frontend resolves its own locale and
		// reads this from the app shell instead; it travels here so a client
		// that never sees the shell (a script, a future native app) can ask.
		"language": strings.TrimSpace(s.Cfg.Language),
		// apps is every product this Loot could be scoped to, and app the one
		// it currently is. Both are always present, empty scope included.
		"apps": s.knownProducts(pairs),
		"app":  scope,
		"dev":  s.Cfg.Dev.Enabled,
		// demo tells the dashboard to wear its "synthetic data" pill, so
		// nobody mistakes a demo for their own numbers.
		"demo":      s.Cfg.Demo.Enabled,
		"auth":      s.Cfg.Auth.Configured(),
		"version":   s.Version,
		"listeners": s.Bus.Subscribers(),
	})
}

// sourceInfo is one row of GET /api/sources.
type sourceInfo struct {
	Name           string     `json:"name"`
	Mode           string     `json:"mode"` // "poll" or "webhook"
	PollInterval   string     `json:"poll_interval,omitempty"`
	LastPollAt     *time.Time `json:"last_poll_at"`
	LastError      string     `json:"last_error"`
	TokenWarning   string     `json:"token_warning,omitempty"`
	TokenExpiresAt *time.Time `json:"token_expires_at,omitempty"`
	Events         int        `json:"events"`
}

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	out, err := s.collectSourceInfos(r.Context())
	if err != nil {
		s.fail(w, "source states", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": out})
}

// handleWebhook dispatches POST /hooks/{source} to the matching source's
// WebhookHandler, handing it an emit func wired to the same pipeline that
// polled events go through.
func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("source")

	var handler core.WebhookHandler
	for _, src := range s.Sources {
		if !strings.EqualFold(src.Name(), name) {
			continue
		}
		h, ok := src.(core.WebhookHandler)
		if !ok {
			http.Error(w, "source does not accept webhooks", http.StatusNotFound)
			return
		}
		handler = h
		break
	}
	if handler == nil {
		http.Error(w, "unknown source", http.StatusNotFound)
		return
	}

	ctx := r.Context()
	emit := func(ev core.Event) {
		if _, err := s.Pipeline.Ingest(ctx, ev); err != nil {
			s.Logger.Error("webhook ingest failed", "source", name, "error", err)
		}
	}
	handler.HandleWebhook(w, r, emit)
}

// devFakeRequest is the body of POST /api/dev/fake.
type devFakeRequest struct {
	// Rarity picks the synthetic drop's rarity; the default rules map
	// source=dev + kind=<rarity> straight onto it.
	Rarity string `json:"rarity"`
	// Kind overrides the event kind. "sales_day" builds a realistic ledger
	// summary event instead, so the chest and the vault can be exercised
	// without an App Store account.
	Kind     string  `json:"kind"`
	App      string  `json:"app"`
	Country  string  `json:"country"`
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Quantity int     `json:"quantity"`
	// Day overrides the business day (YYYY-MM-DD), which is also the chest the
	// drop lands in.
	Day string `json:"day"`
	// Chest asks for the drop to be held for the daily chest.
	Chest bool `json:"chest"`
	// Silent stores the event without minting any drop at all.
	Silent bool `json:"silent"`
}

// handleDevFake emits a synthetic event whose kind is the requested rarity.
// The default rules map source=dev + kind=<rarity> straight onto that rarity,
// so fake drops travel the real pipeline instead of bypassing it. Pass
// kind=sales_day for a ledger-shaped day summary, and chest=true to have the
// drop held for a daily chest.
func (s *Server) handleDevFake(w http.ResponseWriter, r *http.Request) {
	var req devFakeRequest
	if r.Body != nil {
		// An empty body is fine; query params can carry everything instead.
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	}
	q := r.URL.Query()
	if v := q.Get("rarity"); v != "" {
		req.Rarity = v
	}
	if v := q.Get("kind"); v != "" {
		req.Kind = v
	}
	if v := q.Get("country"); v != "" {
		req.Country = v
	}
	if v := q.Get("currency"); v != "" {
		req.Currency = v
	}
	if v := q.Get("day"); v != "" {
		req.Day = v
	}
	if v := q.Get("amount"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			req.Amount = f
		}
	}
	if v := q.Get("quantity"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			req.Quantity = n
		}
	}
	if v := q.Get("chest"); v != "" {
		req.Chest = truthy(v)
	}
	if v := q.Get("silent"); v != "" {
		req.Silent = truthy(v)
	}

	rarity := core.Rarity(strings.ToLower(strings.TrimSpace(req.Rarity)))
	if rarity == "" {
		rarity = core.Common
	}
	if !rarity.Valid() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown rarity " + string(rarity)})
		return
	}

	app := req.App
	if app == "" {
		app = "com.example.loot"
	}
	if req.Day != "" {
		if _, err := time.Parse(core.DayLayout, req.Day); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "day must be YYYY-MM-DD"})
			return
		}
	}
	now := time.Now().UTC()

	ev := core.Event{
		ID:         core.NewID(),
		Source:     "dev",
		Kind:       string(rarity),
		App:        app,
		OccurredAt: now,
		ObservedAt: now,
		Day:        req.Day,
		Country:    strings.ToUpper(strings.TrimSpace(req.Country)),
		Amount:     req.Amount,
		Currency:   strings.ToUpper(strings.TrimSpace(req.Currency)),
		Quantity:   req.Quantity,
		// Unique per request: firing the same button twice should produce two
		// drops, unlike a real webhook retry.
		DedupeKey: "dev:" + core.NewID(),
		IsLedger:  false,
		Silent:    req.Silent,
		Chest:     req.Chest,
		Payload:   json.RawMessage(`{"synthetic":true}`),
	}

	isSalesDay := strings.EqualFold(strings.TrimSpace(req.Kind), "sales_day")
	if isSalesDay {
		devSalesDay(&ev, req)
	} else if k := strings.TrimSpace(req.Kind); k != "" {
		ev.Kind = k
	}

	// Normalizing before ingest means the echoed event shows the business day
	// and base amount that were actually stored.
	s.Pipeline.Normalize(&ev)

	if isSalesDay {
		// Imitate a real ledger source properly: the silent detail row is what
		// the vault sums, and the summary is what the chest shows.
		row := ev
		row.ID = core.NewID()
		row.Kind = "sale"
		row.IsLedger = true
		row.Silent = true
		row.Chest = false
		row.DedupeKey = "dev:row:" + core.NewID()
		if _, err := s.Pipeline.Ingest(r.Context(), row); err != nil {
			s.fail(w, "dev fake row", err)
			return
		}
	}

	drop, err := s.Pipeline.Ingest(r.Context(), ev)
	if err != nil {
		s.fail(w, "dev fake", err)
		return
	}
	// The echoed drop is the same shape the feed gets, link included — a
	// silent event mints no drop at all, hence the nil check.
	if drop != nil {
		drop.Link = s.linkFor(ev)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "drop": drop, "event": ev})
}

// devSalesDay reshapes a fake event into what a ledger source would emit for a
// completed sales day: a non-silent, chest-bound summary with a real
// core.SalesDaySummary payload.
func devSalesDay(ev *core.Event, req devFakeRequest) {
	ev.Kind = "sales_day"
	ev.IsLedger = true
	ev.Source = "dev"
	if !req.Silent {
		ev.Chest = true
	}
	if ev.Quantity == 0 {
		ev.Quantity = 42
	}
	if ev.Amount == 0 {
		ev.Amount = 128.5
	}
	if ev.Currency == "" {
		ev.Currency = "USD"
	}

	summary := core.SalesDaySummary{
		Units:      ev.Quantity,
		Refunds:    ev.Quantity / 20,
		Proceeds:   ev.Amount,
		Currency:   ev.Currency,
		Countries:  3,
		TopCountry: ev.Country,
		BySKU: map[string]core.SKUTotals{
			"pro_monthly": {Units: ev.Quantity, Proceeds: ev.Amount},
		},
	}
	if summary.TopCountry == "" {
		summary.TopCountry = "US"
	}
	if payload, err := json.Marshal(summary); err == nil {
		ev.Payload = payload
	}
}

// truthy parses the loose booleans that query strings carry.
func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "y":
		return true
	}
	return false
}

func (s *Server) fail(w http.ResponseWriter, what string, err error) {
	s.Logger.Error(what+" failed", "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": what + " failed"})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		slog.Debug("write json", "error", err)
	}
}

// logRequests logs non-static requests at debug level and errors at warn.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		if rec.status >= 400 {
			log.Warn("http", "method", r.Method, "path", r.URL.Path, "status", rec.status,
				"dur", time.Since(start).String())
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/hooks/") {
			log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", rec.status,
				"dur", time.Since(start).String())
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController (used by the websocket upgrade) reach the
// underlying writer through the wrapper.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// ListenAndServe runs the HTTP server until ctx is cancelled, then shuts down
// gracefully.
func (s *Server) ListenAndServe(ctx context.Context) error {
	srv := &http.Server{
		Addr:              s.Cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// No write timeout: the websocket stream is long-lived.
		IdleTimeout: 120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		s.Logger.Info("loot listening", "addr", s.Cfg.Listen, "dev", s.Cfg.Dev.Enabled)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
