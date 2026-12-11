package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"time"

	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/pipeline"
)

const (
	demoBrandProduct       = "Personal Brand"
	demoXHandle            = "@mira_builds"
	demoXDisplayName       = "Mira Chen"
	demoXURL               = "https://x.com/mira_builds"
	demoIGHandle           = "@mira.builds"
	demoIGDisplayName      = "Mira Chen"
	demoIGURL              = "https://www.instagram.com/mira.builds/"
	demoFBHandle           = "@mirabuilds"
	demoFBDisplayName      = "Mira Builds"
	demoFBURL              = "https://www.facebook.com/mirabuilds"
	demoYTHandle           = "@mira_builds"
	demoYTChannelID        = "UCmiraBuildsDemoChan001"
	demoYTDisplayName      = "Mira Builds"
	demoYTURL              = "https://www.youtube.com/@mira_builds"
	demoThreadsHandle      = "@mira.builds"
	demoThreadsDisplayName = "Mira Chen"
	demoThreadsURL         = "https://www.threads.com/@mira.builds"
	demoTikTokHandle       = "@mira_builds"
	demoTikTokDisplayName  = "Mira Chen"
	demoTikTokURL          = "https://www.tiktok.com/@mira_builds"
)

var demoPostTexts = []string{
	"Shipped a tiny quality-of-life update to Lumen Notes today. Retention bumped 4% in a week.",
	"Hot take: your first 100 paying customers come from replying thoughtfully, not posting threads.",
	"Rebuilt our onboarding flow from 6 screens down to 2. Trial starts nearly doubled overnight.",
	"Behind the scenes: running three indie apps on one $6/mo VPS with SQLite and zero regrets.",
	"Spent the morning answering every support email personally. Three of them turned into annual upgrades.",
	"Why I stopped checking App Store Connect 14 times a day and built a single dashboard instead.",
	"Pricing experiment update: raising annual from $29 to $39 kept conversion flat and lifted revenue 31%.",
	"Unpopular opinion: shipping ugly v1 in a weekend beats polishing v0 in Figma for three months.",
	"New Orbit Weather widget is live on iOS and Android. Took two evenings and already our top-requested feature.",
	"Three lessons from crossing 1,000 active users on Linux with zero ad spend.",
	"Monthly indie numbers are in — sharing the honest breakdown of what worked and what flopped.",
	"Deleted 4,000 lines of clever abstraction today. The codebase finally feels fast to work in again.",
	"Bookmark this: the 5 metrics I actually watch every morning as a solo founder.",
	"Just fixed a crash that only hit Pixel users on Tuesdays. Sometimes indie dev feels like detective work.",
	"Trying something new: posting a 60-second demo clip every time I ship a feature.",
	"A user emailed to say Tidewatch helped them plan their kayak trip. Days like this keep me building.",
	"Design tip for developer tools: dark mode is table stakes, crisp typography is the real differentiator.",
	"Weekend build log: adding daily chests to turn boring revenue reports into something fun to open.",
}

var demoBreakoutTexts = []string{
	"I replaced five SaaS analytics dashboards with one self-hosted Go binary. Here is the architecture and what I learned:",
	"Breakdown of how I grew three tiny indie apps to $4k MRR while building in public (real numbers, no fluff):",
	"We cut our onboarding from 6 steps to 2 and trial conversions jumped 84%. Side-by-side comparison:",
	"Everything I wish I knew before launching a subscription app on both App Store and Google Play:",
}

// socialStateAt computes the deterministic standing counts of the demo X
// account on day `index` of a `span`-day window. Pure function of (seed, index,
// span) so catch-up runs and fresh seeds agree down to the follower.
func (d *Demo) socialStateAt(index, span int) (followers, following, posts, listed int) {
	if index < 0 {
		return 190, 210, 84, 4
	}
	f := 190.0
	fg := 210.0
	po := 84
	li := 4.0
	for i := 0; i <= index; i++ {
		rng := d.socialRNG(i)
		prog := 0.0
		if span > 1 {
			prog = float64(i) / float64(span-1)
		}
		// Base daily gain accelerates as the audience compounds.
		gain := 3.5 + 11.0*prog + rng.Float64()*5.0
		if isDemoBreakoutDay(i, span) {
			gain += 48 + rng.Float64()*35
		}
		if i == span-5 && span > 10 {
			// Best day: newsletter + breakout post.
			gain += 85 + rng.Float64()*20
		}
		f += gain
		if rng.Float64() < 0.45 {
			fg += 1
		}
		po += demoPostCountForDay(i, span, rng)
		if rng.Float64() < 0.25 {
			li += 1
		}
	}
	return int(math.Round(f)), int(math.Round(fg)), po, int(math.Round(li))
}

func (d *Demo) socialRNG(index int) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:x-social:%d", d.opts.Seed, index)
	s1 := h.Sum64()
	fmt.Fprintf(h, ":2")
	s2 := h.Sum64()
	return rand.New(rand.NewPCG(s1, s2))
}

func isDemoBreakoutDay(index, span int) bool {
	if span < 12 {
		return false
	}
	if index == span-5 {
		return true
	}
	// Sprinkle a few breakout posts across the window, including one ~12 days ago.
	return index == span-14 || index == span-34 || index == span-68
}

func demoPostCountForDay(index, span int, rng *rand.Rand) int {
	if isDemoBreakoutDay(index, span) {
		return 2
	}
	r := rng.Float64()
	switch {
	case r < 0.28:
		return 0
	case r < 0.78:
		return 1
	default:
		return 2
	}
}

