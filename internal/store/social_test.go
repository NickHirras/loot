package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

func openSocialTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "loot.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func TestSocialDisabledWhenEmpty(t *testing.T) {
	st := openSocialTestStore(t)
	rep, err := st.Social(context.Background(), "2026-12-01", "2026-12-07")
	if err != nil {
		t.Fatalf("social: %v", err)
	}
	if rep.Enabled {
		t.Fatalf("expected enabled=false on empty store")
	}
	if len(rep.Days) != 7 {
		t.Fatalf("expected 7 days, got %d", len(rep.Days))
	}
}

func TestSocialSnapshotsAndPostsDedupeToLatest(t *testing.T) {
	ctx := context.Background()
	st := openSocialTestStore(t)
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	insert := func(ev core.Event) {
		t.Helper()
		if _, err := st.InsertEvent(ctx, ev); err != nil {
			t.Fatalf("insert %s: %v", ev.DedupeKey, err)
		}
	}

	// Pre-window baseline on Dec 4.
	insert(core.Event{
		ID:         core.NewIDAt(t0.Add(-24 * time.Hour)),
		Source:     "x",
		Kind:       core.KindSocialProfile,
		App:        "@nick",
		Product:    "Nick",
		OccurredAt: t0.Add(-24 * time.Hour),
		ObservedAt: t0.Add(-24 * time.Hour),
		Day:        "2026-12-04",
		Quantity:   480,
		Silent:     true,
		DedupeKey:  "x:social_profile:@nick:2026-12-04:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@nick",
			Followers: 480,
			Following: 200,
			Posts:     100,
			Listed:    12,
		}),
	})

	// Two snapshots on Dec 5 — the newer one (510) must win, never summed!
	insert(core.Event{
		ID:         core.NewIDAt(t0),
		Source:     "x",
		Kind:       core.KindSocialProfile,
		App:        "@nick",
		Product:    "Nick",
		OccurredAt: t0,
		ObservedAt: t0,
		Day:        "2026-12-05",
		Quantity:   495,
		Silent:     true,
		DedupeKey:  "x:social_profile:@nick:2026-12-05:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@nick",
			Followers: 495,
			Following: 201,
			Posts:     101,
			Listed:    12,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(t0.Add(3 * time.Hour)),
		Source:     "x",
		Kind:       core.KindSocialProfile,
		App:        "@nick",
		Product:    "Nick",
		OccurredAt: t0.Add(3 * time.Hour),
		ObservedAt: t0.Add(3 * time.Hour),
		Day:        "2026-12-05",
		Quantity:   510,
		Silent:     true,
		DedupeKey:  "x:social_profile:@nick:2026-12-05:b",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@nick",
			Followers: 510,
			Following: 202,
			Posts:     102,
			Listed:    13,
		}),
	})

	// Two snapshots of the same post — newer metrics (15,000 impressions) must win.
	insert(core.Event{
		ID:         core.NewIDAt(t0.Add(1 * time.Hour)),
		Source:     "x",
		Kind:       core.KindSocialPost,
		App:        "@nick",
		Product:    "Nick",
		OccurredAt: t0.Add(1 * time.Hour),
		ObservedAt: t0.Add(1 * time.Hour),
		Day:        "2026-12-05",
		Silent:     true,
		DedupeKey:  "x:social_post:p1:2026-12-05:a",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "p1",
			Account:     "@nick",
			Text:        "Shipping Loot v2",
			URL:         "https://x.com/nick/status/p1",
			PublishedAt: t0.Add(1 * time.Hour),
			Impressions: 2000,
			Likes:       40,
			Bookmarks:   10,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(t0.Add(4 * time.Hour)),
		Source:     "x",
		Kind:       core.KindSocialPost,
		App:        "@nick",
		Product:    "Nick",
		OccurredAt: t0.Add(4 * time.Hour),
		ObservedAt: t0.Add(4 * time.Hour),
		Day:        "2026-12-05",
		Silent:     true,
		DedupeKey:  "x:social_post:p1:2026-12-05:b",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "p1",
			Account:     "@nick",
			Text:        "Shipping Loot v2",
			URL:         "https://x.com/nick/status/p1",
			PublishedAt: t0.Add(1 * time.Hour),
			Impressions: 15000,
			Likes:       320,
			Replies:     25,
			Reposts:     40,
			Quotes:      5,
			Bookmarks:   110,
		}),
	})
	// Breakout drop for p1.
	insert(core.Event{
		ID:         core.NewIDAt(t0.Add(4 * time.Hour)),
		Source:     "x",
		Kind:       core.KindPostBreakout,
		App:        "@nick",
		Product:    "Nick",
		OccurredAt: t0.Add(4 * time.Hour),
		ObservedAt: t0.Add(4 * time.Hour),
		Day:        "2026-12-05",
		Quantity:   15000,
		DedupeKey:  "x:post_breakout:p1",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "p1",
			Account:     "@nick",
			Impressions: 15000,
		}),
	})

	rep, err := st.Social(ctx, "2026-12-05", "2026-12-06")
	if err != nil {
		t.Fatalf("social: %v", err)
	}
	if !rep.Enabled {
		t.Fatalf("expected enabled=true")
	}
	if rep.Totals.Followers != 510 {
		t.Fatalf("followers = %d, want 510", rep.Totals.Followers)
	}
	if rep.Totals.NetFollowers != 30 {
		t.Fatalf("net_followers = %d, want 30 (510 - 480)", rep.Totals.NetFollowers)
	}
	if rep.Totals.Impressions != 15000 || rep.Totals.Bookmarks != 110 || rep.Totals.Engagements != 500 {
		t.Fatalf("unexpected post totals: %+v", rep.Totals)
	}
	if rep.Totals.BreakoutPosts != 1 {
		t.Fatalf("breakout_posts = %d, want 1", rep.Totals.BreakoutPosts)
	}
	if len(rep.Posts) != 1 || !rep.Posts[0].Breakout {
		t.Fatalf("expected 1 breakout post, got %+v", rep.Posts)
	}
	// Carry-forward on Dec 6 (no new poll yet) should keep 510 followers with 0 net.
	if rep.Days[1].Followers == nil || *rep.Days[1].Followers != 510 || rep.Days[1].NetFollowers != 0 {
		t.Fatalf("unexpected Dec 6 carry-forward: %+v", rep.Days[1])
	}
	// X goals: 500 followers (met!) and 5M 90d impressions.
	if len(rep.Goals) != 2 {
		t.Fatalf("expected 2 X goals, got %d", len(rep.Goals))
	}
	if !rep.Goals[0].Met || rep.Goals[0].Target != 500 {
		t.Fatalf("expected 500-follower goal met, got %+v", rep.Goals[0])
	}
	if rep.Goals[1].Met || rep.Goals[1].Current != 15000 || rep.Goals[1].Target != 5_000_000 {
		t.Fatalf("unexpected 90d impressions goal: %+v", rep.Goals[1])
	}

	// Scoping to an unrelated product hides the Brand tab for that product.
	other, err := st.Scoped("OtherApp").Social(ctx, "2026-12-05", "2026-12-06")
	if err != nil {
		t.Fatalf("scoped social: %v", err)
	}
	if other.Enabled {
		t.Fatalf("expected enabled=false for unrelated product scope")
	}
}

