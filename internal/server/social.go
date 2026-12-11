package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

const (
	defaultSocialDays = 30
	maxSocialDays     = 365
)

// handleSocial answers GET /api/social?days=N&app=<product>: personal-brand
// profile standings, daily follower/impression curves, top posts, and
// platform monetization progress over the trailing N days (ending today UTC).
func (s *Server) handleSocial(w http.ResponseWriter, r *http.Request) {
	days := defaultSocialDays
	if v := strings.TrimSpace(r.URL.Query().Get("days")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "days must be a whole number"})
			return
		}
		days = min(max(n, 1), maxSocialDays)
	}

	now := time.Now().UTC()
	today := core.DayOf(now)
	from := core.DayOf(now.AddDate(0, 0, -(days - 1)))

	rep, err := s.scoped(r).Social(r.Context(), from, today)
	if err != nil {
		s.fail(w, "social", err)
		return
	}
	rep.DisplayCurrency = s.displayCurrency()
	writeJSON(w, http.StatusOK, rep)
}
