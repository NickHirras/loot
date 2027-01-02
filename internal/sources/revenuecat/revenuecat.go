// Package revenuecat receives RevenueCat webhooks and turns them into events.
// Optional REST polling supplies project audience and chart snapshots.
package revenuecat

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// Name is the source identifier, also the URL segment: /hooks/revenuecat.
const Name = "revenuecat"

// maxBody caps the webhook body. RevenueCat payloads are a few KB.
const maxBody = 1 << 20

// Source implements core.Source, core.WebhookHandler and core.Checker.
type Source struct {
	// Secret, when non-empty, must be presented as `Authorization: Bearer <secret>`.
	Secret string
	Log    *slog.Logger
	// Apps maps RevenueCat app ids (app_id in the webhook, "app1234…") to the
	// names you want on drops. Unmapped ids are shown as-is.
	Apps map[string]string
	// IncludeSandbox lets SANDBOX-environment events mint drops and found
	// settlements. Off by default: a TestFlight purchase is not a customer.
	IncludeSandbox bool

	// Optional REST API v2 polling for project overview and chart snapshots.
	APIKey    string
	Projects  []Project
	PollEvery time.Duration
	// BaseURL, Client and Now are swappable for tests.
	BaseURL string
	Client  *http.Client
	Now     func() time.Time
}

// Project maps one RevenueCat v2 project ID to a Loot app name.
type Project struct {
	ID  string
	App string
}

// New returns a RevenueCat webhook source.
func New(secret string, log *slog.Logger) *Source {
	if log == nil {
		log = slog.Default()
	}
	return &Source{Secret: secret, Log: log}
}

// Name implements core.Source.
func (s *Source) Name() string { return Name }

// Poll implements core.Source. When v2 API credentials and projects are set,
// it fetches each project's overview and independent Charts snapshots.
// Otherwise RevenueCat is webhook-only and Poll does nothing.
func (s *Source) Poll(ctx context.Context, rawState []byte) ([]core.Event, []byte, error) {
	if !s.pollingEnabled() {
		return nil, rawState, nil
	}
	events, state, err := s.pollOverview(ctx, rawState)
	return append(events, s.pollCharts(ctx, s.now().UTC())...), state, err
}

// PollInterval implements core.Source; 0 marks this source as webhook-only.
func (s *Source) PollInterval() time.Duration {
	if !s.pollingEnabled() {
		return 0
	}
	if s.PollEvery > 0 {
		return s.PollEvery
	}
	return defaultPollInterval
}

// Check implements core.Checker. Verifies webhook secret configuration and,
// when v2 metrics polling is enabled, checks the API key against each project.
func (s *Source) Check(ctx context.Context) error {
	var warnings []string
	if s.Secret == "" {
		warnings = append(warnings, "no secret set: anyone who can reach /hooks/revenuecat can inject drops")
	}
	if s.pollingEnabled() {
		overviewErr := s.checkOverview(ctx)
		if chartErr := s.checkCharts(ctx); chartErr != nil {
			warnings = append(warnings, chartErr.Error())
		}
		if overviewErr != nil {
			if len(warnings) > 0 {
				return fmt.Errorf("%w. %s", overviewErr, strings.Join(warnings, ". "))
			}
			return overviewErr
		}
	}
	if len(warnings) > 0 {
		return core.Warning{Msg: strings.Join(warnings, ". ")}
	}
	return nil
}

// webhook is the subset of the RevenueCat webhook envelope Loot reads.
// Unknown fields are preserved in the raw payload stored with the event.
type webhook struct {
	APIVersion string `json:"api_version"`
	Event      struct {
		ID                       string  `json:"id"`
		Type                     string  `json:"type"`
		AppUserID                string  `json:"app_user_id"`
		OriginalAppUserID        string  `json:"original_app_user_id"`
		ProductID                string  `json:"product_id"`
		Price                    float64 `json:"price"`
		PriceInPurchasedCurrency float64 `json:"price_in_purchased_currency"`
		Currency                 string  `json:"currency"`
		CountryCode              string  `json:"country_code"`
		EventTimestampMS         int64   `json:"event_timestamp_ms"`
		PurchasedAtMS            int64   `json:"purchased_at_ms"`
		ExpirationAtMS           int64   `json:"expiration_at_ms"`
		TransactionID            string  `json:"transaction_id"`
		OriginalTransactionID    string  `json:"original_transaction_id"`
		PeriodType               string  `json:"period_type"`
		Store                    string  `json:"store"`
		Environment              string  `json:"environment"`
		AppID                    string  `json:"app_id"`
	} `json:"event"`
}