// socialDay generates one day of realistic X personal-brand history: daily
// profile snapshot, published posts with impressions & bookmarks, follower
// milestones, breakout post drops, and a daily chest summary.
func (d *Demo) socialDay(ctx context.Context, pipe *pipeline.Pipeline, p dayPlan) error {
	followers, following, totalPosts, listed := d.socialStateAt(p.index, p.span)
	prevFollowers, _, _, _ := d.socialStateAt(p.index-1, p.span)
	netFollowers := followers - prevFollowers

	rng := d.socialRNG(p.index)
	// Advance rng past the state-curve draws so post metrics stay deterministic
	// and independent of the app RNG.
	_ = rng.Float64()
	postCount := demoPostCountForDay(p.index, p.span, d.socialRNG(p.index+10_000))

	// 1. Silent profile snapshot for the day.
	profile := core.SocialProfile{
		Account:     demoXHandle,
		AccountID:   "demo-x-1",
		DisplayName: demoXDisplayName,
		URL:         demoXURL,
		Followers:   followers,
		Following:   following,
		Posts:       totalPosts,
		Listed:      listed,
	}
	profilePayload, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("demo: encode social profile: %w", err)
	}
	snapAt := p.day.Add(22 * time.Hour)
	if err := d.ingest(ctx, pipe, core.Event{
		ID:         core.NewIDAt(snapAt),
		Source:     "x",
		Kind:       core.KindSocialProfile,
		App:        demoXHandle,
		OccurredAt: snapAt,
		ObservedAt: snapAt,
		Day:        p.date,
		Quantity:   followers,
		Silent:     true,
		DedupeKey:  core.SocialSnapshotKey("x", core.KindSocialProfile, "mira_builds", p.date, followers, following, totalPosts, listed),
		Payload:    profilePayload,
	}); err != nil {
		return err
	}

	// 2. Follower milestone drops (skip day 0 baseline).
	if p.index > 0 {
		prevRung := core.SocialFollowerMilestone(prevFollowers)
		for _, rung := range core.SocialFollowerMilestones {
			if rung > prevRung && followers >= rung {
				mp, _ := json.Marshal(map[string]any{
					"account":   demoXHandle,
					"followers": followers,
					"milestone": rung,
					"url":       demoXURL,
				})
				at := p.day.Add(18 * time.Hour)
				if err := d.ingest(ctx, pipe, core.Event{
					ID:         core.NewIDAt(at),
					Source:     "x",
					Kind:       core.KindFollowersMilestone,
					App:        demoXHandle,
					OccurredAt: at,
					ObservedAt: at,
					Day:        p.date,
					Quantity:   rung,
					DedupeKey:  fmt.Sprintf("x:%s:mira_builds:%d", core.KindFollowersMilestone, rung),
					Payload:    mp,
				}); err != nil {
					return err
				}
			}
		}
	}

	// 3. Posts published today + breakout drops.
	var dayImpr, dayEng, dayBm int
	breakoutToday := isDemoBreakoutDay(p.index, p.span)
	for i := 0; i < postCount; i++ {
		pub := p.day.Add(time.Duration(10+i*5)*time.Hour + time.Duration(rng.IntN(45))*time.Minute)
		postID := fmt.Sprintf("demo-%s-%d", p.date, i+1)
		isBreakout := breakoutToday && i == 0

		var text string
		var impr, likes, replies, reposts, quotes, bookmarks int
		if isBreakout {
			text = demoBreakoutTexts[(p.index/7)%len(demoBreakoutTexts)]
			impr = 18_000 + rng.IntN(26_000)
			if p.bestDay() {
				impr = 54_000 + rng.IntN(16_000)
			}
			likes = int(float64(impr) * (0.018 + rng.Float64()*0.012))
			replies = max(8, likes/10)
			reposts = max(6, likes/7)
			quotes = max(2, likes/30)
			bookmarks = int(float64(impr) * (0.0045 + rng.Float64()*0.003))
		} else {
			text = demoPostTexts[(p.index*3+i)%len(demoPostTexts)]
			scale := 0.5 + p.progress()*1.4
			impr = int((450 + float64(rng.IntN(1900))) * scale)
			likes = max(2, int(float64(impr)*(0.014+rng.Float64()*0.018)))
			replies = max(1, likes/6)
			reposts = likes / 9
			quotes = likes / 25
			bookmarks = max(1, int(float64(impr)*(0.002+rng.Float64()*0.004)))
		}

		sp := core.SocialPost{
			PostID:      postID,
			Account:     demoXHandle,
			Text:        text,
			URL:         fmt.Sprintf("%s/status/%s", demoXURL, postID),
			PublishedAt: pub,
			Impressions: impr,
			Likes:       likes,
			Replies:     replies,
			Reposts:     reposts,
			Quotes:      quotes,
			Bookmarks:   bookmarks,
		}
		postPayload, err := json.Marshal(sp)
		if err != nil {
			return fmt.Errorf("demo: encode social post: %w", err)
		}

		dayImpr += impr
		dayBm += bookmarks
		dayEng += sp.Engagements()

		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(pub),
			Source:     "x",
			Kind:       core.KindSocialPost,
			App:        demoXHandle,
			OccurredAt: pub,
			ObservedAt: pub,
			Day:        p.date,
			Quantity:   impr,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey("x", core.KindSocialPost, postID, p.date, impr, likes, replies, reposts, quotes, bookmarks),
			Payload:    postPayload,
		}); err != nil {
			return err
		}

		if isBreakout && p.index > 0 {
			dropAt := pub.Add(2 * time.Hour)
			if err := d.ingest(ctx, pipe, core.Event{
				ID:         core.NewIDAt(dropAt),
				Source:     "x",
				Kind:       core.KindPostBreakout,
				App:        demoXHandle,
				OccurredAt: dropAt,
				ObservedAt: dropAt,
				Day:        p.date,
				Quantity:   impr,
				DedupeKey:  fmt.Sprintf("x:%s:%s", core.KindPostBreakout, postID),
				Payload:    postPayload,
			}); err != nil {
				return err
			}
		}
	}

	// 4. Daily chest summary (skip day 0 so day 0 doesn't record a fake baseline spike).
	if p.index > 0 {
		sum := core.SocialDaySummary{
			Account:      demoXHandle,
			URL:          demoXURL,
			Followers:    followers,
			NetFollowers: netFollowers,
			Following:    following,
			Posts:        postCount,
			Impressions:  dayImpr,
			Engagements:  dayEng,
			Bookmarks:    dayBm,
		}
		sumPayload, err := json.Marshal(sum)
		if err != nil {
			return fmt.Errorf("demo: encode social day summary: %w", err)
		}
		qty := max(netFollowers, 0)
		at := p.day.Add(23*time.Hour + 45*time.Minute)
		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(at),
			Source:     "x",
			Kind:       core.KindSocialDay,
			App:        demoXHandle,
			OccurredAt: at,
			ObservedAt: at,
			Day:        p.date,
			Quantity:   qty,
			Chest:      true,
			DedupeKey:  fmt.Sprintf("x:%s:mira_builds:%s", core.KindSocialDay, p.date),
			Payload:    sumPayload,
		}); err != nil {
			return err
		}
	}

	return d.instagramSocialDay(ctx, pipe, p)
}

var demoIGPostTexts = []string{
	"60-second Reel: how I turned boring app revenue spreadsheets into loot drops.",
	"Desk setup & morning metrics check before writing a single line of Swift.",
	"Before & after: cutting our onboarding from 6 screens down to 2.",
	"Carousel: 5 indie app metrics worth checking once a day (and 5 to ignore).",
	"Shipping Orbit Weather's new lock-screen widget — timelapse from Sketch to App Store.",
	"Behind the scenes running three apps on a single $6 VPS with SQLite.",
	"How a 3-day pricing test bumped annual revenue 31% without hurting trials.",
	"Quick Reel: fixing a Pixel-only crash live with Android vitals boss fights.",
	"Weekend build log: adding daily chests and sound effects to our dashboard.",
	"Monthly indie revenue breakdown — honest numbers from month 8 of building in public.",
}

var demoIGBreakoutTexts = []string{
	"Reel: I replaced 5 analytics dashboards with one self-hosted Go binary (full tour)",
	"Reel: How cutting our onboarding in half doubled free-to-paid conversions",
	"Carousel: Everything I learned growing 3 indie apps to $4k MRR solo",
}

func (d *Demo) igSocialRNG(index int) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:ig-social:%d", d.opts.Seed, index)
	s1 := h.Sum64()
	fmt.Fprintf(h, ":2")
	s2 := h.Sum64()
	return rand.New(rand.NewPCG(s1, s2))
}

func isDemoIGBreakoutDay(index, span int) bool {
	if span < 12 {
		return false
	}
	return index == span-9 || index == span-27 || index == span-61
}

func demoIGPostCountForDay(index, span int, rng *rand.Rand) int {
	if isDemoIGBreakoutDay(index, span) {
		return 1
	}
	if rng.Float64() < 0.42 {
		return 1
	}
	return 0
}

func (d *Demo) igSocialStateAt(index, span int) (followers, following, posts int) {
	if index < 0 {
		return 140, 165, 38
	}
	f := 140.0
	fg := 165.0
	po := 38
	for i := 0; i <= index; i++ {
		rng := d.igSocialRNG(i)
		prog := 0.0
		if span > 1 {
			prog = float64(i) / float64(span-1)
		}
		gain := 2.5 + 8.5*prog + rng.Float64()*4.0
		if isDemoIGBreakoutDay(i, span) {
			gain += 65 + rng.Float64()*40
		}
		f += gain
		if rng.Float64() < 0.30 {
			fg += 1
		}
		po += demoIGPostCountForDay(i, span, rng)
	}
	return int(math.Round(f)), int(math.Round(fg)), po
}

