package server_test

import (
	"fmt"
	"github.com/nickhirras/loot/internal/core"
	"net/http"
	"testing"
)

func TestPlanLifecycle(t *testing.T) {
	h := newHarness(t, false)
	for _, body := range []string{
		`{"title":"Bad","day":"2026-01-01","kind":"expense","amount":-2}`,
		`{"title":"Bad","day":"yesterday","kind":"note"}`,
		`{"title":"Bad","day":"2026-01-01","kind":"unknown"}`,
	} {
		if r, _ := h.post(t, "/api/plan", body); r.StatusCode != 400 {
			t.Fatalf("unexpected status %d", r.StatusCode)
		}
	}
	day := briefDay(12)
	for j := 5; j <= 19; j++ {
		for _, app := range []string{"Alpha", "Beta"} {
			money := 10.
			if j < 12 {
				money = 20
			}
			if j == 12 || app == "Beta" {
				money = 1000
			}
			insertBrief(t, h, core.Event{App: app, Day: briefDay(j), Kind: "sale", Source: "appstore", IsLedger: true, Quantity: 1, AmountBase: money})
		}
	}
	r, created := h.post(t, "/api/plan", fmt.Sprintf(`{"app":"Alpha","day":"%s","title":"Test","kind":"experiment"}`, day))
	if r.StatusCode != 200 {
		t.Fatal(created)
	}
	id := fmt.Sprint(created["id"])
	_, other := h.get(t, "/api/plan?app=Beta")
	if len(other["items"].([]any)) != 0 {
		t.Fatal("cross-scope item")
	}
	_, all := h.get(t, "/api/plan")
	check := all["checks"].(map[string]any)[id].(map[string]any)
	if check["before"] != 70. || check["after"] != 140. {
		t.Fatal(check)
	}
	r, _ = h.post(t, "/api/plan", fmt.Sprintf(`{"id":%s,"app":"Alpha","day":"%s","title":"Test","kind":"experiment","done":true,"outcome":"Done"}`, id, day))
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	_, got := h.get(t, "/api/plan?app=Alpha")
	if got["items"].([]any)[0].(map[string]any)["outcome"] != "Done" {
		t.Fatal(got)
	}
	req, err := http.NewRequest("DELETE", h.srv.URL+"/api/plan/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err = h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != 204 {
		t.Fatal(r.StatusCode)
	}
	_, got = h.get(t, "/api/plan")
	if len(got["items"].([]any)) != 0 {
		t.Fatal("still exists")
	}
}

func TestAutomaticReleaseTimeline(t *testing.T) {
	h := newHarness(t, false)
	for _, app := range []string{"Alpha", "Beta"} {
		insertBrief(t, h, core.Event{App: app, Source: "github", Kind: "release", Day: briefDay(10), Payload: []byte(`{"tag":"v1.2","name":"private_example"}`)})
		insertBrief(t, h, core.Event{App: app, Source: "github", Kind: "release", Day: briefDay(9), Payload: []byte(`{"tag":"v2-beta","prerelease":true}`)})
	}
	for day := 3; day <= 17; day++ {
		insertBrief(t, h, core.Event{App: "Alpha", Source: "appstore", Kind: "sale", Day: briefDay(day), IsLedger: true, AmountBase: 2, Quantity: 1})
	}
	_, plan := h.get(t, "/api/plan?app=Alpha")
	items := plan["items"].([]any)
	if len(items) != 1 {
		t.Fatal(items)
	}
	release := items[0].(map[string]any)
	if release["id"].(float64) >= 0 || release["title"] != "v1.2" || release["app"] != "Alpha" {
		t.Fatal(release)
	}
	id := fmt.Sprint(release["id"])
	check := plan["checks"].(map[string]any)[id].(map[string]any)
	if check["before"] != 14. || check["after"] != 14. {
		t.Fatal(check)
	}
}

func TestExperimentMetricAPI(t *testing.T) {
	h := newHarness(t, false)
	day := briefDay(2)
	for _, extra := range []string{`"metric":"unsupported"`, `"metric":"active"`} {
		r, _ := h.post(t, "/api/plan", fmt.Sprintf(`{"day":"%s","title":"Test","kind":"experiment",%s}`, day, extra))
		if r.StatusCode != 400 {
			t.Fatal(r.StatusCode)
		}
	}
	r, created := h.post(t, "/api/plan", fmt.Sprintf(`{"day":"%s","title":"Test","app":"Alpha","kind":"experiment","metric":"active"}`, day))
	if r.StatusCode != 200 {
		t.Fatal(created)
	}
	_, plan := h.get(t, "/api/plan?app=Alpha")
	if plan["items"].([]any)[0].(map[string]any)["metric"] != "active" {
		t.Fatal(plan)
	}
	review := plan["reviews"].(map[string]any)[fmt.Sprint(created["id"])].(map[string]any)
	if review["status"] != "pending" || len(plan["checks"].(map[string]any)) != 0 {
		t.Fatal(review)
	}
}

func TestExpenseRoundTripAndPaidExperiment(t *testing.T) {
	h := newHarness(t, false)
	r, body := h.post(t, "/api/plan", fmt.Sprintf(`{"app":"A","day":"%s","title":"Hosting","kind":"expense","amount":9.99}`, briefDay(1)))
	if r.StatusCode != 200 || body["amount"] != 9.99 || body["currency"] != "USD" {
		t.Fatal(body)
	}
	for age := 1; age <= 15; age++ {
		insertBrief(t, h, core.Event{App: "A", Source: "appstore", Day: briefDay(age), Kind: "iap", Quantity: 1, AmountBase: 4, IsLedger: true})
	}
	insertBrief(t, h, core.Event{App: "A", Source: "appstore", Day: briefDay(1), Kind: "iap", Quantity: 24, IsLedger: true})
	_, e := h.post(t, "/api/plan", fmt.Sprintf(`{"app":"A","day":"%s","title":"Offer","kind":"experiment","metric":"units"}`, briefDay(8)))
	_, p := h.get(t, "/api/plan?app=A")
	check := p["checks"].(map[string]any)[fmt.Sprint(e["id"])].(map[string]any)
	if len(p["items"].([]any)) != 2 || check["before"] != 7. || check["after"] != 7. {
		t.Fatal(p)
	}
}