func TestSocialMultiPlatformXAndInstagram(t *testing.T) {
	ctx := context.Background()
	st := openSocialTestStore(t)
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	insert := func(ev core.Event) {
		t.Helper()
		if _, err := st.InsertEvent(ctx, ev); err != nil {
			t.Fatalf("insert %s: %v", ev.DedupeKey, err)
		}
	}

	// X account: 600 followers
	insert(core.Event{
		ID: core.NewIDAt(t0), Source: "x", Kind: core.KindSocialProfile,
		App: "@nick", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-05", Quantity: 600, Silent: true,
		DedupeKey: "x:social_profile:nick:2026-12-05:1",
		Payload:   mustJSON(t, core.SocialProfile{Account: "@nick", Followers: 600, Following: 200, Posts: 50}),
	})
	// Instagram account: 1,200 followers (meets Gifts 500, below Subscriptions 10,000)
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(time.Minute)), Source: "instagram", Kind: core.KindSocialProfile,
		App: "@nick.ig", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-05", Quantity: 1200, Silent: true,
		DedupeKey: "instagram:social_profile:nick.ig:2026-12-05:1",
		Payload:   mustJSON(t, core.SocialProfile{Account: "@nick.ig", Followers: 1200, Following: 100, Posts: 30}),
	})
	// Facebook Page: 800 followers (meets Stars 500, below Subscriptions 10,000)
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(90 * time.Second)), Source: "facebook", Kind: core.KindSocialProfile,
		App: "@nick.fb", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-05", Quantity: 800, Silent: true,
		DedupeKey: "facebook:social_profile:nick.fb:2026-12-05:1",
		Payload:   mustJSON(t, core.SocialProfile{Account: "@nick.fb", Followers: 800}),
	})
	// Separate business/app Facebook Page scoped to a different product
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(100 * time.Second)), Source: "facebook", Kind: core.KindSocialProfile,
		App: "Macro Trainer", Product: "Macro Trainer", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-05", Quantity: 2500, Silent: true,
		DedupeKey: "facebook:social_profile:mt:2026-12-05:1",
		Payload:   mustJSON(t, core.SocialProfile{Account: "Macro Trainer", Followers: 2500}),
	})
	// Instagram Reel with views, saves, shares, likes, comments
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(2 * time.Minute)), Source: "instagram", Kind: core.KindSocialPost,
		App: "@nick.ig", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-05", Quantity: 22000, Silent: true,
		DedupeKey: "instagram:social_post:ig1:2026-12-05:1",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "ig1",
			Account:     "@nick.ig",
			Text:        "Reel tour",
			URL:         "https://www.instagram.com/reel/ig1/",
			PublishedAt: t0,
			Impressions: 22000,
			Likes:       800,
			Replies:     40,
			Reposts:     60,
			Bookmarks:   150,
		}),
	})

	rep, err := st.Scoped("Brand").Social(ctx, "2026-12-05", "2026-12-05")
	if err != nil {
		t.Fatalf("social: %v", err)
	}
	if !rep.Enabled {
		t.Fatalf("expected enabled=true")
	}
	if rep.Totals.Followers != 2600 || rep.Totals.Following != 300 || rep.Totals.LifetimePosts != 80 {
		t.Fatalf("unexpected combined totals: %+v", rep.Totals)
	}
	if len(rep.Accounts) != 3 {
		t.Fatalf("expected 3 accounts (facebook + instagram + x), got %d", len(rep.Accounts))
	}
	if rep.Accounts[0].Source != "facebook" || rep.Accounts[0].SourceName != "Facebook" {
		t.Fatalf("unexpected first account: %+v", rep.Accounts[0])
	}
	if rep.Accounts[1].Source != "instagram" || rep.Accounts[1].SourceName != "Instagram" {
		t.Fatalf("unexpected second account: %+v", rep.Accounts[1])
	}
	if len(rep.Goals) != 6 {
		t.Fatalf("expected 6 goals (2 FB + 2 IG + 2 X), got %d: %+v", len(rep.Goals), rep.Goals)
	}
	if rep.Goals[0].Source != "facebook" || rep.Goals[0].Program != "Facebook Stars" || !rep.Goals[0].Met {
		t.Fatalf("unexpected FB stars goal: %+v", rep.Goals[0])
	}
	if rep.Goals[2].Source != "instagram" || rep.Goals[2].Program != "Instagram Gifts" || !rep.Goals[2].Met {
		t.Fatalf("unexpected IG gifts goal: %+v", rep.Goals[2])
	}
	if rep.Goals[3].Source != "instagram" || rep.Goals[3].Program != "Instagram Subscriptions" || rep.Goals[3].Met {
		t.Fatalf("unexpected IG subscriptions goal: %+v", rep.Goals[3])
	}

	// Unscoped view combines Brand + Macro Trainer (4 accounts, 5,100 followers).
	allRep, err := st.Social(ctx, "2026-12-05", "2026-12-05")
	if err != nil {
		t.Fatalf("all social: %v", err)
	}
	if allRep.Totals.Followers != 5100 || len(allRep.Accounts) != 4 {
		t.Fatalf("unexpected unscoped totals: followers=%d accounts=%d", allRep.Totals.Followers, len(allRep.Accounts))
	}
}

