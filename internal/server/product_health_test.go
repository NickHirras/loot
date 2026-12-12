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
	if p["retention"].(map[string]any)["days"] != 27. || p["activation"].(map[string]any)["previous"] != nil || len(p["features"].([]any)) != 0 {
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

func TestProductHealthOptionalCohorts(t *testing.T) {
	h := newHarness(t, false)
	post := func(age int, fields string, want int) {
		t.Helper()
		r, body := h.post(t, "/api/usage", fmt.Sprintf(`{"app":"A","day":"%s","active":20,"cohort":8,"retained":1,"engagement":{%s}}`, briefDay(age), fields))
		if r.StatusCode != want {
			t.Fatalf("status %d for %s: %v", r.StatusCode, fields, body)
		}
	}
	for _, bad := range []string{
		`"cohort_1":10`, `"retained_30":1`, `"cohort_30":10,"retained_30":11`,
		`"cohort_1":40,"retained_1":21`, `"paywall_viewers":3`, `"paywall_viewers":2,"paywall_payers":3`,
		`"paywall_viewers":21,"paywall_payers":0`, `"first_payers":-1`, `"first_payers":21`,
		`"first_payers":0,"paywall_viewers":5,"paywall_payers":1`,
	} {
		post(1, bad, 400)
	}
	post(29, `"first_payers":17`, 200)
	post(2, `"cohort_1":30,"retained_1":4,"cohort_30":20,"retained_30":0,"first_payers":2,"paywall_viewers":5,"paywall_payers":1`, 200)
	post(1, `"cohort_1":10,"retained_1":5,"first_payers":0,"paywall_viewers":10,"paywall_payers":0`, 200)
	p := readProductHealth(t, h, "A")[0].(map[string]any)
	for key, want := range map[string][3]float64{"retention_1": {9, 40, 2}, "retention": {2, 16, 2}, "retention_30": {0, 20, 1}, "paywall": {1, 15, 2}} {
		got := p[key].(map[string]any)
		if got["count"] != want[0] || got["base"] != want[1] || got["days"] != want[2] || got["previous"] != nil {
			t.Fatalf("%s: %v", key, got)
		}
	}
	if p["first_payers"] != 2. || p["payer_days"] != 2. {
		t.Fatal(p)
	}
	u := readBrief(t, h, "A").Total.Usage
	if u == nil || u.FirstPayers == nil || *u.FirstPayers != 2 || u.PayerDays != 2 {
		t.Fatal(u)
	}
	post(2, "", 200)
	p = readProductHealth(t, h, "A")[0].(map[string]any)
	if p["first_payers"] != 0. || p["payer_days"] != 1. || p["retention_30"].(map[string]any)["days"] != 0. {
		t.Fatal(p)
	}
	post(1, "", 200)
	p = readProductHealth(t, h, "A")[0].(map[string]any)
	if p["first_payers"] != nil || p["payer_days"] != 0. {
		t.Fatal(p)
	}
}
