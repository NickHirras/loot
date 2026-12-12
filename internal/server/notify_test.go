package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

func inboxRequest(t *testing.T, s *Server, path, body string, expected int) string {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, "/api/inbox"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://"+r.Host)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != expected || strings.Contains(w.Body.String(), "test-hook-secret") {
		t.Fatalf("unexpected inbox response %d %s", w.Code, w.Body)
	}
	return w.Body.String()
}

func TestInboxDemoAndReadState(t *testing.T) {
	ctx := t.Context()
	s := radarTestServer(t, true)
	t.Setenv("LOOT_INBOX_WEBHOOK_URL", "https://example.invalid/test-hook-secret")
	t.Setenv("LOOT_INBOX_WEBHOOK_DETAILS", "1")
	if err := s.seedRadar(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for range 2 {
		if err := s.inboxPass(ctx, now, true); err != nil {
			t.Fatal(err)
		}
	}
	var data struct {
		Unread   int
		Webhook  string
		Messages []store.Notification
	}
	if err := json.Unmarshal([]byte(inboxRequest(t, s, "?app=hidden", "", 200)), &data); err != nil {
		t.Fatal(err)
	}
	if data.Webhook != "demo" || len(data.Messages) != 4 || data.Unread != 4 {
		t.Fatalf("unexpected demo inbox %+v", data)
	}
	for _, n := range data.Messages {
		if !strings.HasPrefix(n.Link, "#/") || n.Delivery != "" {
			t.Fatalf("unexpected notification %+v", n)
		}
		if n.Kind == "radar" && !strings.Contains(n.Link, "app=Lumen+Notes") {
			t.Fatalf("lost Radar scope %+v", n)
		}
	}
	check := func(want int) {
		t.Helper()
		if got := strings.TrimSpace(inboxRequest(t, s, "?summary=1", "", 200)); got != `{"unread":`+strconv.Itoa(want)+"}" {
			t.Fatal(got)
		}
	}
	inboxRequest(t, s, "/read", `{"id":1,"read":true}`, 204)
	check(3)
	inboxRequest(t, s, "/read", `{"id":1,"read":false}`, 204)
	check(4)
	inboxRequest(t, s, "/read", `{"through":3,"read":true}`, 204)
	check(1)
	inboxRequest(t, s, "/read", `{"through":3,"read":false}`, 400)
	inboxRequest(t, s, "/read", `{"id":1,"through":3,"read":true}`, 400)
	inboxRequest(t, s, "/read", `{"id":1}`, 400)
	inboxRequest(t, s, "/settings", `{"time":"08:00","zone":"UTC","webhook":true}`, 400)
	inboxRequest(t, s, "/settings", `{"time":"08:00","zone":"UTC","url":"https://example.invalid"}`, 400)
	check(1)
}

func TestInboxScheduleDSTAndDisabled(t *testing.T) {
	ctx := t.Context()
	s := radarTestServer(t, false)
	for _, body := range []string{
		`{"time":"8:00","zone":"UTC"}`, `{"time":"22:60","zone":"UTC"}`,
		`{"time":"07:05","zone":"Mars/Far"}`, `{"time":"07:05","zone":"UTC","weekday":9}`,
	} {
		inboxRequest(t, s, "/settings", body, 400)
	}
	inboxRequest(t, s, "/settings", `{"daily":true,"time":"01:30","zone":"America/Chicago"}`, 204)
	check := func(stamp string, want int) {
		t.Helper()
		now, err := time.Parse(time.RFC3339, stamp)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.inboxPass(ctx, now, true); err != nil {
			t.Fatal(err)
		}
		n, err := s.Store.UnreadCount(ctx)
		if err != nil || n != want {
			t.Fatalf("%s got %d want %d, %v", stamp, n, want, err)
		}
	}
	check("2026-11-01T06:29:00Z", 0)
	check("2026-11-01T06:30:00Z", 1)
	check("2026-11-01T07:30:00Z", 1)
	check("2026-11-02T09:00:00Z", 2)
	inboxRequest(t, s, "/settings", `{"daily":false,"time":"01:30","zone":"America/Chicago"}`, 204)
	check("2026-11-03T09:00:00Z", 2)
	check("2027-03-01T09:00:00Z", 0)
	inboxRequest(t, s, "/settings", `{"daily":true,"time":"01:30","zone":"UTC"}`, 204)
	check("2027-03-02T02:00:00Z", 1)
	inboxRequest(t, s, "/settings", `{"daily":true,"time":"08:00","zone":"America/Chicago"}`, 204)
	check("2027-03-02T02:01:00Z", 1) // Still March 1 locally, already delivered.
	check("2027-03-02T14:00:00Z", 2) // March 2, 8 am in the new zone.
}

func TestInboxCooldownAndDiscovery(t *testing.T) {
	ctx := t.Context()
	s := radarTestServer(t, false)
	now := time.Now().UTC()
	for _, day := range []int{0, 1, 6, 7} {
		item := store.Notification{Kind: "health", Created: now.AddDate(0, 0, day).Unix()}
		ok, err := s.Store.Notify(ctx, item, "health/"+strconv.Itoa(day), "health/drop", "")
		if err != nil || ok != (day%7 == 0) {
			t.Fatalf("day %d %v %v", day, ok, err)
		}
	}
	group := discoveryGroup{App: "A & B", Country: "FR", Series: []discoverySeries{{
		Label: "test", Day: "2026-08-11", PriorDay: "2026-08-06",
		Candidates: []discoveryRank{{Name: "new", Rank: 1}, {Name: "gained", Rank: 2, Prior: 9}, {Name: "steady", Rank: 1, Prior: 4}},
	}}}
	c := discoveryNotices([]discoveryGroup{group})
	if len(c) != 1 || c[0].gain != 7 || c[0].link != "#/radar?view=discover&app=A+%26+B" {
		t.Fatalf("bad discovery %+v", c)
	}
	group.Series[0].Failed = true
	if len(discoveryNotices([]discoveryGroup{group})) != 0 {
		t.Fatal("alerted on stale sample")
	}
}

func TestInboxWebhookPrivacyRetries(t *testing.T) {
	ctx := t.Context()
	s := radarTestServer(t, false)
	for _, bad := range []string{"http://example.org/", "https://me@example.org/", "https://example.org/#frag", ":bad"} {
		t.Setenv("LOOT_INBOX_WEBHOOK_URL", bad)
		if s.inboxHook().destination != "" {
			t.Fatal("accepted bad destination")
		}
	}
	t.Setenv("LOOT_INBOX_WEBHOOK_URL", "https://example.invalid/test-hook-secret")
	t.Setenv("LOOT_INBOX_WEBHOOK_DETAILS", "")
	hook := s.inboxHook()
	if hook.destination == "" || hook.mode != "private" {
		t.Fatal("no webhook")
	}
	cfg, err := s.Store.InboxSettings(ctx)
	if err != nil || cfg.Webhook {
		t.Fatal("enabled by env alone")
	}
	inboxRequest(t, s, "/settings", `{"daily":true,"time":"08:00","zone":"UTC","webhook":true}`, 204)
	now := time.Now().UTC()
	n := store.Notification{Kind: "daily", Title: "Private company", Body: "<!channel> Revenue $999", Created: now.Unix()}
	add := func(key string) {
		t.Helper()
		ok, err := s.Store.Notify(ctx, n, key, "", hook.destination)
		if err != nil || !ok {
			t.Fatalf("could not add %s %v", key, err)
		}
	}
	add("1")
	calls := 0
	code := 429
	transport := radarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		b, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(b), "Private") || strings.Contains(string(b), "999") || !strings.Contains(string(b), "Morning brief") || r.URL.Host != "example.invalid" || r.Header.Get("X-Loot-Notification-ID") == "" {
			t.Fatalf("webhook leaked content or followed redirect %s", b)
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://other.invalid"}, "Retry-After": {"600"}}, Body: io.NopCloser(strings.NewReader("test-hook-secret"))}, nil
	})
	check := func(mins, want int, status string) {
		t.Helper()
		if err := s.deliverNotification(ctx, now.Add(time.Duration(mins)*time.Minute), hook, transport); err != nil {
			t.Fatal(err)
		}
		rows, err := s.Store.Inbox(ctx)
		if err != nil || calls != want || rows[0].Delivery != status {
			t.Fatalf("calls %d want %d state %+v %v", calls, want, rows, err)
		}
	}
	check(0, 1, "pending")
	check(6, 1, "pending")
	code = 500
	check(10, 2, "pending")
	check(39, 2, "pending")
	check(40, 3, "failed")
	check(90, 3, "failed")
	add("2")
	code = 302
	check(91, 4, "failed")
	add("3")
	code = 204
	check(92, 5, "sent")
	add("4")
	if err := s.Store.SaveInboxSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	check(93, 5, "")
	add("5")
	t.Setenv("LOOT_INBOX_WEBHOOK_DETAILS", "1")
	if err := s.Store.CleanInbox(ctx, now, s.inboxHook().destination); err != nil {
		t.Fatal(err)
	}
	check(94, 5, "failed")
	if text := notificationText(n, true); strings.Contains(text, "<!channel>") || !strings.Contains(text, "$999") {
		t.Fatal("unsafe detailed content")
	}
	inboxRequest(t, s, "", "", 200)
	s.Cfg.Demo.Enabled = true
	add("6")
	check(95, 5, "pending")
}

