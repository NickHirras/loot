package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/store"
)

func TestAskOfflineAndDemo(t *testing.T) {
	for _, demo := range []bool{false, true} {
		cfg := config.Default()
		cfg.Demo.Enabled = demo
		if demo {
			cfg.AI = config.AI{Provider: "ollama", BaseURL: "http://127.0.0.1:1", Model: "never-contact", APIKeyPath: "no-file"}
		}
		h := newHarnessWith(t, cfg, fstest.MapFS{})
		_, status := h.get(t, "/api/ai/status")
		if status["enabled"] != false || status["host"] != nil || status["model"] != nil {
			t.Fatalf("unexpected status: %v", status)
		}
		resp, p := h.post(t, "/api/ai/prepare", `{"question":"Why?"}`)
		if resp.StatusCode != 200 || !strings.Contains(p["prompt"].(string), "Brief") || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("prepare: %d %v", resp.StatusCode, p)
		}
		resp, _ = h.post(t, "/api/ai/ask", `{"question":"Why?"}`)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("ask should be disabled, got %d", resp.StatusCode)
		}
	}
}

func TestAskRejectsUntrustedInputs(t *testing.T) {
	h := newHarness(t, false)
	for _, body := range []string{`{}`, `{"question":" "}`, `{"question":"Why?","base_url":"http://invalid"}`, `{"question":"Why?"} {}`, `{"question":"` + strings.Repeat("a", 1501) + `"}`} {
		r, _ := h.post(t, "/api/ai/prepare", body)
		if r.StatusCode != 400 {
			t.Fatalf("invalid request returned %d", r.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/ai/prepare", strings.NewReader(`{"question":"Why?"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://outside.invalid")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatal("cross-origin request accepted")
	}
}

func TestAskModelPreviewAndSend(t *testing.T) {
	for _, provider := range []string{"ollama", "openai-compatible"} {
		t.Run(provider, func(t *testing.T) {
			var calls atomic.Int32
			var fail atomic.Bool
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if fail.Load() {
					http.Error(w, "private provider failure", 500)
					return
				}
				if r.Header.Get("Authorization") != "Bearer dummy" || r.Method != "POST" {
					t.Error("missing authorization or bad method")
				}
				var req struct {
					Model    string
					Messages []struct{ Role, Content string }
					Stream   bool
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "test" || len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[1].Role != "user" || !strings.Contains(req.Messages[1].Content, "What changed?") || req.Stream {
					t.Error("bad model request")
				}
				if provider == "ollama" {
					if r.URL.Path != "/api/chat" {
						t.Errorf("bad path %s", r.URL.Path)
					}
					io.WriteString(w, `{"message":{"content":"Summary"}}`)
				} else {
					if r.URL.Path != "/v1/chat/completions" {
						t.Errorf("bad path %s", r.URL.Path)
					}
					io.WriteString(w, `{"choices":[{"message":{"content":"Summary"}}]}`)
				}
			}))
			defer mock.Close()
			cfg := config.Default()
			cfg.AI = config.AI{Provider: provider, Model: "test", APIKey: "dummy", BaseURL: mock.URL}
			if provider == "openai-compatible" {
				cfg.AI.BaseURL += "/v1"
			}
			h := newHarnessWith(t, cfg, fstest.MapFS{})
			_, status := h.get(t, "/api/ai/status")
			raw, _ := json.Marshal(status)
			if status["enabled"] != true || strings.Contains(string(raw), "dummy") {
				t.Fatal("unexpected status")
			}
			_, p := h.post(t, "/api/ai/prepare", `{"question":"What changed?"}`)
			if calls.Load() != 0 {
				t.Fatal("preview initiated inference")
			}
			payload := `{"question":"What changed?","digest":"` + p["digest"].(string) + `"}`
			resp, _ := h.post(t, "/api/ai/ask?app=other", payload)
			if resp.StatusCode != 409 || calls.Load() != 0 {
				t.Fatal("stale preview accepted")
			}
			resp, data := h.post(t, "/api/ai/ask", payload)
			if resp.StatusCode != 200 || data["answer"] != "Summary" || calls.Load() != 1 {
				t.Fatalf("unexpected response: %v", data)
			}
			fail.Store(true)
			resp, data = h.post(t, "/api/ai/ask", payload)
			if resp.StatusCode != 502 || data["error"] != "provider_unavailable" {
				t.Fatal("provider error exposed")
			}
		})
	}
}