// instagramSocialDay generates one day of realistic Instagram personal-brand
// history: daily profile snapshot, published Reels/posts with views, saves,
// shares, likes & comments, follower milestones, breakout drops, and daily
// chest summary.
func (d *Demo) instagramSocialDay(ctx context.Context, pipe *pipeline.Pipeline, p dayPlan) error {
	followers, following, totalPosts := d.igSocialStateAt(p.index, p.span)
	prevFollowers, _, _ := d.igSocialStateAt(p.index-1, p.span)
	netFollowers := followers - prevFollowers

	rng := d.igSocialRNG(p.index)
	_ = rng.Float64()
	postCount := demoIGPostCountForDay(p.index, p.span, d.igSocialRNG(p.index+10_000))

	// 1. Silent profile snapshot.
	profile := core.SocialProfile{
		Account:     demoIGHandle,
		AccountID:   "demo-ig-1",
		DisplayName: demoIGDisplayName,
		URL:         demoIGURL,
		Followers:   followers,
		Following:   following,
		Posts:       totalPosts,
	}
	profilePayload, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("demo: encode ig social profile: %w", err)
	}
	snapAt := p.day.Add(22*time.Hour + 15*time.Minute)
	if err := d.ingest(ctx, pipe, core.Event{
		ID:         core.NewIDAt(snapAt),
		Source:     "instagram",
		Kind:       core.KindSocialProfile,
		App:        demoIGHandle,
		OccurredAt: snapAt,
		ObservedAt: snapAt,
		Day:        p.date,
		Quantity:   followers,
		Silent:     true,
		DedupeKey:  core.SocialSnapshotKey("instagram", core.KindSocialProfile, "mira.builds", p.date, followers, following, totalPosts),
		Payload:    profilePayload,
	}); err != nil {
		return err
	}

	// 2. Follower milestones (skip day 0 baseline).
	if p.index > 0 {
		prevRung := core.SocialFollowerMilestone(prevFollowers)
		for _, rung := range core.SocialFollowerMilestones {
			if rung > prevRung && followers >= rung {
				mp, _ := json.Marshal(map[string]any{
					"account":   demoIGHandle,
					"followers": followers,
					"milestone": rung,
					"url":       demoIGURL,
				})
				at := p.day.Add(18*time.Hour + 30*time.Minute)
				if err := d.ingest(ctx, pipe, core.Event{
					ID:         core.NewIDAt(at),
					Source:     "instagram",
					Kind:       core.KindFollowersMilestone,
					App:        demoIGHandle,
					OccurredAt: at,
					ObservedAt: at,
					Day:        p.date,
					Quantity:   rung,
					DedupeKey:  fmt.Sprintf("instagram:%s:mira.builds:%d", core.KindFollowersMilestone, rung),
					Payload:    mp,
				}); err != nil {
					return err
				}
			}
		}
	}

	// 3. Reels/posts published today + breakout drops.
	var dayViews, dayEng, daySaves int
	breakoutToday := isDemoIGBreakoutDay(p.index, p.span)
	for i := 0; i < postCount; i++ {
		pub := p.day.Add(time.Duration(13+i*4)*time.Hour + time.Duration(rng.IntN(45))*time.Minute)
		postID := fmt.Sprintf("demo-ig-%s-%d", p.date, i+1)
		isBreakout := breakoutToday && i == 0

		var text string
		var views, likes, comments, shares, saves int
		if isBreakout {
			text = demoIGBreakoutTexts[(p.index/11)%len(demoIGBreakoutTexts)]
			views = 22_000 + rng.IntN(30_000)
			likes = int(float64(views) * (0.035 + rng.Float64()*0.02))
			comments = max(12, likes/18)
			shares = max(15, likes/10)
			saves = int(float64(views) * (0.008 + rng.Float64()*0.005))
		} else {
			text = demoIGPostTexts[(p.index*2+i)%len(demoIGPostTexts)]
			scale := 0.55 + p.progress()*1.35
			views = int((650 + float64(rng.IntN(2400))) * scale)
			likes = max(6, int(float64(views)*(0.03+rng.Float64()*0.025)))
			comments = max(1, likes/15)
			shares = max(1, likes/14)
			saves = max(2, int(float64(views)*(0.004+rng.Float64()*0.006)))
		}

		sp := core.SocialPost{
			PostID:      postID,
			Account:     demoIGHandle,
			Text:        text,
			URL:         fmt.Sprintf("https://www.instagram.com/reel/%s/", postID),
			PublishedAt: pub,
			Impressions: views,
			Likes:       likes,
			Replies:     comments,
			Reposts:     shares,
			Bookmarks:   saves,
		}
		postPayload, err := json.Marshal(sp)
		if err != nil {
			return fmt.Errorf("demo: encode ig social post: %w", err)
		}

		dayViews += views
		daySaves += saves
		dayEng += sp.Engagements()

		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(pub),
			Source:     "instagram",
			Kind:       core.KindSocialPost,
			App:        demoIGHandle,
			OccurredAt: pub,
			ObservedAt: pub,
			Day:        p.date,
			Quantity:   views,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey("instagram", core.KindSocialPost, postID, p.date, views, likes, comments, shares, 0, saves),
			Payload:    postPayload,
		}); err != nil {
			return err
		}

		if isBreakout && p.index > 0 {
			dropAt := pub.Add(2 * time.Hour)
			if err := d.ingest(ctx, pipe, core.Event{
				ID:         core.NewIDAt(dropAt),
				Source:     "instagram",
				Kind:       core.KindPostBreakout,
				App:        demoIGHandle,
				OccurredAt: dropAt,
				ObservedAt: dropAt,
				Day:        p.date,
				Quantity:   views,
				DedupeKey:  fmt.Sprintf("instagram:%s:%s", core.KindPostBreakout, postID),
				Payload:    postPayload,
			}); err != nil {
				return err
			}
		}
	}

	// 4. Daily chest summary (skip day 0).
	if p.index > 0 {
		sum := core.SocialDaySummary{
			Account:      demoIGHandle,
			URL:          demoIGURL,
			Followers:    followers,
			NetFollowers: netFollowers,
			Following:    following,
			Posts:        postCount,
			Impressions:  dayViews,
			Engagements:  dayEng,
			Bookmarks:    daySaves,
		}
		sumPayload, err := json.Marshal(sum)
		if err != nil {
			return fmt.Errorf("demo: encode ig social day summary: %w", err)
		}
		qty := max(netFollowers, 0)
		at := p.day.Add(23*time.Hour + 50*time.Minute)
		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(at),
			Source:     "instagram",
			Kind:       core.KindSocialDay,
			App:        demoIGHandle,
			OccurredAt: at,
			ObservedAt: at,
			Day:        p.date,
			Quantity:   qty,
			Chest:      true,
			DedupeKey:  fmt.Sprintf("instagram:%s:mira.builds:%s", core.KindSocialDay, p.date),
			Payload:    sumPayload,
		}); err != nil {
			return err
		}
	}

	return d.facebookSocialDay(ctx, pipe, p)
}

var demoFBPostTexts = []string{
	"New Lumen Notes update is live — faster sync and a cleaner daily review.",
	"Behind the scenes of running three indie apps on one tiny self-hosted server.",
	"Orbit Weather's new lock-screen widget just crossed 5,000 installs!",
	"Monthly indie build log: what worked, what flopped, and what we're shipping next.",
	"Tidewatch v2.4 adds offline tide tables for coastal kayakers.",
	"Thank you to everyone who left a 5-star review this week — we read every single one.",
}

func (d *Demo) fbSocialRNG(index int) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:fb-social:%d", d.opts.Seed, index)
	s1 := h.Sum64()
	fmt.Fprintf(h, ":2")
	s2 := h.Sum64()
	return rand.New(rand.NewPCG(s1, s2))
}