func TestInboxMondayWaitsForUTCWeek(t *testing.T) {
	ctx := t.Context()
	s := radarTestServer(t, false)
	inboxRequest(t, s, "/settings", `{"weekly":true,"weekday":1,"time":"08:00","zone":"Asia/Tokyo"}`, 204)
	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	for i := -14; i < 0; i++ {
		if err := s.Store.SaveUsage(ctx, store.UsageDay{Day: monday.AddDate(0, 0, i).Format(time.DateOnly), App: "A", Active: 15}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(offset time.Duration, want int) {
		t.Helper()
		if err := s.inboxPass(ctx, monday.Add(offset), true); err != nil {
			t.Fatal(err)
		}
		rows, err := s.Store.Inbox(ctx)
		if err != nil || len(rows) != want {
			t.Fatalf("weekly state %+v %v", rows, err)
		}
		if want > 0 && (!strings.Contains(rows[0].Body, "2026-12-06") || rows[0].Link != "#/weekly") {
			t.Fatal(rows[0])
		}
	}
	check(-time.Hour, 0)
	check(0, 1)
	check(time.Hour, 1)
	check(24*time.Hour, 1)
}

func TestInboxConsentFollowsDestinationAndMode(t *testing.T) {
	s := radarTestServer(t, false)
	t.Setenv("LOOT_INBOX_WEBHOOK_URL", "https://example.invalid/test-hook-secret")
	t.Setenv("LOOT_INBOX_WEBHOOK_DETAILS", "")
	inboxRequest(t, s, "/settings", `{"daily":true,"time":"08:00","zone":"UTC","webhook":true}`, 204)
	if reply := inboxRequest(t, s, "", "", 200); !strings.Contains(reply, `"webhook":true`) || strings.Contains(reply, s.inboxHook().destination) {
		t.Fatal("missing or exposed consent")
	}
	t.Setenv("LOOT_INBOX_WEBHOOK_DETAILS", "1")
	if reply := inboxRequest(t, s, "", "", 200); !strings.Contains(reply, `"webhook":false`) {
		t.Fatal("unexpected details consent")
	}
	t.Setenv("LOOT_INBOX_WEBHOOK_DETAILS", "")
	t.Setenv("LOOT_INBOX_WEBHOOK_URL", "https://other.invalid/test-hook-secret")
	if reply := inboxRequest(t, s, "", "", 200); !strings.Contains(reply, `"webhook":false`) {
		t.Fatal("unexpected destination consent")
	}
}

func TestInboxSettingsRequireWebsite(t *testing.T) {
	s := radarTestServer(t, false)
	for _, tc := range []struct{ origin, token string }{{"", ""}, {"https://other.invalid", ""}, {"https://example.com", "Bearer test"}} {
		r := httptest.NewRequest("POST", "/api/inbox/settings", strings.NewReader(`{"daily":true,"time":"08:00","zone":"UTC"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", tc.token)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("unexpected status %d", w.Code)
		}
	}
}
