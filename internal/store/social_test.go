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
