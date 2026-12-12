package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProposalApproval(t *testing.T) {
	s := radarTestServer(t, false)
	ctx := t.Context()
	h := s.Handler()
	post := func(path, body, origin, token string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://localhost/api/proposals"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body)
		}
	}
	const proposed = `{"app":"Journal","metric":"active","title":"Remove a step","note":"Review feedback"}`
	const approve = `{"decision":"approve"}`
	const local = "http://localhost"
	post("", proposed, "", "", 201)
	post("", proposed, "", "", 409)
	post("", strings.Replace(proposed, "Journal", "", 1), "", "", 400)
	post("/1", approve, "", "", 403)
	post("/1", approve, "https://elsewhere.test", "", 403)
	post("/1", approve, local, "agent", 403)
	post("/1", `{"decision":"approve","note":"replacement"}`, local, "", 400)
	items, err := s.Store.PlanItems(ctx, "", "", "")
	if err != nil || len(items) != 0 {
		t.Fatalf("experiment started without approval: %v %+v", err, items)
	}
	post("/1", approve, local, "", 200)
	post("/1", approve, local, "", 409)
	post("", proposed, "", "", 201)
	pending, err := s.Store.Proposals(ctx)
	if err != nil || len(pending) != 1 || pending[0].ID <= 1 {
		t.Fatalf("unexpected pending %+v %v", pending, err)
	}
	if _, err := s.Store.DecideProposal(ctx, pending[0].ID, false, "", ""); err != nil {
		t.Fatal(err)
	}
	items, err = s.Store.PlanItems(ctx, "Journal", "", "")
	if err != nil || len(items) != 1 || items[0].Kind != "experiment" || items[0].Metric != "active" || items[0].Note != "Review feedback" {
		t.Fatalf("unexpected plan: %v %+v", err, items)
	}
}
