package server_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/nickhirras/loot/internal/core"
)

func readProductHealth(t *testing.T, h *harness, app string) []any {
	t.Helper()
	r, data := h.get(t, "/api/product-health?app="+app)
	if r.StatusCode != 200 {
		t.Fatalf("status %d: %v", r.StatusCode, data)
	}
	encoded, _ := json.Marshal(data)
	if strings.Contains(string(encoded), "private_example") {
		t.Fatal("property metadata leaked")
	}
	return data["products"].([]any)
}

func TestProductHealthEngagement(t *testing.T) {
	h := newHarness(t, false)
	for _, bad := range []string{`"new_users":3`, `"new_users":20`, `"previous_active_28d":24`, `"inactive_28d":3`, `"previous_active_28d":10,"inactive_28d":11`, `"features":{"":2}`, `"features":{"share":12}`, `"features":{"share":-1}`} {
		resp, _ := h.post(t, "/api/usage", fmt.Sprintf(`{"app":"A","day":"%s","active":10,"activated":4,"engagement":{%s}}`, briefDay(1), bad))
		if resp.StatusCode != 400 {
			t.Fatal("accepted", bad)
		}
	}
	for age := 1; age <= 56; age++ {
		activated := 4
		if age > 28 {
			activated = 6
		}
		resp, data := h.post(t, "/api/usage", fmt.Sprintf(`{"app":"A","day":"%s","active":20,"activated":%d,"cohort":20,"retained":5,"engagement":{"new_users":10,"features":{"share":0},"previous_active_28d":130,"inactive_28d":15}}`, briefDay(age), activated))
		if resp.StatusCode != 200 {
			t.Fatal(data)
		}
	}
	if len(readProductHealth(t, h, "B")) != 0 {
		t.Fatal("scope")
	}
	p := readProductHealth(t, h, "A")[0].(map[string]any)
	a := p["activation"].(map[string]any)
	if p["next"] != "activation" || a["base"] != float64(280) || a["count"] != float64(112) || a["previous"] != float64(60) || p["retention"].(map[string]any)["count"] != float64(140) || p["inactivity"].(map[string]any)["count"] != float64(15) || p["features"].([]any)[0].(map[string]any)["users"] != float64(0) {
		t.Fatalf("unexpected report: %v", p)
	}
	resp, _ := h.post(t, "/api/usage", fmt.Sprintf(`{"app":"A","day":"%s","active":45}`, briefDay(1)))
	if resp.StatusCode != 200 {
		t.Fatal(resp.Status)
	}
	p = readProductHealth(t, h, "")[0].(map[string]any)
	if p["activation"].(map[string]any)["previous"] != nil || len(p["features"].([]any)) != 0 {
		t.Fatal("incomplete coverage or correction ignored", p)
	}
}

func TestProductHealthComparableActivity(t *testing.T) {
	h := newHarness(t, false)
	payload := []byte(`{"property_id":"private_example","window_days":28,"feature_usage":{"active":17,"features":{"share":3}}}`)
	for _, e := range []core.Event{
		{App: "A", Source: "googleanalytics", Kind: core.KindAudience, Day: briefDay(1), Quantity: 130, Payload: payload},
		{App: "A", Source: "googleanalytics", Kind: core.KindAudience, Day: briefDay(1), Quantity: 100, Country: "CA", Payload: payload},
		{App: "A", Source: "googleanalytics", Kind: core.KindAudience, Day: briefDay(29), Quantity: 200, Payload: payload},
		{App: "A", Source: "googleanalytics", Kind: core.KindAudience, Day: briefDay(0), Quantity: 999, Payload: payload},
		{App: "B", Source: "googleanalytics", Kind: core.KindAudience, Day: briefDay(1), Quantity: 23, Payload: payload},
		{App: "B", Source: "googleanalytics", Kind: core.KindAudience, Day: briefDay(29), Quantity: 102, Payload: []byte(`{"property_id":"private_example","window_days":7}`)},
		{App: "C", Source: "googleanalytics", Kind: core.KindAudience, Day: briefDay(16), Quantity: 999, Payload: payload},
	} {
		insertBrief(t, h, e)
	}
	all := readProductHealth(t, h, "")
	if len(all) != 2 {
		t.Fatal(all)
	}
	p := all[0].(map[string]any)
	row := p["activity"].([]any)[0].(map[string]any)
	if p["next"] != "activity" || row["count"] != float64(130) || row["previous"] != float64(200) || p["features"].([]any)[0].(map[string]any)["active"] != float64(17) {
		t.Fatal(p)
	}
	apps := readProductHealth(t, h, "B")
	if len(apps) != 1 || apps[0].(map[string]any)["activity"].([]any)[0].(map[string]any)["previous"] != nil {
		t.Fatal("compared unlike windows", apps)
	}
}