func TestSocialYouTubeWatchHoursGoalsAndRevenue(t *testing.T) {
	ctx := context.Background()
	st := openSocialTestStore(t)
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	monetized := true

	insert := func(ev core.Event) {
		t.Helper()
		if _, err := st.InsertEvent(ctx, ev); err != nil {
			t.Fatalf("insert %s: %v", ev.DedupeKey, err)
		}
	}

	// Day 1 (prev window): Dec 4
	insert(core.Event{
		ID:         core.NewIDAt(t0.Add(-24 * time.Hour)),
		Source:     "youtube",
		Kind:       core.KindSocialProfile,
		App:        "@nickbuilds",
		Product:    "Brand",
		OccurredAt: t0.Add(-24 * time.Hour),
		ObservedAt: t0.Add(-24 * time.Hour),
		Day:        "2026-12-04",
		Quantity:   1200,
		Silent:     true,
		DedupeKey:  "youtube:social_profile:@nickbuilds:2026-12-04:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:        "@nickbuilds",
			AccountID:      "UC1234567890123456789012",
			DisplayName:    "Nick Builds",
			URL:            "https://www.youtube.com/@nickbuilds",
			Followers:      1200,
			Posts:          42,
			LifetimeViews:  180000,
			WatchHours365d: 3800,
			ShortsViews90d: 450000,
			DayViews:       2000,
			DayWatchHours:  40.5,
			Monetized:      &monetized,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(t0.Add(-24 * time.Hour)),
		Source:     "youtube",
		Kind:       core.KindAdRevenue,
		App:        "@nickbuilds",
		Product:    "Brand",
		OccurredAt: t0.Add(-24 * time.Hour),
		ObservedAt: t0.Add(-24 * time.Hour),
		Day:        "2026-12-04",
		Amount:     8.00,
		AmountBase: 8.00,
		Currency:   "USD",
		Quantity:   0,
		IsLedger:   true,
		Silent:     true,
		DedupeKey:  "youtube:ad_revenue:UC1234567890123456789012:2026-12-04",
		Payload: mustJSON(t, core.SocialRevenue{
			Account:          "@nickbuilds",
			AccountID:        "UC1234567890123456789012",
			Currency:         "USD",
			EstimatedRevenue: 8.00,
			AdRevenue:        6.50,
			PremiumRevenue:   1.50,
			Views:            2000,
			WatchHours:       40.5,
		}),
	})

	// Day 2 (in window): Dec 5
	insert(core.Event{
		ID:         core.NewIDAt(t0),
		Source:     "youtube",
		Kind:       core.KindSocialProfile,
		App:        "@nickbuilds",
		Product:    "Brand",
		OccurredAt: t0,
		ObservedAt: t0,
		Day:        "2026-12-05",
		Quantity:   1240,
		Silent:     true,
		DedupeKey:  "youtube:social_profile:@nickbuilds:2026-12-05:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:        "@nickbuilds",
			AccountID:      "UC1234567890123456789012",
			DisplayName:    "Nick Builds",
			URL:            "https://www.youtube.com/@nickbuilds",
			Followers:      1240,
			Posts:          43,
			LifetimeViews:  184500,
			WatchHours365d: 4120.5,
			ShortsViews90d: 465000,
			DayViews:       4500,
			DayWatchHours:  85.25,
			Monetized:      &monetized,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(t0),
		Source:     "youtube",
		Kind:       core.KindSocialPost,
		App:        "@nickbuilds",
		Product:    "Brand",
		OccurredAt: t0,
		ObservedAt: t0,
		Day:        "2026-12-05",
		Quantity:   3200,
		Silent:     true,
		DedupeKey:  "youtube:social_post:vid1:2026-12-05:a",
		Payload: mustJSON(t, core.SocialPost{
			PostID:          "vid1",
			Account:         "@nickbuilds",
			Text:            "How I built Loot in Go + Svelte",
			URL:             "https://www.youtube.com/watch?v=vid1",
			PublishedAt:     t0,
			Impressions:     3200,
			Likes:           210,
			Replies:         28,
			DurationSeconds: 742,
			WatchHours:      62.4,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(t0),
		Source:     "youtube",
		Kind:       core.KindAdRevenue,
		App:        "@nickbuilds",
		Product:    "Brand",
		OccurredAt: t0,
		ObservedAt: t0,
		Day:        "2026-12-05",
		Amount:     18.00,
		AmountBase: 18.00,
		Currency:   "USD",
		Quantity:   0,
		IsLedger:   true,
		Silent:     true,
		DedupeKey:  "youtube:ad_revenue:UC1234567890123456789012:2026-12-05",
		Payload: mustJSON(t, core.SocialRevenue{
			Account:          "@nickbuilds",
			AccountID:        "UC1234567890123456789012",
			Currency:         "USD",
			EstimatedRevenue: 18.00,
			AdRevenue:        15.00,
			PremiumRevenue:   3.00,
			Views:            4500,
			WatchHours:       85.25,
		}),
	})

	rep, err := st.Scoped("Brand").Social(ctx, "2026-12-05", "2026-12-05")
	if err != nil {
		t.Fatalf("social: %v", err)
	}
	if !rep.Enabled {
		t.Fatalf("expected enabled=true")
	}
	// Impressions should come from DayViews (4500), not double-counted with video views (3200).
	if rep.Totals.Impressions != 4500 || rep.Totals.ImpressionsPrev != 2000 {
		t.Fatalf("impressions = %d (prev %d), want 4500 (prev 2000)", rep.Totals.Impressions, rep.Totals.ImpressionsPrev)
	}
	if !rep.Totals.HasWatchHours || rep.Totals.WatchHours != 85.25 || rep.Totals.WatchHoursPrev != 40.5 {
		t.Fatalf("watch hours = %v (prev %v), want 85.25 (prev 40.5)", rep.Totals.WatchHours, rep.Totals.WatchHoursPrev)
	}
	if !rep.Totals.HasRevenue || rep.Totals.RevenueBase != 18.00 || rep.Totals.RevenueBasePrev != 8.00 {
		t.Fatalf("revenue = %v (prev %v), want 18 (prev 8)", rep.Totals.RevenueBase, rep.Totals.RevenueBasePrev)
	}
	// RPM = 18.00 / (4500 / 1000) = 4.00
	if rep.Totals.RPM != 4.0 {
		t.Fatalf("rpm = %v, want 4.0", rep.Totals.RPM)
	}
	if len(rep.Goals) != 4 {
		t.Fatalf("expected 4 YouTube YPP goals, got %d: %+v", len(rep.Goals), rep.Goals)
	}
	if !rep.Goals[0].Met || !rep.Goals[1].Met || !rep.Goals[2].Met || rep.Goals[3].Met {
		t.Fatalf("unexpected YPP goal met flags: %+v", rep.Goals)
	}

	// Vault must also include YouTube ad_revenue in revenue without inflating paid units!
	vault, err := st.Scoped("Brand").VaultSummary(ctx, "2026-12-05", "2026-12-05", "USD", "2026-12-05")
	if err != nil {
		t.Fatalf("vault summary: %v", err)
	}
	if vault.Totals.RevenueBase != 18.00 || vault.PrevTotals.RevenueBase != 8.00 {
		t.Fatalf("vault revenue = %v (prev %v), want 18 (prev 8)", vault.Totals.RevenueBase, vault.PrevTotals.RevenueBase)
	}
	if vault.Totals.Units != 0 {
		t.Fatalf("vault units = %d, want 0 (ad revenue must not count as paid app units)", vault.Totals.Units)
	}
}

func TestSocialYouTubeCreatorGrowthAndReach(t *testing.T) {
	ctx := context.Background()
	st := openSocialTestStore(t)
	t0 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	insert := func(ev core.Event) {
		t.Helper()
		if _, err := st.InsertEvent(ctx, ev); err != nil {
			t.Fatalf("insert %s: %v", ev.DedupeKey, err)
		}
	}

	insert(core.Event{
		ID:         core.NewIDAt(t0),
		Source:     "youtube",
		Kind:       core.KindSocialProfile,
		App:        "@mira_builds",
		Product:    "Brand",
		OccurredAt: t0,
		ObservedAt: t0,
		Day:        "2026-12-10",
		Quantity:   2000,
		Silent:     true,
		DedupeKey:  "youtube:social_profile:@mira_builds:2026-12-10:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:                 "@mira_builds",
			Followers:               2000,
			Posts:                   40,
			DayViews:                5000,
			DayWatchHours:           120,
			AvgViewDurationSec:      340,
			AvgViewPercentage:       48.5,
			SubscriberViews:         1600,
			NonSubscriberViews:      3400,
			SubscriberWatchHours:    42,
			NonSubscriberWatchHours: 78,
			TrafficSources: []core.SocialTrafficPoint{
				{Source: "browse", Views: 2200, WatchHours: 55},
				{Source: "suggested", Views: 1500, WatchHours: 38},
				{Source: "search", Views: 1300, WatchHours: 27},
			},
		}),
	})

	insert(core.Event{
		ID:         core.NewIDAt(t0),
		Source:     "youtube",
		Kind:       core.KindSocialPost,
		App:        "@mira_builds",
		Product:    "Brand",
		OccurredAt: t0,
		ObservedAt: t0,
		Day:        "2026-12-10",
		Quantity:   4000,
		Silent:     true,
		DedupeKey:  "youtube:social_post:vidGate:2026-12-10:a",
		Payload: mustJSON(t, core.SocialPost{
			PostID:             "vidGate",
			Account:            "@mira_builds",
			Text:               "Gateway Tutorial Video",
			URL:                "https://www.youtube.com/watch?v=vidGate",
			PublishedAt:        t0,
			Impressions:        4000,
			Likes:              280,
			Replies:            35,
			Reposts:            24,
			DurationSeconds:    720,
			WatchHours:         95.5,
			AvgViewDurationSec: 365,
			AvgViewPercentage:  50.7,
			SubscribersGained:  64,
		}),
	})

	insert(core.Event{
		ID:         core.NewIDAt(t0),
		Source:     "youtube",
		Kind:       core.KindSocialReach,
		App:        "@mira_builds",
		Product:    "Brand",
		OccurredAt: t0,
		ObservedAt: t0,
		Day:        "2026-12-10",
		Quantity:   40000,
		Silent:     true,
		DedupeKey:  "youtube:social_reach:@mira_builds:2026-12-10:a",
		Payload: mustJSON(t, core.SocialReach{
			Account:              "@mira_builds",
			ThumbnailImpressions: 40000,
			ThumbnailClicks:      2800, // 7.0% CTR
			ByVideo: map[string]core.SocialVideoReach{
				"vidGate": {Impressions: 30000, Clicks: 2250}, // 7.5% CTR
			},
		}),
	})

	rep, err := st.Scoped("Brand").Social(ctx, "2026-12-10", "2026-12-10")
	if err != nil {
		t.Fatalf("social: %v", err)
	}
	if rep.YouTube == nil {
		t.Fatalf("expected rep.YouTube to be populated")
	}
	yt := rep.YouTube
	if !yt.HasRetention || yt.AvgViewDurationSec != 340 || yt.AvgViewPercentage != 48.5 {
		t.Fatalf("unexpected retention: %+v", yt)
	}
	if !yt.HasAudienceSplit || yt.SubscriberViews != 1600 || yt.NonSubscriberViews != 3400 {
		t.Fatalf("unexpected audience split: %+v", yt)
	}
	if len(yt.TrafficSources) != 3 || yt.TrafficSources[0].Source != "browse" || yt.TrafficSources[0].Views != 2200 {
		t.Fatalf("unexpected traffic sources: %+v", yt.TrafficSources)
	}
	if !yt.HasReach || yt.ThumbnailImpressions != 40000 || yt.ThumbnailCTR != 0.07 {
		t.Fatalf("unexpected reach: %+v", yt)
	}
	if len(yt.Videos) != 1 {
		t.Fatalf("expected 1 youtube video, got %d", len(yt.Videos))
	}
	v := yt.Videos[0]
	if !v.Gateway || v.SubscribersGained != 64 || v.SubscriberRate != 16.0 || v.ThumbnailImpressions != 30000 || v.ThumbnailCTR != 0.075 {
		t.Fatalf("unexpected video row: %+v", v)
	}
}

