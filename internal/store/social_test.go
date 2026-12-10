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