func (d *Demo) fbSocialStateAt(index, span int) int {
	if index < 0 {
		return 110
	}
	f := 110.0
	for i := 0; i <= index; i++ {
		rng := d.fbSocialRNG(i)
		prog := 0.0
		if span > 1 {
			prog = float64(i) / float64(span-1)
		}
		gain := 1.5 + 5.0*prog + rng.Float64()*2.5
		if i == span-18 && span > 20 {
			gain += 45 + rng.Float64()*20
		}
		f += gain
	}
	return int(math.Round(f))
}

func (d *Demo) facebookSocialDay(ctx context.Context, pipe *pipeline.Pipeline, p dayPlan) error {
	followers := d.fbSocialStateAt(p.index, p.span)
	prevFollowers := d.fbSocialStateAt(p.index-1, p.span)
	netFollowers := followers - prevFollowers

	rng := d.fbSocialRNG(p.index)
	_ = rng.Float64()

	profile := core.SocialProfile{
		Account:     demoFBHandle,
		AccountID:   "demo-fb-1",
		DisplayName: demoFBDisplayName,
		URL:         demoFBURL,
		Followers:   followers,
	}
	profilePayload, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("demo: encode fb social profile: %w", err)
	}
	snapAt := p.day.Add(22*time.Hour + 30*time.Minute)
	if err := d.ingest(ctx, pipe, core.Event{
		ID:         core.NewIDAt(snapAt),
		Source:     "facebook",
		Kind:       core.KindSocialProfile,
		App:        demoFBHandle,
		OccurredAt: snapAt,
		ObservedAt: snapAt,
		Day:        p.date,
		Quantity:   followers,
		Silent:     true,
		DedupeKey:  core.SocialSnapshotKey("facebook", core.KindSocialProfile, "mirabuilds", p.date, followers),
		Payload:    profilePayload,
	}); err != nil {
		return err
	}

	if p.index > 0 {
		prevRung := core.SocialFollowerMilestone(prevFollowers)
		for _, rung := range core.SocialFollowerMilestones {
			if rung > prevRung && followers >= rung {
				mp, _ := json.Marshal(map[string]any{
					"account":   demoFBHandle,
					"followers": followers,
					"milestone": rung,
					"url":       demoFBURL,
				})
				at := p.day.Add(19 * time.Hour)
				if err := d.ingest(ctx, pipe, core.Event{
					ID:         core.NewIDAt(at),
					Source:     "facebook",
					Kind:       core.KindFollowersMilestone,
					App:        demoFBHandle,
					OccurredAt: at,
					ObservedAt: at,
					Day:        p.date,
					Quantity:   rung,
					DedupeKey:  fmt.Sprintf("facebook:%s:mirabuilds:%d", core.KindFollowersMilestone, rung),
					Payload:    mp,
				}); err != nil {
					return err
				}
			}
		}
	}

	var dayViews, dayEng, postCount int
	isBreakout := p.span > 20 && p.index == p.span-18
	if isBreakout || rng.Float64() < 0.28 {
		postCount = 1
		pub := p.day.Add(15*time.Hour + time.Duration(rng.IntN(45))*time.Minute)
		postID := fmt.Sprintf("demo-fb-%s-1", p.date)
		views := int((450 + float64(rng.IntN(1600))) * (0.5 + p.progress()*1.2))
		if isBreakout {
			views = 16_000 + rng.IntN(14_000)
		}
		likes := max(4, int(float64(views)*(0.025+rng.Float64()*0.02)))
		comments := max(1, likes/12)
		shares := max(1, likes/10)

		sp := core.SocialPost{
			PostID:      postID,
			Account:     demoFBHandle,
			Text:        demoFBPostTexts[p.index%len(demoFBPostTexts)],
			URL:         fmt.Sprintf("%s/posts/%s", demoFBURL, postID),
			PublishedAt: pub,
			Impressions: views,
			Likes:       likes,
			Replies:     comments,
			Reposts:     shares,
		}
		postPayload, err := json.Marshal(sp)
		if err != nil {
			return fmt.Errorf("demo: encode fb social post: %w", err)
		}
		dayViews = views
		dayEng = sp.Engagements()

		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(pub),
			Source:     "facebook",
			Kind:       core.KindSocialPost,
			App:        demoFBHandle,
			OccurredAt: pub,
			ObservedAt: pub,
			Day:        p.date,
			Quantity:   views,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey("facebook", core.KindSocialPost, postID, p.date, views, likes, comments, shares, 0, 0),
			Payload:    postPayload,
		}); err != nil {
			return err
		}
		if isBreakout && p.index > 0 {
			dropAt := pub.Add(2 * time.Hour)
			if err := d.ingest(ctx, pipe, core.Event{
				ID:         core.NewIDAt(dropAt),
				Source:     "facebook",
				Kind:       core.KindPostBreakout,
				App:        demoFBHandle,
				OccurredAt: dropAt,
				ObservedAt: dropAt,
				Day:        p.date,
				Quantity:   views,
				DedupeKey:  fmt.Sprintf("facebook:%s:%s", core.KindPostBreakout, postID),
				Payload:    postPayload,
			}); err != nil {
				return err
			}
		}
	}

	if p.index > 0 {
		sum := core.SocialDaySummary{
			Account:      demoFBHandle,
			URL:          demoFBURL,
			Followers:    followers,
			NetFollowers: netFollowers,
			Posts:        postCount,
			Impressions:  dayViews,
			Engagements:  dayEng,
		}
		sumPayload, err := json.Marshal(sum)
		if err != nil {
			return fmt.Errorf("demo: encode fb social day summary: %w", err)
		}
		at := p.day.Add(23*time.Hour + 55*time.Minute)
		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(at),
			Source:     "facebook",
			Kind:       core.KindSocialDay,
			App:        demoFBHandle,
			OccurredAt: at,
			ObservedAt: at,
			Day:        p.date,
			Quantity:   max(netFollowers, 0),
			Chest:      true,
			DedupeKey:  fmt.Sprintf("facebook:%s:mirabuilds:%s", core.KindSocialDay, p.date),
			Payload:    sumPayload,
		}); err != nil {
			return err
		}
	}
	return d.youtubeSocialDay(ctx, pipe, p)
}

var demoYTVideoTitles = []string{
	"Building a self-hosted app metrics dashboard in Go + SQLite (Full Walkthrough)",
	"How I redesigned our iOS onboarding and doubled trial conversions",
	"Running 3 indie apps on one $6/mo VPS — architecture & real numbers",
	"App Store vs Google Play vs Flathub: honest revenue breakdown after 1 year",
	"Turning boring revenue spreadsheets into RPG loot drops (Devlog #12)",
	"Fixing a Pixel-only production crash with Android Vitals boss fights",
	"The 5 indie app metrics I actually check every morning (and what I ignore)",
	"Why raising our annual subscription price by 34% didn't hurt conversion",
	"Shipping Orbit Weather's new lock-screen widget from Figma to App Store in 48 hours",
	"How SQLite + embedded Svelte SPA replaced 5 SaaS tools for my indie studio",
	"Monthly indie dev income report — month 9 building in public",
	"Inside Loot's daily chest system: making analytics fun to open again",
}

var demoYTBreakoutTitles = []string{
	"I replaced 5 SaaS analytics dashboards with one Go binary (Open Source Tour)",
	"How I grew 3 tiny indie apps to $4k MRR solo — full numbers & lessons",
}

func (d *Demo) ytSocialRNG(index int) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:yt-social:%d", d.opts.Seed, index)
	s1 := h.Sum64()
	fmt.Fprintf(h, ":2")
	s2 := h.Sum64()
	return rand.New(rand.NewPCG(s1, s2))
}