func TestSocialDailyBySourceBreakdown(t *testing.T) {
	ctx := context.Background()
	st := openSocialTestStore(t)

	insert := func(ev core.Event) {
		t.Helper()
		if _, err := st.InsertEvent(ctx, ev); err != nil {
			t.Fatalf("insert %s: %v", ev.DedupeKey, err)
		}
	}

	day1 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	day3 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// YouTube pre-window baseline on Dec 7, plus Dec 8 & Dec 10 snapshots (Dec 9 carried forward).
	insert(core.Event{
		ID:         core.NewIDAt(day1.Add(-24 * time.Hour)),
		Source:     "youtube",
		Kind:       core.KindSocialProfile,
		App:        "@chan",
		Product:    "Brand",
		OccurredAt: day1.Add(-24 * time.Hour),
		ObservedAt: day1.Add(-24 * time.Hour),
		Day:        "2026-12-07",
		Quantity:   1000,
		Silent:     true,
		DedupeKey:  "youtube:social_profile:@chan:2026-12-07:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@chan",
			Followers: 1000,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(day1),
		Source:     "youtube",
		Kind:       core.KindSocialProfile,
		App:        "@chan",
		Product:    "Brand",
		OccurredAt: day1,
		ObservedAt: day1,
		Day:        "2026-12-08",
		Quantity:   1050,
		Silent:     true,
		DedupeKey:  "youtube:social_profile:@chan:2026-12-08:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:       "@chan",
			Followers:     1050,
			DayViews:      3000,
			DayWatchHours: 42.5,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(day3),
		Source:     "youtube",
		Kind:       core.KindSocialProfile,
		App:        "@chan",
		Product:    "Brand",
		OccurredAt: day3,
		ObservedAt: day3,
		Day:        "2026-12-10",
		Quantity:   1120,
		Silent:     true,
		DedupeKey:  "youtube:social_profile:@chan:2026-12-10:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:       "@chan",
			Followers:     1120,
			DayViews:      4500,
			DayWatchHours: 60.25,
		}),
	})

	// X has snapshots on Dec 8 and Dec 9, plus a post on Dec 8.
	insert(core.Event{
		ID:         core.NewIDAt(day1),
		Source:     "x",
		Kind:       core.KindSocialProfile,
		App:        "@handle",
		Product:    "Brand",
		OccurredAt: day1,
		ObservedAt: day1,
		Day:        "2026-12-08",
		Quantity:   500,
		Silent:     true,
		DedupeKey:  "x:social_profile:@handle:2026-12-08:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@handle",
			Followers: 500,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(day2),
		Source:     "x",
		Kind:       core.KindSocialProfile,
		App:        "@handle",
		Product:    "Brand",
		OccurredAt: day2,
		ObservedAt: day2,
		Day:        "2026-12-09",
		Quantity:   490,
		Silent:     true,
		DedupeKey:  "x:social_profile:@handle:2026-12-09:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@handle",
			Followers: 490,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(day1),
		Source:     "x",
		Kind:       core.KindSocialPost,
		App:        "@handle",
		Product:    "Brand",
		OccurredAt: day1,
		ObservedAt: day1,
		Day:        "2026-12-08",
		Quantity:   1200,
		Silent:     true,
		DedupeKey:  "x:social_post:p1:2026-12-08:a",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "p1",
			Account:     "@handle",
			PublishedAt: day1,
			Impressions: 1200,
		}),
	})

	// Instagram starts mid-window on Dec 9 with two accounts (must aggregate under "instagram").
	insert(core.Event{
		ID:         core.NewIDAt(day2),
		Source:     "instagram",
		Kind:       core.KindSocialProfile,
		App:        "@ig1",
		Product:    "Brand",
		OccurredAt: day2,
		ObservedAt: day2,
		Day:        "2026-12-09",
		Quantity:   200,
		Silent:     true,
		DedupeKey:  "instagram:social_profile:@ig1:2026-12-09:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@ig1",
			Followers: 200,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(day2),
		Source:     "instagram",
		Kind:       core.KindSocialProfile,
		App:        "@ig2",
		Product:    "Brand",
		OccurredAt: day2,
		ObservedAt: day2,
		Day:        "2026-12-09",
		Quantity:   150,
		Silent:     true,
		DedupeKey:  "instagram:social_profile:@ig2:2026-12-09:a",
		Payload: mustJSON(t, core.SocialProfile{
			Account:   "@ig2",
			Followers: 150,
		}),
	})

	// Ad revenue from two sources on Dec 10.
	insert(core.Event{
		ID:         core.NewIDAt(day3),
		Source:     "youtube",
		Kind:       core.KindAdRevenue,
		App:        "@chan",
		Product:    "Brand",
		OccurredAt: day3,
		ObservedAt: day3,
		Day:        "2026-12-10",
		AmountBase: 18.4,
		IsLedger:   true,
		Silent:     true,
		DedupeKey:  "youtube:ad_revenue:@chan:2026-12-10:a",
		Payload: mustJSON(t, core.SocialRevenue{
			Account:          "@chan",
			Currency:         "USD",
			EstimatedRevenue: 18.4,
		}),
	})
	insert(core.Event{
		ID:         core.NewIDAt(day3),
		Source:     "x",
		Kind:       core.KindAdRevenue,
		App:        "@handle",
		Product:    "Brand",
		OccurredAt: day3,
		ObservedAt: day3,
		Day:        "2026-12-10",
		AmountBase: 6.25,
		IsLedger:   true,
		Silent:     true,
		DedupeKey:  "x:ad_revenue:@handle:2026-12-10:a",
		Payload: mustJSON(t, core.SocialRevenue{
			Account:          "@handle",
			Currency:         "USD",
			EstimatedRevenue: 6.25,
		}),
	})

	rep, err := st.Scoped("Brand").Social(ctx, "2026-12-08", "2026-12-10")
	if err != nil {
		t.Fatalf("social: %v", err)
	}
	if len(rep.Days) != 3 {
		t.Fatalf("expected 3 days, got %d", len(rep.Days))
	}

	// Day 1 (Dec 8): youtube=1050 (+50 vs Dec 7), x=500 (first snapshot, no delta), instagram absent.
	d0 := rep.Days[0]
	if d0.Followers == nil || *d0.Followers != 1550 {
		t.Fatalf("day0 followers = %v, want 1550", d0.Followers)
	}
	if d0.FollowersBySource["youtube"] != 1050 || d0.FollowersBySource["x"] != 500 {
		t.Fatalf("day0 followers_by_source = %+v", d0.FollowersBySource)
	}
	if _, ok := d0.FollowersBySource["instagram"]; ok {
		t.Fatalf("day0 should not have instagram followers yet: %+v", d0.FollowersBySource)
	}
	if d0.NetFollowers != 50 || d0.NetFollowersBySource["youtube"] != 50 || len(d0.NetFollowersBySource) != 1 {
		t.Fatalf("day0 net_followers = %d, by_source = %+v", d0.NetFollowers, d0.NetFollowersBySource)
	}
	if d0.Impressions != 4200 || d0.ImpressionsBySource["youtube"] != 3000 || d0.ImpressionsBySource["x"] != 1200 {
		t.Fatalf("day0 impressions = %d, by_source = %+v", d0.Impressions, d0.ImpressionsBySource)
	}
	if d0.WatchHours != 42.5 || d0.WatchHoursBySource["youtube"] != 42.5 {
		t.Fatalf("day0 watch_hours = %v, by_source = %+v", d0.WatchHours, d0.WatchHoursBySource)
	}

	// Day 2 (Dec 9): youtube carried forward (1050), x=490 (-10), instagram=350 (200+150, no delta).
	d1 := rep.Days[1]
	if d1.Followers == nil || *d1.Followers != 1890 {
		t.Fatalf("day1 followers = %v, want 1890", d1.Followers)
	}
	if d1.FollowersBySource["youtube"] != 1050 || d1.FollowersBySource["x"] != 490 || d1.FollowersBySource["instagram"] != 350 {
		t.Fatalf("day1 followers_by_source = %+v", d1.FollowersBySource)
	}
	if d1.NetFollowers != -10 || d1.NetFollowersBySource["x"] != -10 || len(d1.NetFollowersBySource) != 1 {
		t.Fatalf("day1 net_followers = %d, by_source = %+v", d1.NetFollowers, d1.NetFollowersBySource)
	}

	// Day 3 (Dec 10): youtube=1120 (+70), x carried forward (490), instagram carried forward (350), revenue split.
	d2 := rep.Days[2]
	if d2.Followers == nil || *d2.Followers != 1960 {
		t.Fatalf("day2 followers = %v, want 1960", d2.Followers)
	}
	if d2.NetFollowers != 70 || d2.NetFollowersBySource["youtube"] != 70 {
		t.Fatalf("day2 net_followers = %d, by_source = %+v", d2.NetFollowers, d2.NetFollowersBySource)
	}
	if d2.RevenueBase != 24.65 || d2.RevenueBaseBySource["youtube"] != 18.4 || d2.RevenueBaseBySource["x"] != 6.25 {
		t.Fatalf("day2 revenue = %v, by_source = %+v", d2.RevenueBase, d2.RevenueBaseBySource)
	}
}