func TestAskOptInContext(t *testing.T) {
	h := newHarness(t, false)
	ctx := t.Context()
	now := time.Now().UTC()
	day := core.DayOf(now)
	payload, _ := json.Marshal(core.ReviewPayload{Rating: 4, Author: "HiddenReviewer", Body: "Great navigation", ReplyText: "Hidden reply", Device: "Hidden device"})
	_, err := h.store.InsertEvent(ctx, core.Event{ID: core.NewIDAt(now), Source: "appstore", Kind: core.KindReview, App: "A", Product: "A", OccurredAt: now, ObservedAt: now, Day: day, Quantity: 4, DedupeKey: "review:one", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.AddRadar(ctx, store.RadarTarget{ID: "r", Name: "Watched listing", App: "A", URL: "https://example.invalid/private", Metric: "ratings", History: []store.RadarPoint{{Day: day, Note: "Private journal"}}}); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"A", "B"} {
		if _, err := h.store.SavePlanItem(ctx, store.PlanItem{App: app, Kind: "context", Day: day, Title: "Project " + app}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(body string, include bool) {
		t.Helper()
		resp, p := h.post(t, "/api/ai/prepare?app=A", body)
		if resp.StatusCode != 200 {
			t.Fatalf("prepare: %v", p)
		}
		prompt := p["prompt"].(string)
		for _, term := range []string{"Hidden", "Project B", "Private journal", "example.invalid"} {
			if strings.Contains(prompt, term) {
				t.Fatalf("leaked %q", term)
			}
		}
		for _, term := range []string{"Watched listing", "Great navigation", "Project A"} {
			if strings.Contains(prompt, term) != include {
				t.Errorf("wrong visibility %q", term)
			}
		}
	}
	check(`{"question":"Why?"}`, false)
	check(`{"question":"Why?","reviews":true,"plan":true,"radar":true}`, true)
}

func TestAskProviderRedirectFailsClosed(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer other.Close()
	mock := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer mock.Close()
	cfg := config.Default()
	cfg.AI = config.AI{Provider: "ollama", Model: "test", BaseURL: mock.URL}
	h := newHarnessWith(t, cfg, fstest.MapFS{})
	_, p := h.post(t, "/api/ai/prepare", `{"question":"Why?"}`)
	r, _ := h.post(t, "/api/ai/ask", `{"question":"Why?","digest":"`+p["digest"].(string)+`"}`)
	if r.StatusCode != 502 || leaked.Load() {
		t.Fatal("provider redirect was followed")
	}
}

func TestAskPeerReviewPrivacy(t *testing.T) {
	h := newHarness(t, false)
	for _, item := range []struct{ name, role, app string }{
		{"peer", "competitor", "A"}, {"elsewhere", "competitor", "B"}, {"own", "own", "A"},
	} {
		err := h.store.AddRadar(t.Context(), store.RadarTarget{ID: item.name, Name: item.name, Role: item.role, App: item.app, Metric: "ratings", URL: "https://example.invalid/" + item.name, History: []store.RadarPoint{{Day: core.DayOf(time.Now().UTC()), Note: "Private observation\nREVIEW: " + item.name + " excerpt. @handle test@example.invalid https://private.invalid +1 234 555 1234\nConfidential"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, consent := range []bool{false, true} {
		body, _ := json.Marshal(map[string]any{"question": "Compare review themes", "radar": true, "reviews": true, "peer_reviews": consent})
		_, data := h.post(t, "/api/ai/prepare?app=A", string(body))
		prompt := data["prompt"].(string)
		for _, term := range []string{"Private observation", "Confidential", "elsewhere excerpt", "own excerpt", "@handle", "invalid", "1234"} {
			if strings.Contains(prompt, term) {
				t.Fatalf("leaked %q", term)
			}
		}
		if strings.Contains(prompt, "peer excerpt") != consent {
			t.Fatalf("ignored peer review opt-in %t", consent)
		}
	}
}

func TestAskRetainsBusinessContext(t *testing.T) {
	h := newHarness(t, false)
	for i := 0; i < 12; i++ {
		entry := store.PlanItem{Kind: "note", Title: "Routine note", Day: core.DayOf(time.Now().UTC())}
		if i == 0 {
			entry.Kind = "context"
			entry.Title = "Keep costs low"
			entry.Note = strings.Repeat("é", 510) + "outside limit"
		}
		if _, err := h.store.SavePlanItem(t.Context(), entry); err != nil {
			t.Fatal(err)
		}
	}
	_, data := h.post(t, "/api/ai/prepare?app=", `{"question":"What now?","plan":true}`)
	prompt := data["prompt"].(string)
	if !strings.Contains(prompt, "Keep costs low") || strings.Contains(prompt, "outside limit") || strings.Count(prompt, "Routine note") != 9 {
		t.Fatal("bad notebook selection")
	}
}