func (d *Demo) ytSocialStateAt(index, span int) (subs, videos, lifetimeViews int, watchHours365 float64, shortsViews90 int) {
	if index < 0 {
		return 780, 24, 92_000, 2_850, 210_000
	}
	s := 780.0
	v := 24
	lv := 92_000
	wh365 := 2_850.0
	sv90 := 210_000
	for i := 0; i <= index; i++ {
		rng := d.ytSocialRNG(i)
		prog := 0.0
		if span > 1 {
			prog = float64(i) / float64(span-1)
		}
		gain := 4.0 + 9.5*prog + rng.Float64()*4.0
		views := int((1_100 + float64(rng.IntN(1_400))) * (0.65 + prog*1.15))
		if span > 25 && (i == span-10 || i == span-46) {
			gain += 45 + rng.Float64()*25
			views += 6_500 + rng.IntN(4_000)
		}
		s += gain
		if i%6 == 2 || (span > 25 && (i == span-10 || i == span-46)) {
			v++
		}
		lv += views
		wh365 += float64(views) * (0.018 + rng.Float64()*0.008)
		sv90 += int(float64(views) * (0.35 + rng.Float64()*0.2))
	}
	return int(math.Round(s)), v, lv, math.Round(wh365*10) / 10, sv90
}

func (d *Demo) youtubeSocialDay(ctx context.Context, pipe *pipeline.Pipeline, p dayPlan) error {
	rng := d.ytSocialRNG(p.index)
	subs, videos, lifetimeViews, watchHours365, shortsViews90 := d.ytSocialStateAt(p.index, p.span)
	prevSubs, _, prevLifetimeViews, prevWatchHours365, _ := d.ytSocialStateAt(p.index-1, p.span)
	netSubs := subs - prevSubs
	dayViews := max(0, lifetimeViews-prevLifetimeViews)
	dayWatchHours := math.Round(max(0.0, watchHours365-prevWatchHours365)*100) / 100
	monetized := subs >= 1_000 && watchHours365 >= 4_000

	avgViewDur := math.Round((305+p.progress()*48+rng.Float64()*35)*10) / 10
	avgViewPct := math.Round((43.5+p.progress()*5.5+rng.Float64()*4.5)*10) / 10
	subFrac := 0.30 + rng.Float64()*0.07
	subViews := int(math.Round(float64(dayViews) * subFrac))
	nonSubViews := max(0, dayViews-subViews)
	subWatch := math.Round(dayWatchHours*(subFrac+0.05)*100) / 100
	nonSubWatch := math.Round(max(0.0, dayWatchHours-subWatch)*100) / 100

	// Realistic traffic source mix (Browse, Suggested, Search, Shorts, External, Other).
	browseV := int(math.Round(float64(dayViews) * (0.36 + rng.Float64()*0.05)))
	suggV := int(math.Round(float64(dayViews) * (0.25 + rng.Float64()*0.04)))
	searchV := int(math.Round(float64(dayViews) * (0.18 + rng.Float64()*0.03)))
	shortsV := int(math.Round(float64(dayViews) * (0.11 + rng.Float64()*0.03)))
	extV := int(math.Round(float64(dayViews) * 0.04))
	otherV := max(0, dayViews-browseV-suggV-searchV-shortsV-extV)
	trafficSources := []core.SocialTrafficPoint{
		{Source: "browse", Views: browseV, WatchHours: math.Round(dayWatchHours*0.39*100) / 100},
		{Source: "suggested", Views: suggV, WatchHours: math.Round(dayWatchHours*0.28*100) / 100},
		{Source: "search", Views: searchV, WatchHours: math.Round(dayWatchHours*0.21*100) / 100},
		{Source: "shorts", Views: shortsV, WatchHours: math.Round(dayWatchHours*0.05*100) / 100},
		{Source: "external", Views: extV, WatchHours: math.Round(dayWatchHours*0.04*100) / 100},
		{Source: "other", Views: otherV, WatchHours: math.Round(dayWatchHours*0.03*100) / 100},
	}

	profileAt := p.day.Add(22*time.Hour + 30*time.Minute)
	profile := core.SocialProfile{
		Account:                 demoYTHandle,
		AccountID:               demoYTChannelID,
		DisplayName:             demoYTDisplayName,
		URL:                     demoYTURL,
		Followers:               subs,
		Posts:                   videos,
		LifetimeViews:           lifetimeViews,
		WatchHours365d:          watchHours365,
		ShortsViews90d:          shortsViews90,
		DayViews:                dayViews,
		DayWatchHours:           dayWatchHours,
		AvgViewDurationSec:      avgViewDur,
		AvgViewPercentage:       avgViewPct,
		TrafficSources:          trafficSources,
		SubscriberViews:         subViews,
		NonSubscriberViews:      nonSubViews,
		SubscriberWatchHours:    subWatch,
		NonSubscriberWatchHours: nonSubWatch,
		Monetized:               &monetized,
	}
	profPayload, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("demo: encode yt social profile: %w", err)
	}
	if err := d.ingest(ctx, pipe, core.Event{
		ID:         core.NewIDAt(profileAt),
		Source:     "youtube",
		Kind:       core.KindSocialProfile,
		App:        demoYTHandle,
		OccurredAt: profileAt,
		ObservedAt: profileAt,
		Day:        p.date,
		Quantity:   subs,
		Silent:     true,
		DedupeKey:  core.SocialSnapshotKey("youtube", core.KindSocialProfile, demoYTChannelID, p.date, subs, videos, lifetimeViews, dayViews, dayWatchHours, avgViewDur, avgViewPct),
		Payload:    profPayload,
	}); err != nil {
		return err
	}

	// Subscriber milestones crossed on this day.
	if p.index > 0 {
		prevM := core.SocialFollowerMilestone(prevSubs)
		curM := core.SocialFollowerMilestone(subs)
		if curM > prevM {
			for _, rung := range core.SocialFollowerMilestones {
				if rung > prevM && rung <= curM {
					at := p.day.Add(18*time.Hour + 15*time.Minute)
					raw, _ := json.Marshal(map[string]any{
						"account":    demoYTHandle,
						"account_id": demoYTChannelID,
						"url":        demoYTURL,
						"followers":  subs,
						"milestone":  rung,
					})
					if err := d.ingest(ctx, pipe, core.Event{
						ID:         core.NewIDAt(at),
						Source:     "youtube",
						Kind:       core.KindFollowersMilestone,
						App:        demoYTHandle,
						OccurredAt: at,
						ObservedAt: at,
						Day:        p.date,
						Quantity:   rung,
						DedupeKey:  fmt.Sprintf("youtube:%s:%s:%d", core.KindFollowersMilestone, demoYTChannelID, rung),
						Payload:    raw,
					}); err != nil {
						return err
					}
				}
			}
		}
	}

	// Settled daily YPP ad & YouTube Premium revenue (2-day Analytics lag).
	var dayRevenue float64
	if monetized && p.index <= p.span-3 {
		rpm := 4.40 + rng.Float64()*2.20
		dayRevenue = math.Round((float64(dayViews)/1000.0)*rpm*100) / 100
		if dayRevenue > 0 {
			adRev := math.Round(dayRevenue*0.82*100) / 100
			premRev := math.Round((dayRevenue-adRev)*100) / 100
			revAt := p.day.Add(23*time.Hour + 50*time.Minute)
			revPayload, err := json.Marshal(core.SocialRevenue{
				Account:            demoYTHandle,
				AccountID:          demoYTChannelID,
				URL:                demoYTURL,
				Currency:           "USD",
				EstimatedRevenue:   dayRevenue,
				AdRevenue:          adRev,
				PremiumRevenue:     premRev,
				GrossRevenue:       math.Round(dayRevenue/0.55*100) / 100,
				MonetizedPlaybacks: int(float64(dayViews) * 0.62),
				AdImpressions:      int(float64(dayViews) * 0.85),
				CPM:                math.Round(rpm*1.85*100) / 100,
				PlaybackCPM:        math.Round(rpm*2.15*100) / 100,
				Views:              dayViews,
				WatchHours:         dayWatchHours,
				RPM:                math.Round(rpm*100) / 100,
			})
			if err != nil {
				return fmt.Errorf("demo: encode yt ad revenue: %w", err)
			}
			if err := d.ingest(ctx, pipe, core.Event{
				ID:         core.NewIDAt(revAt),
				Source:     "youtube",
				Kind:       core.KindAdRevenue,
				App:        demoYTHandle,
				OccurredAt: revAt,
				ObservedAt: revAt,
				Day:        p.date,
				Amount:     dayRevenue,
				Currency:   "USD",
				Quantity:   0,
				IsLedger:   true,
				Silent:     true,
				DedupeKey:  fmt.Sprintf("youtube:%s:%s:%s", core.KindAdRevenue, demoYTChannelID, p.date),
				Payload:    revPayload,
			}); err != nil {
				return err
			}
		}
	}

	// Uploaded videos (~every 6 days + breakout videos).
	var (
		postCount  int
		dayEng     int
		videoReach = make(map[string]core.SocialVideoReach)
	)
	isBreakout := p.span > 25 && (p.index == p.span-10 || p.index == p.span-46)
	if isBreakout || p.index%6 == 2 {
		postCount = 1
		pub := p.day.Add(16*time.Hour + time.Duration(rng.IntN(45))*time.Minute)
		vidID := fmt.Sprintf("demoYT%04d", p.index)
		views := int((1_800 + float64(rng.IntN(4_200))) * (0.6 + p.progress()*1.2))
		title := demoYTVideoTitles[(p.index/6)%len(demoYTVideoTitles)]
		dur := 480 + rng.IntN(720)
		vRetPct := math.Round((41.0+rng.Float64()*14.0)*10) / 10
		vSubRate := 6.0 + rng.Float64()*7.5 // subs per 1,000 views
		vCTR := 0.054 + rng.Float64()*0.024
		if isBreakout {
			views = 18_500 + rng.IntN(16_000)
			if p.index == p.span-10 {
				title = demoYTBreakoutTitles[0]
			} else {
				title = demoYTBreakoutTitles[1]
			}
			dur = 860 + rng.IntN(320)
			vRetPct = math.Round((52.0+rng.Float64()*7.0)*10) / 10
			vSubRate = 14.5 + rng.Float64()*6.5
			vCTR = 0.078 + rng.Float64()*0.018
		}
		vAVD := math.Round(float64(dur)*(vRetPct/100.0)*10) / 10
		vWatchHrs := math.Round((float64(views)*vAVD/3600.0)*10) / 10
		likes := max(15, int(float64(views)*(0.045+rng.Float64()*0.025)))
		comments := max(3, likes/11)
		shares := max(2, likes/14)
		subsGained := max(4, int(math.Round((float64(views)/1000.0)*vSubRate)))
		vImpr := int(math.Round(float64(views) / max(vCTR, 0.02)))
		videoReach[vidID] = core.SocialVideoReach{
			Impressions: vImpr,
			Clicks:      math.Round(float64(vImpr)*vCTR*100) / 100,
		}

		sp := core.SocialPost{
			PostID:               vidID,
			Account:              demoYTHandle,
			Text:                 title,
			URL:                  "https://www.youtube.com/watch?v=" + vidID,
			PublishedAt:          pub,
			Impressions:          views,
			Likes:                likes,
			Replies:              comments,
			Reposts:              shares,
			DurationSeconds:      dur,
			WatchHours:           vWatchHrs,
			AvgViewDurationSec:   vAVD,
			AvgViewPercentage:    vRetPct,
			SubscribersGained:    subsGained,
			ThumbnailImpressions: vImpr,
			ThumbnailCTR:         math.Round(vCTR*10000) / 10000,
		}
		postPayload, err := json.Marshal(sp)
		if err != nil {
			return fmt.Errorf("demo: encode yt video post: %w", err)
		}
		dayEng = sp.Engagements()

		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(pub),
			Source:     "youtube",
			Kind:       core.KindSocialPost,
			App:        demoYTHandle,
			OccurredAt: pub,
			ObservedAt: pub,
			Day:        p.date,
			Quantity:   views,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey("youtube", core.KindSocialPost, vidID, p.date, views, likes, comments, shares, dur, subsGained),
			Payload:    postPayload,
		}); err != nil {
			return err
		}
		if isBreakout && p.index > 0 {
			dropAt := pub.Add(4 * time.Hour)
			if err := d.ingest(ctx, pipe, core.Event{
				ID:         core.NewIDAt(dropAt),
				Source:     "youtube",
				Kind:       core.KindPostBreakout,
				App:        demoYTHandle,
				OccurredAt: dropAt,
				ObservedAt: dropAt,
				Day:        p.date,
				Quantity:   views,
				DedupeKey:  fmt.Sprintf("youtube:%s:%s", core.KindPostBreakout, vidID),
				Payload:    postPayload,
			}); err != nil {
				return err
			}
		}
	}

	// Daily thumbnail reach snapshot (simulating YouTube Reporting API channel_reach_basic_a1,
	// with a 2-day delivery lag).
	if p.index <= p.span-3 && dayViews > 0 {
		dayCTR := 0.058 + p.progress()*0.011 + rng.Float64()*0.012
		dayImpr := int(math.Round(float64(dayViews) / dayCTR))
		dayClicks := math.Round(float64(dayImpr)*dayCTR*100) / 100
		reachAt := p.day.Add(23*time.Hour + 52*time.Minute)
		reachPayload, err := json.Marshal(core.SocialReach{
			Account:              demoYTHandle,
			AccountID:            demoYTChannelID,
			ThumbnailImpressions: dayImpr,
			ThumbnailClicks:      dayClicks,
			ByVideo:              videoReach,
		})
		if err != nil {
			return fmt.Errorf("demo: encode yt reach: %w", err)
		}
		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(reachAt),
			Source:     "youtube",
			Kind:       core.KindSocialReach,
			App:        demoYTHandle,
			OccurredAt: reachAt,
			ObservedAt: reachAt,
			Day:        p.date,
			Quantity:   dayImpr,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey("youtube", core.KindSocialReach, demoYTChannelID, p.date, dayImpr, dayClicks),
			Payload:    reachPayload,
		}); err != nil {
			return err
		}
	}

	if p.index > 0 {
		dayCurr := ""
		if dayRevenue > 0 {
			dayCurr = "USD"
		}
		sum := core.SocialDaySummary{
			Account:      demoYTHandle,
			URL:          demoYTURL,
			Followers:    subs,
			NetFollowers: netSubs,
			Posts:        postCount,
			Impressions:  dayViews,
			Engagements:  dayEng,
			WatchHours:   dayWatchHours,
			Revenue:      dayRevenue,
			Currency:     dayCurr,
		}
		sumPayload, err := json.Marshal(sum)
		if err != nil {
			return fmt.Errorf("demo: encode yt social day summary: %w", err)
		}
		at := p.day.Add(23*time.Hour + 56*time.Minute)
		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(at),
			Source:     "youtube",
			Kind:       core.KindSocialDay,
			App:        demoYTHandle,
			OccurredAt: at,
			ObservedAt: at,
			Day:        p.date,
			Amount:     dayRevenue,
			Currency:   dayCurr,
			Quantity:   max(netSubs, 0),
			Chest:      true,
			DedupeKey:  fmt.Sprintf("youtube:%s:%s:%s", core.KindSocialDay, demoYTChannelID, p.date),
			Payload:    sumPayload,
		}); err != nil {
			return err
		}
	}
	if err := d.threadsSocialDay(ctx, pipe, p); err != nil {
		return err
	}
	return d.tiktokSocialDay(ctx, pipe, p)
}

