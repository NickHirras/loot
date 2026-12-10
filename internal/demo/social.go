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
	demoBrandProduct  = "Personal Brand"
	demoXHandle       = "@mira_builds"
	demoXDisplayName  = "Mira Chen"
	demoXURL          = "https://x.com/mira_builds"
	demoIGHandle      = "@mira.builds"
	demoIGDisplayName = "Mira Chen"
	demoIGURL         = "https://www.instagram.com/mira.builds/"
	demoFBHandle      = "@mirabuilds"
	demoFBDisplayName = "Mira Builds"
	demoFBURL         = "https://www.facebook.com/mirabuilds"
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
	return nil
}
