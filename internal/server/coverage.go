package server

import (
	"net/http"
	"strconv"
	"time"
)

func (s *Server) handleCoverage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	invalid := func() {
		writeJSON(w, 400, map[string]string{"error": "Use inclusive YYYY-MM-DD dates, a nonnegative offset and a limit of 1–500."})
	}
	end := time.Now().UTC()
	var err error
	if q.Get("to") != "" {
		end, err = time.Parse(time.DateOnly, q.Get("to"))
		if err != nil {
			invalid()
			return
		}
	}
	start := end.AddDate(0, 0, -89)
	if q.Get("from") != "" {
		start, err = time.Parse(time.DateOnly, q.Get("from"))
		if err != nil || start.After(end) {
			invalid()
			return
		}
	}
	limit, offset := 100, 0
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 500 {
			invalid()
			return
		}
	}
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 {
			invalid()
			return
		}
	}
	data, err := s.scoped(r).Coverage(r.Context(), start.Format(time.DateOnly), end.Format(time.DateOnly), q.Get("report"), offset, limit)
	if err != nil {
		s.fail(w, "coverage", err)
		return
	}
	writeJSON(w, 200, data)
}