var demoThreadsPostTexts = []string{
	"Hot take: building a calm dashboard beats checking five app store portals before coffee.",
	"Shipped a tiny onboarding tweak to Lumen Notes — fewer screens, happier first-day users.",
	"Indie founder question: what is the one metric you actually care about on Monday mornings?",
	"Just pushed a SQLite schema migration that ran in 4ms. Still love single-binary Go apps.",
	"Sharing our honest monthly numbers again: what grew, what stalled, and what we're cutting.",
	"Spent the evening polishing dark-mode contrast on Orbit Weather widgets.",
}

func (d *Demo) threadsSocialRNG(index int) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:threads-social:%d", d.opts.Seed, index)
	s1 := h.Sum64()
	fmt.Fprintf(h, ":2")
	s2 := h.Sum64()
	return rand.New(rand.NewPCG(s1, s2))
}

func (d *Demo) threadsSocialStateAt(index, span int) int {
	if index < 0 {
		return 185
	}
	f := 185.0
	for i := 0; i <= index; i++ {
		rng := d.threadsSocialRNG(i)
		prog := 0.0
		if span > 1 {
			prog = float64(i) / float64(span-1)
		}
		gain := 2.2 + 7.0*prog + rng.Float64()*3.0
		if span > 20 && i == span-11 {
			gain += 65 + rng.Float64()*25
		}
		f += gain
	}
	return int(math.Round(f))
}

