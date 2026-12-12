package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/store"
)

// No URL can be supplied from the browser. Only the public mode is sent to
// the UI. The outbox records a digest of the URL and disclosure level.
type notificationHook struct {
	endpoint, mode, destination string
}

func (s *Server) inboxHook() notificationHook {
	if s.Cfg.Demo.Enabled {
		return notificationHook{mode: "demo"}
	}
	endpoint := strings.TrimSpace(os.Getenv("LOOT_INBOX_WEBHOOK_URL"))
	if endpoint == "" {
		return notificationHook{mode: "off"}
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return notificationHook{mode: "invalid"}
	}
	mode := "private"
	if os.Getenv("LOOT_INBOX_WEBHOOK_DETAILS") == "1" {
		mode = "details"
	}
	return notificationHook{mode: mode, endpoint: endpoint, destination: fmt.Sprintf("%x", sha256.Sum256([]byte(mode+"\x00"+endpoint)))}
}

func notificationText(n store.Notification, details bool) string {
	label := map[string]string{
		"daily": "Morning brief", "weekly": "Weekly review", "health": "Health alert",
		"radar": "Competitor movement", "discover": "Market discovery",
	}[n.Kind]
	if !details {
		return "Loot · " + label + " available. Open Inbox to review."
	}
	text := "Loot · " + label + "\n" + n.Title + "\n" + n.Body
	// Keep store-supplied names from becoming channel mentions.
	text = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "@", "＠").Replace(text)
	runes := []rune(text)
	if len(runes) > 2500 {
		return string(runes[:2500]) + "…"
	}
	return text
}

// Only one request per minute. Never log the URL, transport error or response
// text, all of which may contain a secret. A failed post leaves the inbox intact.
func (s *Server) deliverNotification(ctx context.Context, now time.Time, hook notificationHook, transport http.RoundTripper) error {
	if s.Cfg.Demo.Enabled || hook.destination == "" {
		return nil
	}
	n, err := s.Store.ClaimNotification(ctx, now, hook.destination)
	if err != nil || n == nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{"text": notificationText(*n, hook.mode == "details"), "unfurl_links": false, "unfurl_media": false, "mrkdwn": false})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook.endpoint, bytes.NewReader(payload))
	if err != nil {
		return s.Store.FinishNotification(ctx, *n, "failed", now)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Loot-Notification-ID", strconv.FormatInt(n.ID, 10))
	client := http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	status := "failed"
	retry := err != nil
	delay := 5 * time.Minute
	if n.Attempts > 1 {
		delay = 30 * time.Minute
	}
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			status = "sent"
		}
		retry = resp.StatusCode == 429 || resp.StatusCode >= 500
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
			delay = max(delay, time.Duration(min(seconds, 86400))*time.Second)
		}
	}
	if retry && n.Attempts < 3 {
		status = "pending"
	}
	return s.Store.FinishNotification(ctx, *n, status, now.Add(delay))
}