// kindFor maps RevenueCat event types onto Loot's normalized kinds.
var kindFor = map[string]string{
	"INITIAL_PURCHASE":      "purchase",
	"RENEWAL":               "renewal",
	"NON_RENEWING_PURCHASE": "purchase",
	"CANCELLATION":          "cancellation",
	"UNCANCELLATION":        "uncancellation",
	"BILLING_ISSUE":         "billing_issue",
	"EXPIRATION":            "expiration",
	"PRODUCT_CHANGE":        "product_change",
	"TEST":                  "test",
}

// Kind maps a RevenueCat event type to a Loot kind. Unknown types are
// lowercased and passed through so a new RevenueCat event type still lands in
// the feed instead of being dropped on the floor.
func Kind(rcType string) string {
	if k, ok := kindFor[strings.ToUpper(strings.TrimSpace(rcType))]; ok {
		return k
	}
	return strings.ToLower(strings.TrimSpace(rcType))
}

// ErrEmptyEvent is returned when a body carries no usable event object.
var ErrEmptyEvent = errors.New("revenuecat: payload has no event.type")

// ParseEvent converts a raw RevenueCat webhook body into a core.Event.
// Exported so the parsing is directly testable.
func ParseEvent(body []byte, now time.Time) (core.Event, error) {
	var wh webhook
	if err := json.Unmarshal(body, &wh); err != nil {
		return core.Event{}, fmt.Errorf("revenuecat: decode body: %w", err)
	}
	if strings.TrimSpace(wh.Event.Type) == "" {
		return core.Event{}, ErrEmptyEvent
	}

	e := wh.Event

	occurred := now
	switch {
	case e.EventTimestampMS > 0:
		occurred = time.UnixMilli(e.EventTimestampMS).UTC()
	case e.PurchasedAtMS > 0:
		occurred = time.UnixMilli(e.PurchasedAtMS).UTC()
	}

	// price is in the app's display currency; price_in_purchased_currency is
	// what the customer actually paid. Prefer price, fall back to the latter.
	amount, currency := e.Price, strings.ToUpper(e.Currency)
	if amount == 0 && e.PriceInPurchasedCurrency != 0 {
		amount = e.PriceInPurchasedCurrency
	}
	if amount < 0 {
		amount = 0
	}

	app := e.AppID
	if app == "" {
		app = e.ProductID
	}

	quantity := 0
	if amount > 0 {
		quantity = 1
	}

	kind := Kind(e.Type)
	country := strings.ToUpper(strings.TrimSpace(e.CountryCode))
	// A TEST ping carries a made-up customer; it should confirm the wiring
	// works and nothing else — no country, no settlement.
	if kind == "test" {
		country = ""
	}

	return core.Event{
		ID:         core.NewIDAt(occurred),
		Source:     Name,
		Kind:       kind,
		App:        app,
		OccurredAt: occurred,
		ObservedAt: now.UTC(),
		Country:    country,
		Amount:     amount,
		Currency:   currency,
		Quantity:   quantity,
		DedupeKey:  dedupeKey(e.ID, e.TransactionID, body),
		// RevenueCat mirrors store data and is not itself the money ledger:
		// treat its amounts as signal, not accounting truth.
		IsLedger: false,
		Payload:  scrubPayload(body),
	}, nil
}

// IsSandbox reports whether the raw webhook body is a SANDBOX-environment
// event (TestFlight, Play testing tracks, RevenueCat test pings).
func IsSandbox(body []byte) bool {
	var wh webhook
	if json.Unmarshal(body, &wh) != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(wh.Event.Environment), "SANDBOX")
}

// scrubbedKeys are removed from the stored payload: they carry customer PII
// (email, name, phone, custom attributes) or identifiers Loot has no use for.
// Loot keeps what it needs to describe the drop, never the customer.
var scrubbedKeys = []string{"subscriber_attributes", "aliases", "app_user_id", "original_app_user_id", "customer_info"}

