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
	demoBrandProduct = "Personal Brand"
	demoXHandle      = "@mira_builds"
	demoXDisplayName = "Mira Chen"
	demoXURL         = "https://x.com/mira_builds"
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

	return nil
}