func TestSocialThreadsAndTikTokGoalsAndBySourceSeries(t *testing.T) {
	ctx := context.Background()
	st := openSocialTestStore(t)
	t0 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	insert := func(ev core.Event) {
		t.Helper()
		if _, err := st.InsertEvent(ctx, ev); err != nil {
			t.Fatalf("insert %s: %v", ev.DedupeKey, err)
		}
	}

	// Threads account: 1,400 followers (no native monetization goals invented).
	insert(core.Event{
		ID: core.NewIDAt(t0), Source: "threads", Kind: core.KindSocialProfile,
		App: "@nick.threads", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-10", Quantity: 1400, Silent: true,
		DedupeKey: "threads:social_profile:nick.threads:2026-12-10:1",
		Payload:   mustJSON(t, core.SocialProfile{Account: "@nick.threads", Followers: 1400}),
	})
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(time.Minute)), Source: "threads", Kind: core.KindSocialPost,
		App: "@nick.threads", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-10", Quantity: 4200, Silent: true,
		DedupeKey: "threads:social_post:th1:2026-12-10:1",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "th1",
			Account:     "@nick.threads",
			Text:        "Shipping Threads tracking in Loot",
			URL:         "https://www.threads.com/@nick.threads/post/th1",
			PublishedAt: t0,
			Impressions: 4200,
			Likes:       180,
			Replies:     22,
			Reposts:     35,
			Quotes:      8,
		}),
	})

	// TikTok account: 2,500 followers (meets LIVE 1k, below Creator Rewards 10k).
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(2 * time.Minute)), Source: "tiktok", Kind: core.KindSocialProfile,
		App: "@nick_tok", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-10", Quantity: 2500, Silent: true,
		DedupeKey: "tiktok:social_profile:nick_tok:2026-12-10:1",
		Payload:   mustJSON(t, core.SocialProfile{Account: "@nick_tok", Followers: 2500, Following: 120, Posts: 42}),
	})
	// One TikTok video inside 30d window (85k views) and one outside 30d window
	// (40k views, 45 days ago) to verify Impressions30d vs Impressions90d.
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(3 * time.Minute)), Source: "tiktok", Kind: core.KindSocialPost,
		App: "@nick_tok", Product: "Brand", OccurredAt: t0, ObservedAt: t0,
		Day: "2026-12-10", Quantity: 85000, Silent: true,
		DedupeKey: "tiktok:social_post:tt1:2026-12-10:1",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "tt1",
			Account:     "@nick_tok",
			Text:        "60s indie dev breakdown",
			URL:         "https://www.tiktok.com/@nick_tok/video/1",
			PublishedAt: t0,
			Impressions: 85000,
			Likes:       4200,
			Replies:     190,
			Reposts:     310,
		}),
	})
	oldTime := t0.AddDate(0, 0, -45)
	insert(core.Event{
		ID: core.NewIDAt(t0.Add(4 * time.Minute)), Source: "tiktok", Kind: core.KindSocialPost,
		App: "@nick_tok", Product: "Brand", OccurredAt: oldTime, ObservedAt: t0,
		Day: "2026-10-26", Quantity: 40000, Silent: true,
		DedupeKey: "tiktok:social_post:tt_old:2026-10-26:1",
		Payload: mustJSON(t, core.SocialPost{
			PostID:      "tt_old",
			Account:     "@nick_tok",
			Text:        "Older clip",
			PublishedAt: oldTime,
			Impressions: 40000,
			Likes:       1200,
		}),
	})

	rep, err := st.Scoped("Brand").Social(ctx, "2026-12-01", "2026-12-10")
	if err != nil {
		t.Fatalf("social: %v", err)
	}
	if len(rep.Accounts) != 2 {
		t.Fatalf("expected 2 accounts (threads + tiktok), got %d", len(rep.Accounts))
	}
	if rep.Accounts[0].Source != "threads" || rep.Accounts[0].SourceName != "Threads" {
		t.Fatalf("unexpected first account: %+v", rep.Accounts[0])
	}
	ttAcc := rep.Accounts[1]
	if ttAcc.Source != "tiktok" || ttAcc.SourceName != "TikTok" {
		t.Fatalf("unexpected second account: %+v", ttAcc)
	}
	if ttAcc.Impressions30d != 85000 || ttAcc.Impressions90d != 125000 {
		t.Fatalf("tiktok rolling views = 30d:%d 90d:%d, want 85000 / 125000", ttAcc.Impressions30d, ttAcc.Impressions90d)
	}
	// Verify stacked chart per-platform maps include both threads and tiktok.
	lastDay := rep.Days[len(rep.Days)-1]
	if lastDay.FollowersBySource["threads"] != 1400 || lastDay.FollowersBySource["tiktok"] != 2500 {
		t.Fatalf("unexpected followers_by_source: %+v", lastDay.FollowersBySource)
	}
	if lastDay.ImpressionsBySource["threads"] != 4200 || lastDay.ImpressionsBySource["tiktok"] != 85000 {
		t.Fatalf("unexpected impressions_by_source: %+v", lastDay.ImpressionsBySource)
	}
	if len(rep.Goals) != 3 {
		t.Fatalf("expected 3 goals (all TikTok, none for Threads), got %d: %+v", len(rep.Goals), rep.Goals)
	}
	if rep.Goals[0].Program != "TikTok LIVE" || !rep.Goals[0].Met {
		t.Fatalf("unexpected TikTok LIVE goal: %+v", rep.Goals[0])
	}
	if rep.Goals[1].Program != "Creator Rewards Program" || rep.Goals[1].Metric != "followers" || rep.Goals[1].Met {
		t.Fatalf("unexpected TikTok followers goal: %+v", rep.Goals[1])
	}
	if rep.Goals[2].Program != "Creator Rewards Program" || rep.Goals[2].Metric != "impressions_30d" || rep.Goals[2].Current != 85000 || rep.Goals[2].Target != 100000 || rep.Goals[2].Met {
		t.Fatalf("unexpected TikTok 30d views goal: %+v", rep.Goals[2])
	}
}