// scrubPayload returns body with PII-bearing fields removed from event (and
// from the top level, defensively). On any parse trouble it returns an empty
// object rather than risk storing the raw body.
func scrubPayload(body []byte) json.RawMessage {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return json.RawMessage(`{}`)
	}
	for _, k := range scrubbedKeys {
		delete(top, k)
	}
	if raw, ok := top["event"]; ok {
		var ev map[string]json.RawMessage
		if err := json.Unmarshal(raw, &ev); err == nil {
			for _, k := range scrubbedKeys {
				delete(ev, k)
			}
			if b, err := json.Marshal(ev); err == nil {
				top["event"] = b
			}
		}
	}
	out, err := json.Marshal(top)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return out
}

// dedupeKey prefers RevenueCat's own event id, then the transaction id, and
// finally a content hash so a retried delivery still collapses.
func dedupeKey(eventID, txnID string, body []byte) string {
	if id := strings.TrimSpace(eventID); id != "" {
		return "rc:" + id
	}
	if id := strings.TrimSpace(txnID); id != "" {
		return "rc:txn:" + id
	}
	sum := sha256.Sum256(body)
	return "rc:sha256:" + hex.EncodeToString(sum[:16])
}

// ResolveApp maps a raw RevenueCat app identifier (or, failing that, the
// webhook's product_id or its reverse-domain bundle/package prefix) through
// apps. Unmapped identifiers are returned unchanged.
func ResolveApp(apps map[string]string, app string, body []byte) string {
	app = strings.TrimSpace(app)
	if len(apps) == 0 {
		return app
	}
	if name := lookupApp(apps, app); name != "" {
		return name
	}
	var wh webhook
	if len(body) > 0 && json.Unmarshal(body, &wh) == nil {
		if prodID := strings.TrimSpace(wh.Event.ProductID); prodID != "" {
			if name := lookupApp(apps, prodID); name != "" {
				return name
			}
			if name := lookupPrefix(apps, prodID); name != "" {
				return name
			}
		}
	}
	if name := lookupPrefix(apps, app); name != "" {
		return name
	}
	return app
}

func lookupApp(apps map[string]string, key string) string {
	if key == "" {
		return ""
	}
	if name := strings.TrimSpace(apps[key]); name != "" {
		return name
	}
	for k, v := range apps {
		if strings.EqualFold(strings.TrimSpace(k), key) {
			if name := strings.TrimSpace(v); name != "" {
				return name
			}
		}
	}
	return ""
}

// lookupPrefix matches a reverse-domain bundle/package key ("com.nistis.app")
// against a dotted SKU ("com.nistis.app.pro.monthly"), picking the longest
// matching prefix.
func lookupPrefix(apps map[string]string, sku string) string {
	skuLower := strings.ToLower(strings.TrimSpace(sku))
	if skuLower == "" {
		return ""
	}
	var bestKey, bestName string
	for k, v := range apps {
		kTrim := strings.TrimSpace(k)
		vTrim := strings.TrimSpace(v)
		if kTrim == "" || vTrim == "" || !strings.Contains(kTrim, ".") {
			continue
		}
		prefix := strings.ToLower(kTrim) + "."
		if strings.HasPrefix(skuLower, prefix) && len(kTrim) > len(bestKey) {
			bestKey = kTrim
			bestName = vTrim
		}
	}
	return bestName
}

// HandleWebhook implements core.WebhookHandler.
func (s *Source) HandleWebhook(w http.ResponseWriter, r *http.Request, emit func(core.Event)) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return
	}

	ev, err := ParseEvent(body, time.Now())
	if err != nil {
		s.Log.Warn("revenuecat webhook rejected", "error", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ev.App = ResolveApp(s.Apps, ev.App, body)
	sandbox := IsSandbox(body)
	if sandbox && ev.Kind != "test" && !s.IncludeSandbox {
		// Stored (so the webhook visibly works and /api/sources counts it)
		// but silent and countryless: no drop, no settlement, no population.
		ev.Silent = true
		ev.Country = ""
	}

	emit(ev)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "kind": ev.Kind, "dedupe_key": ev.DedupeKey, "sandbox": sandbox})
}

// authorized checks the optional shared secret in constant time.
func (s *Source) authorized(r *http.Request) bool {
	if s.Secret == "" {
		return true
	}
	got := strings.TrimSpace(r.Header.Get("Authorization"))
	want := "Bearer " + s.Secret
	// RevenueCat sends whatever the user typed into the Authorization field, so
	// accept both "Bearer <secret>" and a bare "<secret>".
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.Secret)) == 1
}

var (
	_ core.Source         = (*Source)(nil)
	_ core.WebhookHandler = (*Source)(nil)
)