func (d *Demo) threadsSocialDay(ctx context.Context, pipe *pipeline.Pipeline, p dayPlan) error {
	followers := d.threadsSocialStateAt(p.index, p.span)
	prevFollowers := d.threadsSocialStateAt(p.index-1, p.span)
	netFollowers := followers - prevFollowers

	rng := d.threadsSocialRNG(p.index)
	_ = rng.Float64()

	profile := core.SocialProfile{
		Account:     demoThreadsHandle,
		AccountID:   "demo-th-1",
		DisplayName: demoThreadsDisplayName,
		URL:         demoThreadsURL,
		Followers:   followers,
	}
	profilePayload, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("demo: encode threads social profile: %w", err)
	}
	snapAt := p.day.Add(22*time.Hour + 40*time.Minute)
	if err := d.ingest(ctx, pipe, core.Event{
		ID:         core.NewIDAt(snapAt),
		Source:     "threads",
		Kind:       core.KindSocialProfile,
		App:        demoThreadsHandle,
		OccurredAt: snapAt,
		ObservedAt: snapAt,
		Day:        p.date,
		Quantity:   followers,
		Silent:     true,
		DedupeKey:  core.SocialSnapshotKey("threads", core.KindSocialProfile, "mira.builds", p.date, followers),
		Payload:    profilePayload,
	}); err != nil {
		return err
	}

	if p.index > 0 {
		prevRung := core.SocialFollowerMilestone(prevFollowers)
		for _, rung := range core.SocialFollowerMilestones {
			if rung > prevRung && followers >= rung {
				mp, _ := json.Marshal(map[string]any{
					"account":   demoThreadsHandle,
					"followers": followers,
					"milestone": rung,
					"url":       demoThreadsURL,
				})
				at := p.day.Add(18*time.Hour + 30*time.Minute)
				if err := d.ingest(ctx, pipe, core.Event{
					ID:         core.NewIDAt(at),
					Source:     "threads",
					Kind:       core.KindFollowersMilestone,
					App:        demoThreadsHandle,
					OccurredAt: at,
					ObservedAt: at,
					Day:        p.date,
					Quantity:   rung,
					DedupeKey:  fmt.Sprintf("threads:%s:mira.builds:%d", core.KindFollowersMilestone, rung),
					Payload:    mp,
				}); err != nil {
					return err
				}
			}
		}
	}

	var dayViews, dayEng, postCount int
	isBreakout := p.span > 20 && p.index == p.span-11
	if isBreakout || rng.Float64() < 0.40 {
		postCount = 1
		pub := p.day.Add(14*time.Hour + time.Duration(rng.IntN(50))*time.Minute)
		postID := fmt.Sprintf("demo-th-%s-1", p.date)
		views := int((650 + float64(rng.IntN(2200))) * (0.5 + p.progress()*1.25))
		if isBreakout {
			views = 18_500 + rng.IntN(12_000)
		}
		likes := max(5, int(float64(views)*(0.032+rng.Float64()*0.02)))
		replies := max(1, likes/9)
		reposts := max(1, likes/11)
		quotes := max(0, likes/24)

		sp := core.SocialPost{
			PostID:      postID,
			Account:     demoThreadsHandle,
			Text:        demoThreadsPostTexts[p.index%len(demoThreadsPostTexts)],
			URL:         fmt.Sprintf("%s/post/%s", demoThreadsURL, postID),
			PublishedAt: pub,
			Impressions: views,
			Likes:       likes,
			Replies:     replies,
			Reposts:     reposts,
			Quotes:      quotes,
		}
		postPayload, err := json.Marshal(sp)
		if err != nil {
			return fmt.Errorf("demo: encode threads social post: %w", err)
		}
		dayViews = views
		dayEng = sp.Engagements()

		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(pub),
			Source:     "threads",
			Kind:       core.KindSocialPost,
			App:        demoThreadsHandle,
			OccurredAt: pub,
			ObservedAt: pub,
			Day:        p.date,
			Quantity:   views,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey("threads", core.KindSocialPost, postID, p.date, views, likes, replies, reposts, quotes, 0),
			Payload:    postPayload,
		}); err != nil {
			return err
		}
		if isBreakout && p.index > 0 {
			dropAt := pub.Add(2 * time.Hour)
			if err := d.ingest(ctx, pipe, core.Event{
				ID:         core.NewIDAt(dropAt),
				Source:     "threads",
				Kind:       core.KindPostBreakout,
				App:        demoThreadsHandle,
				OccurredAt: dropAt,
				ObservedAt: dropAt,
				Day:        p.date,
				Quantity:   views,
				DedupeKey:  fmt.Sprintf("threads:%s:%s", core.KindPostBreakout, postID),
				Payload:    postPayload,
			}); err != nil {
				return err
			}
		}
	}

	if p.index > 0 {
		sum := core.SocialDaySummary{
			Account:      demoThreadsHandle,
			URL:          demoThreadsURL,
			Followers:    followers,
			NetFollowers: netFollowers,
			Posts:        postCount,
			Impressions:  dayViews,
			Engagements:  dayEng,
		}
		sumPayload, err := json.Marshal(sum)
		if err != nil {
			return fmt.Errorf("demo: encode threads social day summary: %w", err)
		}
		at := p.day.Add(23*time.Hour + 57*time.Minute)
		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(at),
			Source:     "threads",
			Kind:       core.KindSocialDay,
			App:        demoThreadsHandle,
			OccurredAt: at,
			ObservedAt: at,
			Day:        p.date,
			Quantity:   max(netFollowers, 0),
			Chest:      true,
			DedupeKey:  fmt.Sprintf("threads:%s:mira.builds:%s", core.KindSocialDay, p.date),
			Payload:    sumPayload,
		}); err != nil {
			return err
		}
	}
	return nil
}

