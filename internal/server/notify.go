package server

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // The server may be a standalone binary in a minimal container.

	"github.com/nickhirras/loot/internal/store"
)

func (s *Server) registerNotifications(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/inbox", s.handleInbox)
	mux.HandleFunc("POST /api/inbox/settings", func(w http.ResponseWriter, r *http.Request) {
		// Forwarding is an owner decision. The auth middleware has already
		// checked the session on protected installs. Never opt in via an API token.
		if extractAPIToken(r) != "" || r.Header.Get("Origin") == "" || !sameOriginRequest(r) {
			radarProblem(w, http.StatusForbidden, "Change delivery settings in the Loot website")
			return
		}
		var v store.InboxSettings
		if !readPlanning(w, r, &v) {
			return
		}
		if v.Webhook {
			v.Destination = s.inboxHook().destination
		}
		if inboxZone(v) == nil || (v.Webhook && v.Destination == "") {
			radarProblem(w, 400, "Invalid schedule or webhook unavailable")
			return
		}
		if err := s.Store.SaveInboxSettings(r.Context(), v); err != nil {
			s.fail(w, "inbox settings", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/inbox/read", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			ID      int64 `json:"id"`
			Through int64 `json:"through"`
			Read    *bool `json:"read"`
		}
		if !readPlanning(w, r, &input) {
			return
		}
		if input.Read == nil || !(input.ID > 0 && input.Through == 0 || input.Through > 0 && input.ID == 0 && *input.Read) {
			radarProblem(w, 400, "Choose a message or a read-through ID")
			return
		}
		if err := s.Store.MarkInbox(r.Context(), input.ID, input.Through, *input.Read); err != nil {
			s.fail(w, "mark inbox", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.URL.Query().Get("summary") == "1" {
		n, err := s.Store.UnreadCount(ctx)
		if err != nil {
			s.fail(w, "inbox count", err)
			return
		}
		writeJSON(w, 200, map[string]int{"unread": n})
		return
	}
	settings, err := s.Store.InboxSettings(ctx)
	if err != nil {
		s.fail(w, "inbox settings", err)
		return
	}
	messages, err := s.Store.Inbox(ctx)
	if err != nil {
		s.fail(w, "inbox", err)
		return
	}
	unread := 0
	for _, m := range messages {
		if !m.Read {
			unread++
		}
	}
	hook := s.inboxHook()
	if hook.destination == "" || settings.Destination != hook.destination {
		settings.Webhook = false
	}
	writeJSON(w, 200, map[string]any{"settings": settings, "webhook": hook.mode, "messages": messages, "unread": unread})
}

func inboxZone(v store.InboxSettings) *time.Location {
	t, err := time.Parse("15:04", v.Time)
	if err != nil || t.Format("15:04") != v.Time || v.Weekday < 0 || v.Weekday > 6 || len(v.Zone) > 100 || v.Zone == "" || v.Zone == "Local" {
		return nil
	}
	z, err := time.LoadLocation(v.Zone)
	if err != nil {
		return nil
	}
	return z
}

// RunNotifications checks local wall time each minute. A calendar key covers
// restarts and repeated wall times. On a skipped hour, run at the next minute.
func (s *Server) RunNotifications(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	if s.Cfg.Demo.Enabled {
		if err := s.seedProposal(ctx); err != nil {
			s.Logger.Warn("inbox demo proposal", "error", err)
		}
		// RunRadar also seeds these idempotently. Avoid racing the first sample.
		if err := s.seedRadar(ctx); err != nil {
			s.Logger.Warn("inbox demo seed", "error", err)
		}
	}
	for cycle := 0; ; cycle++ {
		if err := s.inboxPass(ctx, time.Now().UTC(), cycle%15 == 0); err != nil && ctx.Err() == nil {
			s.Logger.Warn("inbox", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) inboxPass(ctx context.Context, now time.Time, alerts bool) error {
	v, err := s.Store.InboxSettings(ctx)
	if err != nil {
		return err
	}
	zone := inboxZone(v)
	if zone == nil {
		return fmt.Errorf("invalid inbox schedule")
	}
	hook := s.inboxHook()
	if !v.Webhook || v.Destination != hook.destination {
		hook = notificationHook{}
	}
	if err := s.Store.CleanInbox(ctx, now, hook.destination); err != nil {
		return err
	}
	if hook.destination != "" {
		if err := s.deliverNotification(ctx, now, hook, http.DefaultTransport); err != nil {
			return err
		}
	}
	local := now.In(zone)
	day := local.Format(time.DateOnly)
	due := local.Format("15:04") >= v.Time
	if !due && !alerts && !s.Cfg.Demo.Enabled {
		return nil
	}
	slots, err := s.Store.NotificationSlots(ctx, now.AddDate(0, 0, -10), zone)
	if err != nil {
		return err
	}
	// A weekly review spans completed UTC days. If local Monday starts
	// before UTC Monday, wait for the final Sunday to close.
	lastSunday := now.UTC().AddDate(0, 0, -(int(now.UTC().Weekday())+6)%7-1).Format(time.DateOnly)
	weekOpen := local.Weekday() == time.Monday && now.UTC().Weekday() == time.Sunday
	weeklyDue := due && int(local.Weekday()) == v.Weekday && !weekOpen
	// If no weekly data has arrived yet, check again on the next alert pass.
	checkWeekly := alerts || local.Format("15:04") == v.Time || now.UTC().Format("15:04") == "00:00"
	weekly := v.Weekly && !slots["weekly/"+lastSunday] && (s.Cfg.Demo.Enabled || weeklyDue && checkWeekly)
	daily := v.Daily && !slots["daily/"+day] && (due || s.Cfg.Demo.Enabled)
	health := alerts && v.Health && !slots["health/"+day]
	put := func(kind, topic, title, body, link string) (bool, error) {
		key := kind + "/" + day + "/" + zone.String()
		if kind == "weekly" {
			key = "weekly/" + lastSunday
		}
		item := store.Notification{Kind: kind, Created: now.Unix(), Title: title, Body: body, Link: link}
		return s.Store.Notify(ctx, item, key, topic, hook.destination)
	}
	if weekly {
		w, err := s.weeklyAt(ctx, "", now)
		if err != nil {
			return err
		}
		if w.HasData || s.Cfg.Demo.Enabled {
			lines := []string{w.From + " – " + w.To + " UTC"}
			for _, p := range w.Priorities[:min(3, len(w.Priorities))] {
				lines = append(lines, "• "+p)
			}
			if _, err := put("weekly", "", w.Headline, strings.Join(lines, "\n"), "#/weekly"); err != nil {
				return err
			}
		}
	}
	if daily || health {
		b, err := s.buildBrief(ctx, "")
		if err != nil {
			return err
		}
		period := b.From + " – " + b.To + " UTC"
		if daily {
			body := period + "\n" + b.Summary
			if len(b.Alerts) > 0 {
				body += "\n" + b.Alerts[0].Title + ". " + b.Alerts[0].Action
			}
			if _, err := put("daily", "", b.Headline, body, "#/"); err != nil {
				return err
			}
		}
		if health {
			candidates := []BriefAlert{}
			for _, d := range b.Diagnostics {
				if d.Kind == "attention" {
					candidates = append(candidates, d)
				}
			}
			// Source errors deserve attention before lower-priority watches.
			candidates = append(b.Alerts, candidates...)
			slices.SortStableFunc(candidates, func(a, b BriefAlert) int {
				return cmp.Compare(a.Kind, b.Kind)
			})
			for _, a := range candidates {
				if a.Kind != "watch" && a.Kind != "attention" {
					continue
				}
				ok, err := put("health", "health/"+a.App+"/"+a.Title, a.Title, period+"\n"+a.Evidence+" "+a.Action, noticeLink("#/"+a.Tab, a.App))
				if err != nil {
					return err
				}
				if ok {
					break
				}
			}
		}
	}
	if alerts && v.Radar {
		return s.notifyCompetitors(ctx, now, day, slots, put)
	}
	return nil
}

type postNotice func(kind, topic, title, body, link string) (bool, error)

func (s *Server) notifyCompetitors(ctx context.Context, now time.Time, day string, slots map[string]bool, put postNotice) error {
	if !slots["radar/"+day] {
		targets, err := s.Store.Radar(ctx, "")
		if err != nil {
			return err
		}
		peers := []store.RadarTarget{}
		for _, t := range targets {
			if t.Role == "competitor" && t.Signal == "accelerating" && t.Metric == "ratings" && t.Kind != "manual" && t.Weekly != nil && t.PriorWeekly != nil {
				peers = append(peers, t)
			}
		}
		slices.SortStableFunc(peers, func(a, b store.RadarTarget) int { return cmp.Compare(*b.Weekly, *a.Weekly) })
		for _, t := range peers {
			name := "Apple App Store"
			if t.Kind == "googleplay" {
				name = "Google Play"
			}
			body := fmt.Sprintf("%s · %s · %s\n%d ratings added in seven days, up from %d the week before. Check recent releases and feedback before drawing conclusions about demand.", name, t.Country, t.AsOf, *t.Weekly, *t.PriorWeekly)
			ok, err := put("radar", "radar/"+t.ID, t.Name+" is gaining ratings faster", body, noticeLink("#/radar", t.App))
			if err != nil {
				return err
			}
			if ok {
				break
			}
		}
	}
	if !slots["discover/"+day] {
		groups, err := s.discoveryGroups(ctx, "", now)
		if err != nil {
			return err
		}
		for _, c := range discoveryNotices(groups) {
			ok, err := put("discover", c.topic, c.title, c.body, c.link)
			if err != nil {
				return err
			}
			if ok {
				break
			}
		}
	}
	return nil
}

func noticeLink(tab, app string) string {
	if app == "" {
		return tab
	}
	sep := "?"
	if strings.Contains(tab, "?") {
		sep = "&"
	}
	return tab + sep + "app=" + url.QueryEscape(app)
}

type discoveryNotice struct {
	topic, title, body, link string
	gain                     int
}

func discoveryNotices(groups []discoveryGroup) []discoveryNotice {
	var out []discoveryNotice
	for _, g := range groups {
		for _, s := range g.Series {
			if s.Failed || s.PriorDay == "" {
				continue
			}
			for _, a := range s.Candidates {
				if a.Rank <= 0 || a.Prior-a.Rank < 5 {
					continue
				}
				sample := "Apple search sample"
				if s.Chart {
					sample = "Apple free chart"
				}
				body := fmt.Sprintf("%s · %s · %s\nMoved from #%d on %s to #%d on %s. Review the listing to see if it competes with %s.", g.Country, sample, s.Label, a.Prior, s.PriorDay, a.Rank, s.Day, g.App)
				out = append(out, discoveryNotice{"discover/" + g.App + "/" + g.Country + "/" + a.Name, a.Name + " moved up in the rankings", body, noticeLink("#/radar?view=discover", g.App), a.Prior - a.Rank})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b discoveryNotice) int { return cmp.Compare(b.gain, a.gain) })
	return out
}