var demoTikTokPostTexts = []string{
	"POV: watching your indie app's daily chest open live instead of refreshing App Store Connect",
	"60-second breakdown of how I self-host analytics for 3 apps on a single $6 VPS",
	"Rebuilding our onboarding from 6 screens to 2 (before vs after conversion rates)",
	"Day in the life of a solo app founder shipping an iOS widget update in one evening",
	"Why I moved from 5 SaaS dashboards to one tiny Go + SQLite binary",
	"Fixing a crash bug that only happened on Tuesdays — indie dev detective story",
}

func (d *Demo) tiktokSocialRNG(index int) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d:tiktok-social:%d", d.opts.Seed, index)
	s1 := h.Sum64()
	fmt.Fprintf(h, ":2")
	s2 := h.Sum64()
	return rand.New(rand.NewPCG(s1, s2))
}

func (d *Demo) tiktokSocialStateAt(index, span int) (followers, following, videos int) {
	if index < 0 {
		return 310, 95, 22
	}
	f := 310.0
	fg := 95.0
	vid := 22
	for i := 0; i <= index; i++ {
		rng := d.tiktokSocialRNG(i)
		prog := 0.0
		if span > 1 {
			prog = float64(i) / float64(span-1)
		}
		gain := 4.5 + 14.0*prog + rng.Float64()*6.0
		if span > 20 && (i == span-7 || i == span-26) {
			gain += 120 + rng.Float64()*60
		}
		f += gain
		if rng.Float64() < 0.25 {
			fg += 1
		}
		if rng.Float64() < 0.35 || (span > 20 && (i == span-7 || i == span-26)) {
			vid++
		}
	}
	return int(math.Round(f)), int(math.Round(fg)), vid
}

func (d *Demo) tiktokSocialDay(ctx context.Context, pipe *pipeline.Pipeline, p dayPlan) error {
	followers, following, totalVideos := d.tiktokSocialStateAt(p.index, p.span)
	prevFollowers, _, _ := d.tiktokSocialStateAt(p.index-1, p.span)
	netFollowers := followers - prevFollowers

	rng := d.tiktokSocialRNG(p.index)
	_ = rng.Float64()

	profile := core.SocialProfile{
		Account:     demoTikTokHandle,
		AccountID:   "demo-tt-1",
		DisplayName: demoTikTokDisplayName,
		URL:         demoTikTokURL,
		Followers:   followers,
		Following:   following,
		Posts:       totalVideos,
	}
	profilePayload, err := json.Marshal(profile)
	if err != nil {
		return fmt.Errorf("demo: encode tiktok social profile: %w", err)
	}
	snapAt := p.day.Add(22*time.Hour + 50*time.Minute)
	if err := d.ingest(ctx, pipe, core.Event{
		ID:         core.NewIDAt(snapAt),
		Source:     "tiktok",
		Kind:       core.KindSocialProfile,
		App:        demoTikTokHandle,
		OccurredAt: snapAt,
		ObservedAt: snapAt,
		Day:        p.date,
		Quantity:   followers,
		Silent:     true,
		DedupeKey:  core.SocialSnapshotKey("tiktok", core.KindSocialProfile, "mira_builds", p.date, followers, following, totalVideos),
		Payload:    profilePayload,
	}); err != nil {
		return err
	}

	if p.index > 0 {
		prevRung := core.SocialFollowerMilestone(prevFollowers)
		for _, rung := range core.SocialFollowerMilestones {
			if rung > prevRung && followers >= rung {
				mp, _ := json.Marshal(map[string]any{
					"account":   demoTikTokHandle,
					"followers": followers,
					"milestone": rung,
					"url":       demoTikTokURL,
				})
				at := p.day.Add(20 * time.Hour)
				if err := d.ingest(ctx, pipe, core.Event{
					ID:         core.NewIDAt(at),
					Source:     "tiktok",
					Kind:       core.KindFollowersMilestone,
					App:        demoTikTokHandle,
					OccurredAt: at,
					ObservedAt: at,
					Day:        p.date,
					Quantity:   rung,
					DedupeKey:  fmt.Sprintf("tiktok:%s:mira_builds:%d", core.KindFollowersMilestone, rung),
					Payload:    mp,
				}); err != nil {
					return err
				}
			}
		}
	}

	var dayViews, dayEng, postCount int
	isBreakout := p.span > 20 && (p.index == p.span-7 || p.index == p.span-26)
	if isBreakout || rng.Float64() < 0.35 {
		postCount = 1
		pub := p.day.Add(17*time.Hour + time.Duration(rng.IntN(45))*time.Minute)
		postID := fmt.Sprintf("demo-tt-%s-1", p.date)
		views := int((1400 + float64(rng.IntN(4800))) * (0.5 + p.progress()*1.35))
		if isBreakout {
			views = 32_000 + rng.IntN(28_000)
		}
		likes := max(12, int(float64(views)*(0.055+rng.Float64()*0.03)))
		comments := max(1, likes/18)
		shares := max(1, likes/14)

		sp := core.SocialPost{
			PostID:      postID,
			Account:     demoTikTokHandle,
			Text:        demoTikTokPostTexts[p.index%len(demoTikTokPostTexts)],
			URL:         fmt.Sprintf("%s/video/%s", demoTikTokURL, postID),
			PublishedAt: pub,
			Impressions: views,
			Likes:       likes,
			Replies:     comments,
			Reposts:     shares,
		}
		postPayload, err := json.Marshal(sp)
		if err != nil {
			return fmt.Errorf("demo: encode tiktok social post: %w", err)
		}
		dayViews = views
		dayEng = sp.Engagements()

		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(pub),
			Source:     "tiktok",
			Kind:       core.KindSocialPost,
			App:        demoTikTokHandle,
			OccurredAt: pub,
			ObservedAt: pub,
			Day:        p.date,
			Quantity:   views,
			Silent:     true,
			DedupeKey:  core.SocialSnapshotKey("tiktok", core.KindSocialPost, postID, p.date, views, likes, comments, shares, 0, 0),
			Payload:    postPayload,
		}); err != nil {
			return err
		}
		if isBreakout && p.index > 0 {
			dropAt := pub.Add(2 * time.Hour)
			if err := d.ingest(ctx, pipe, core.Event{
				ID:         core.NewIDAt(dropAt),
				Source:     "tiktok",
				Kind:       core.KindPostBreakout,
				App:        demoTikTokHandle,
				OccurredAt: dropAt,
				ObservedAt: dropAt,
				Day:        p.date,
				Quantity:   views,
				DedupeKey:  fmt.Sprintf("tiktok:%s:%s", core.KindPostBreakout, postID),
				Payload:    postPayload,
			}); err != nil {
				return err
			}
		}
	}

	if p.index > 0 {
		sum := core.SocialDaySummary{
			Account:      demoTikTokHandle,
			URL:          demoTikTokURL,
			Followers:    followers,
			NetFollowers: netFollowers,
			Following:    following,
			Posts:        postCount,
			Impressions:  dayViews,
			Engagements:  dayEng,
		}
		sumPayload, err := json.Marshal(sum)
		if err != nil {
			return fmt.Errorf("demo: encode tiktok social day summary: %w", err)
		}
		at := p.day.Add(23*time.Hour + 58*time.Minute)
		if err := d.ingest(ctx, pipe, core.Event{
			ID:         core.NewIDAt(at),
			Source:     "tiktok",
			Kind:       core.KindSocialDay,
			App:        demoTikTokHandle,
			OccurredAt: at,
			ObservedAt: at,
			Day:        p.date,
			Quantity:   max(netFollowers, 0),
			Chest:      true,
			DedupeKey:  fmt.Sprintf("tiktok:%s:mira_builds:%s", core.KindSocialDay, p.date),
			Payload:    sumPayload,
		}); err != nil {
			return err
		}
	}
	return nil
}
