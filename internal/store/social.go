package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

// Social builds the personal-brand report for the inclusive day range
// [from, to] on this store's scope.
//
// Like Funnel, Social reads snapshot events (`social_profile`, `social_post`)
// by taking the newest observation per key rather than summing across polls.
func (s *Store) Social(ctx context.Context, from, to string) (core.SocialReport, error) {
	n, err := dayCount(from, to)
	if err != nil {
		return core.SocialReport{}, err
	}
	start, _ := time.Parse(core.DayLayout, from)
	end, _ := time.Parse(core.DayLayout, to)

	rep := core.SocialReport{
		Product:  s.Product(),
		From:     from,
		To:       to,
		Accounts: []core.SocialAccount{},
		Days:     make([]core.SocialDayPoint, n),
		Posts:    []core.SocialPostRow{},
		Goals:    []core.SocialGoal{},
	}

	index := make(map[string]int, n)
	for i := range rep.Days {
		day := core.DayOf(start.AddDate(0, 0, i))
		rep.Days[i].Day = day
		index[day] = i
	}

	enabled, err := s.socialEnabled(ctx)
	if err != nil {
		return rep, err
	}
	rep.Enabled = enabled
	if !enabled {
		return rep, nil
	}

	prevFrom := core.DayOf(start.AddDate(0, 0, -n))
	prevTo := core.DayOf(start.AddDate(0, 0, -1))
	rolling30From := core.DayOf(end.AddDate(0, 0, -29))
	rolling90From := core.DayOf(end.AddDate(0, 0, -89))

	profiles, err := s.socialProfiles(ctx, to)
	if err != nil {
		return rep, err
	}
	posts, err := s.socialPosts(ctx, minDay(prevFrom, rolling90From), to)
	if err != nil {
		return rep, err
	}
	breakouts, err := s.socialBreakouts(ctx)
	if err != nil {
		return rep, err
	}
	revenues, err := s.socialRevenues(ctx, prevFrom, to)
	if err != nil {
		return rep, err
	}
	reaches, err := s.socialReaches(ctx, prevFrom, to)
	if err != nil {
		return rep, err
	}

	// Accumulators for YouTube-specific growth insights (retention, traffic
	// sources, audience split, thumbnail reach/CTR, and per-video stats).
	hasYouTube := false
	var (
		ytAVDSum, ytAVDWeight     float64
		ytAVDPrevSum, ytAVDPrevW  float64
		ytRetSum, ytRetWeight     float64
		ytRetPrevSum, ytRetPrevW  float64
		ytSubViews, ytNonSubViews int
		ytSubWatch, ytNonSubWatch float64
		ytTrafficViews            = make(map[string]int)
		ytTrafficWatch            = make(map[string]float64)
		ytReachImpr, ytReachPrev  int
		ytReachClicks             float64
		ytReachPrevClicks         float64
		dayReachImpr              = make([]int, n)
		dayReachClicks            = make([]float64, n)
		videoReachImpr            = make(map[string]int)
		videoReachClicks          = make(map[string]float64)
		ytVideos                  []core.SocialYouTubeVideo
	)

	type acctKey struct{ source, account string }

	// Group profile snapshots per (source, account), sorted by day ascending.
	type dayProfile struct {
		day string
		p   core.SocialProfile
	}
	byAcct := make(map[acctKey][]dayProfile)
	acctHasDayViews := make(map[acctKey]bool)
	for _, row := range profiles {
		var p core.SocialProfile
		if err := json.Unmarshal(row.payload, &p); err != nil {
			continue
		}
		if p.Account == "" {
			continue
		}
		k := acctKey{source: row.source, account: p.Account}
		byAcct[k] = append(byAcct[k], dayProfile{day: row.day, p: p})
		if p.DayViews > 0 {
			acctHasDayViews[k] = true
		}
	}
	for k := range byAcct {
		sort.Slice(byAcct[k], func(i, j int) bool { return byAcct[k][i].day < byAcct[k][j].day })
	}

	// Track which accounts have explicit post snapshots so we don't double-count
	// daily post totals from profile.Posts deltas.
	acctHasPosts := make(map[acctKey]bool)
	for _, row := range posts {
		var p core.SocialPost
		if err := json.Unmarshal(row.payload, &p); err != nil || p.PostID == "" {
			continue
		}
		acctHasPosts[acctKey{source: row.source, account: p.Account}] = true
	}

	// Ensure accounts that only have posts or revenue (no profile snapshot yet) still appear.
	for k := range acctHasPosts {
		if _, ok := byAcct[k]; !ok {
			byAcct[k] = nil
		}
	}
	for _, row := range revenues {
		var r core.SocialRevenue
		if err := json.Unmarshal(row.payload, &r); err != nil || r.Account == "" {
			continue
		}
		k := acctKey{source: row.source, account: r.Account}
		if _, ok := byAcct[k]; !ok {
			byAcct[k] = nil
		}
	}

	// Sort account keys deterministically.
	keys := make([]acctKey, 0, len(byAcct))
	for k := range byAcct {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].source != keys[j].source {
			return keys[i].source < keys[j].source
		}
		return keys[i].account < keys[j].account
	})

	// Build account summaries and daily follower/following series.
	acctIndex := make(map[acctKey]int, len(keys))
	hasFollowersOnDay := make([]bool, n)
	dayFollowers := make([]int, n)
	dayFollowing := make([]int, n)
	dayFollowersBySource := make([]map[string]int, n)
	dayNetFollowersBySource := make([]map[string]int, n)

	for _, k := range keys {
		snaps := byAcct[k]
		acc := core.SocialAccount{
			Source:     k.source,
			SourceName: core.SourceDisplayName(k.source),
			Account:    k.account,
		}
		if k.source == "youtube" {
			hasYouTube = true
		}
		if len(snaps) > 0 {
			last := snaps[len(snaps)-1]
			acc.DisplayName = last.p.DisplayName
			acc.URL = last.p.URL
			acc.Followers = last.p.Followers
			acc.Following = last.p.Following
			if last.p.Following > 0 {
				acc.FollowerRatio = float64(last.p.Followers) / float64(last.p.Following)
			}
			acc.Listed = last.p.Listed
			acc.LifetimePosts = last.p.Posts
			acc.LifetimeViews = last.p.LifetimeViews
			acc.WatchHours365d = round2(last.p.WatchHours365d)
			acc.ShortsViews90d = last.p.ShortsViews90d
			acc.Monetized = last.p.Monetized
			acc.LastDay = last.day
			if last.p.WatchHours365d > 0 {
				rep.Totals.HasWatchHours = true
			}
			if last.p.Monetized != nil && *last.p.Monetized {
				rep.Totals.HasRevenue = true
			}

			// Fold daily channel-wide views and watch hours from profile snapshots
			// (e.g. YouTube Analytics) into prev window, 90d rolling, and in-range totals.
			for _, snap := range snaps {
				if acctHasDayViews[k] {
					if snap.day >= rolling90From && snap.day <= to {
						acc.Impressions90d += snap.p.DayViews
						rep.Totals.Impressions90d += snap.p.DayViews
					}
					if snap.day >= prevFrom && snap.day <= prevTo {
						rep.Totals.ImpressionsPrev += snap.p.DayViews
					}
					if snap.day >= from && snap.day <= to {
						acc.Impressions += snap.p.DayViews
						rep.Totals.Impressions += snap.p.DayViews
						if di, ok := index[snap.day]; ok {
							rep.Days[di].Impressions += snap.p.DayViews
							if snap.p.DayViews != 0 {
								if rep.Days[di].ImpressionsBySource == nil {
									rep.Days[di].ImpressionsBySource = make(map[string]int)
								}
								rep.Days[di].ImpressionsBySource[k.source] += snap.p.DayViews
							}
						}
					}
				}
				if snap.p.DayWatchHours > 0 {
					rep.Totals.HasWatchHours = true
					if snap.day >= prevFrom && snap.day <= prevTo {
						rep.Totals.WatchHoursPrev += snap.p.DayWatchHours
					}
					if snap.day >= from && snap.day <= to {
						acc.WatchHours += snap.p.DayWatchHours
						rep.Totals.WatchHours += snap.p.DayWatchHours
						if di, ok := index[snap.day]; ok {
							rep.Days[di].WatchHours += snap.p.DayWatchHours
							if rep.Days[di].WatchHoursBySource == nil {
								rep.Days[di].WatchHoursBySource = make(map[string]float64)
							}
							rep.Days[di].WatchHoursBySource[k.source] += snap.p.DayWatchHours
						}
					}
				}
				if k.source == "youtube" {
					w := float64(snap.p.DayViews)
					if w <= 0 {
						w = 1
					}
					if snap.day >= prevFrom && snap.day <= prevTo {
						if snap.p.AvgViewDurationSec > 0 {
							ytAVDPrevSum += snap.p.AvgViewDurationSec * w
							ytAVDPrevW += w
						}
						if snap.p.AvgViewPercentage > 0 {
							ytRetPrevSum += snap.p.AvgViewPercentage * w
							ytRetPrevW += w
						}
					}
					if snap.day >= from && snap.day <= to {
						if snap.p.AvgViewDurationSec > 0 {
							ytAVDSum += snap.p.AvgViewDurationSec * w
							ytAVDWeight += w
						}
						if snap.p.AvgViewPercentage > 0 {
							ytRetSum += snap.p.AvgViewPercentage * w
							ytRetWeight += w
						}
						ytSubViews += snap.p.SubscriberViews
						ytNonSubViews += snap.p.NonSubscriberViews
						ytSubWatch += snap.p.SubscriberWatchHours
						ytNonSubWatch += snap.p.NonSubscriberWatchHours
						for _, ts := range snap.p.TrafficSources {
							if ts.Source == "" || (ts.Views <= 0 && ts.WatchHours <= 0) {
								continue
							}
							ytTrafficViews[ts.Source] += ts.Views
							ytTrafficWatch[ts.Source] += ts.WatchHours
						}
					}
				}
			}

			// Net followers over [from, to]: compare latest snapshot <= to
			// against latest snapshot < from (or earliest in-window snapshot
			// if the account started tracking inside the window).
			var baseline *dayProfile
			for i := range snaps {
				if snaps[i].day < from {
					s := snaps[i]
					baseline = &s
				} else if baseline == nil {
					s := snaps[i]
					baseline = &s
					break
				}
			}
			if baseline != nil {
				acc.NetFollowers = last.p.Followers - baseline.p.Followers
			}

			// Previous period net followers over [prevFrom, prevTo].
			var prevStart, prevEnd *dayProfile
			for i := range snaps {
				if snaps[i].day < prevFrom {
					s := snaps[i]
					prevStart = &s
				}
				if snaps[i].day <= prevTo {
					s := snaps[i]
					prevEnd = &s
					if prevStart == nil && snaps[i].day >= prevFrom {
						prevStart = &s
					}
				}
			}
			if prevStart != nil && prevEnd != nil && prevEnd.day >= prevFrom {
				rep.Totals.NetFollowersPrev += prevEnd.p.Followers - prevStart.p.Followers
			}

			// Daily follower / following carry-forward + daily net delta.
			// Walk snaps with a cursor so it's O(days + snaps).
			curIdx := -1
			var prevSnap *dayProfile
			// Find latest snapshot strictly before `from` so day 0's delta is accurate.
			for i := range snaps {
				if snaps[i].day < from {
					curIdx = i
					s := snaps[i]
					prevSnap = &s
				} else {
					break
				}
			}
			for di := 0; di < n; di++ {
				day := rep.Days[di].Day
				updatedToday := false
				for curIdx+1 < len(snaps) && snaps[curIdx+1].day <= day {
					curIdx++
					if snaps[curIdx].day == day {
						updatedToday = true
					}
				}
				if curIdx >= 0 {
					cur := snaps[curIdx]
					hasFollowersOnDay[di] = true
					dayFollowers[di] += cur.p.Followers
					dayFollowing[di] += cur.p.Following
					if dayFollowersBySource[di] == nil {
						dayFollowersBySource[di] = make(map[string]int)
					}
					dayFollowersBySource[di][k.source] += cur.p.Followers
					if updatedToday && prevSnap != nil {
						netDelta := cur.p.Followers - prevSnap.p.Followers
						rep.Days[di].NetFollowers += netDelta
						if netDelta != 0 {
							if dayNetFollowersBySource[di] == nil {
								dayNetFollowersBySource[di] = make(map[string]int)
							}
							dayNetFollowersBySource[di][k.source] += netDelta
						}
						if !acctHasPosts[k] && cur.p.Posts > prevSnap.p.Posts {
							delta := cur.p.Posts - prevSnap.p.Posts
							rep.Days[di].Posts += delta
							acc.PostsInRange += delta
						}
					}
					if updatedToday {
						s := cur
						prevSnap = &s
					}
				}
			}
		}

		acctIndex[k] = len(rep.Accounts)
		rep.Accounts = append(rep.Accounts, acc)
	}

	for di := 0; di < n; di++ {
		if hasFollowersOnDay[di] {
			f := dayFollowers[di]
			fg := dayFollowing[di]
			rep.Days[di].Followers = &f
			rep.Days[di].Following = &fg
			rep.Days[di].FollowersBySource = dayFollowersBySource[di]
		}
		if len(dayNetFollowersBySource[di]) > 0 {
			for src, v := range dayNetFollowersBySource[di] {
				if v == 0 {
					delete(dayNetFollowersBySource[di], src)
				}
			}
			if len(dayNetFollowersBySource[di]) > 0 {
				rep.Days[di].NetFollowersBySource = dayNetFollowersBySource[di]
			}
		}
	}

	// Fold post snapshots into 90d impressions, prev window impressions,
	// in-window daily series, account totals, and the top posts table.
	for _, row := range posts {
		var p core.SocialPost
		if err := json.Unmarshal(row.payload, &p); err != nil || p.PostID == "" {
			continue
		}
		k := acctKey{source: row.source, account: p.Account}
		ai, hasAcct := acctIndex[k]
		usePostViews := !acctHasDayViews[k]

		if usePostViews && row.day >= rolling30From && row.day <= to {
			rep.Totals.Impressions30d += p.Impressions
			if hasAcct {
				rep.Accounts[ai].Impressions30d += p.Impressions
			}
		}
		if usePostViews && row.day >= rolling90From && row.day <= to {
			rep.Totals.Impressions90d += p.Impressions
			if hasAcct {
				rep.Accounts[ai].Impressions90d += p.Impressions
			}
		}
		if usePostViews && row.day >= prevFrom && row.day <= prevTo {
			rep.Totals.ImpressionsPrev += p.Impressions
		}
		if row.day < from || row.day > to {
			continue
		}

		eng := p.Engagements()
		isBreakout := breakouts[row.source+"\x1f"+p.PostID]
		if isBreakout {
			rep.Totals.BreakoutPosts++
		}

		if di, ok := index[row.day]; ok {
			d := &rep.Days[di]
			d.Posts++
			if usePostViews {
				d.Impressions += p.Impressions
				if p.Impressions != 0 {
					if d.ImpressionsBySource == nil {
						d.ImpressionsBySource = make(map[string]int)
					}
					d.ImpressionsBySource[row.source] += p.Impressions
				}
			}
			d.Likes += p.Likes
			d.Replies += p.Replies
			d.Reposts += p.Reposts
			d.Bookmarks += p.Bookmarks
			d.Engagements += eng
		}
		if hasAcct {
			a := &rep.Accounts[ai]
			a.PostsInRange++
			if usePostViews {
				a.Impressions += p.Impressions
			}
			a.Engagements += eng
			a.Bookmarks += p.Bookmarks
		}

		rep.Totals.PostsInRange++
		if usePostViews {
			rep.Totals.Impressions += p.Impressions
		}
		rep.Totals.Likes += p.Likes
		rep.Totals.Replies += p.Replies
		rep.Totals.Reposts += p.Reposts
		rep.Totals.Quotes += p.Quotes
		rep.Totals.Bookmarks += p.Bookmarks
		rep.Totals.Engagements += eng

		rep.Posts = append(rep.Posts, core.SocialPostRow{
			Source:          row.source,
			SourceName:      core.SourceDisplayName(row.source),
			PostID:          p.PostID,
			Account:         p.Account,
			Text:            p.Text,
			URL:             p.URL,
			Day:             row.day,
			PublishedAt:     p.PublishedAt,
			Impressions:     p.Impressions,
			Likes:           p.Likes,
			Replies:         p.Replies,
			Reposts:         p.Reposts,
			Quotes:          p.Quotes,
			Bookmarks:       p.Bookmarks,
			Engagements:     eng,
			EngagementRate:  p.EngagementRate(),
			DurationSeconds: p.DurationSeconds,
			WatchHours:      p.WatchHours,
			Breakout:        isBreakout,
		})
		if row.source == "youtube" {
			hasYouTube = true
			subRate := 0.0
			if p.Impressions > 0 && p.SubscribersGained > 0 {
				subRate = math.Round((float64(p.SubscribersGained)/float64(p.Impressions))*1000*10) / 10
			}
			ytVideos = append(ytVideos, core.SocialYouTubeVideo{
				PostID:               p.PostID,
				Account:              p.Account,
				Title:                p.Text,
				URL:                  p.URL,
				Day:                  row.day,
				PublishedAt:          p.PublishedAt,
				Views:                p.Impressions,
				WatchHours:           round2(p.WatchHours),
				DurationSeconds:      p.DurationSeconds,
				AvgViewDurationSec:   round2(p.AvgViewDurationSec),
				AvgViewPercentage:    round2(p.AvgViewPercentage),
				Likes:                p.Likes,
				Comments:             p.Replies,
				Shares:               p.Reposts,
				SubscribersGained:    p.SubscribersGained,
				SubscriberRate:       subRate,
				ThumbnailImpressions: p.ThumbnailImpressions,
				ThumbnailCTR:         p.ThumbnailCTR,
				Breakout:             isBreakout,
			})
		}
	}

	// Fold daily reach snapshots (KindSocialReach, e.g. YouTube Reporting API
	// channel_reach_basic_a1) into channel-wide & per-video impressions + CTR.
	for _, row := range reaches {
		var r core.SocialReach
		if err := json.Unmarshal(row.payload, &r); err != nil {
			continue
		}
		if row.source == "youtube" {
			hasYouTube = true
		}
		if row.day >= prevFrom && row.day <= prevTo {
			ytReachPrev += r.ThumbnailImpressions
			ytReachPrevClicks += r.ThumbnailClicks
		}
		if row.day < from || row.day > to {
			continue
		}
		ytReachImpr += r.ThumbnailImpressions
		ytReachClicks += r.ThumbnailClicks
		if di, ok := index[row.day]; ok {
			dayReachImpr[di] += r.ThumbnailImpressions
			dayReachClicks[di] += r.ThumbnailClicks
		}
		for vid, vr := range r.ByVideo {
			if vr.Impressions <= 0 {
				continue
			}
			videoReachImpr[vid] += vr.Impressions
			videoReachClicks[vid] += vr.Clicks
		}
	}

	// Fold daily ad/monetization revenue rows (KindAdRevenue) into prev window,
	// in-range daily series, per-account revenue, and RPM.
	acctRevViews := make(map[acctKey]int)
	totalRevViews := 0
	for _, row := range revenues {
		var r core.SocialRevenue
		if err := json.Unmarshal(row.payload, &r); err != nil || r.Account == "" {
			continue
		}
		rep.Totals.HasRevenue = true
		amt := row.amountBase
		if amt == 0 && r.EstimatedRevenue > 0 {
			amt = r.EstimatedRevenue
		}
		if row.day >= prevFrom && row.day <= prevTo {
			rep.Totals.RevenueBasePrev += amt
		}
		if row.day < from || row.day > to {
			continue
		}
		k := acctKey{source: row.source, account: r.Account}
		if ai, hasAcct := acctIndex[k]; hasAcct {
			rep.Accounts[ai].RevenueBase += amt
			if r.Views > 0 {
				acctRevViews[k] += r.Views
			}
		}
		if di, ok := index[row.day]; ok {
			rep.Days[di].RevenueBase += amt
			if amt != 0 {
				if rep.Days[di].RevenueBaseBySource == nil {
					rep.Days[di].RevenueBaseBySource = make(map[string]float64)
				}
				rep.Days[di].RevenueBaseBySource[row.source] += amt
			}
		}
		rep.Totals.RevenueBase += amt
		if r.Views > 0 {
			totalRevViews += r.Views
		}
	}

	// Finalize daily engagement rates and round daily watch hours / revenue / reach.
	for i := range rep.Days {
		if rep.Days[i].Impressions > 0 {
			rep.Days[i].EngagementRate = float64(rep.Days[i].Engagements) / float64(rep.Days[i].Impressions)
		}
		rep.Days[i].WatchHours = round2(rep.Days[i].WatchHours)
		for src, v := range rep.Days[i].WatchHoursBySource {
			rv := round2(v)
			if rv == 0 {
				delete(rep.Days[i].WatchHoursBySource, src)
			} else {
				rep.Days[i].WatchHoursBySource[src] = rv
			}
		}
		if len(rep.Days[i].WatchHoursBySource) == 0 {
			rep.Days[i].WatchHoursBySource = nil
		}
		rep.Days[i].RevenueBase = round2(rep.Days[i].RevenueBase)
		for src, v := range rep.Days[i].RevenueBaseBySource {
			rv := round2(v)
			if rv == 0 {
				delete(rep.Days[i].RevenueBaseBySource, src)
			} else {
				rep.Days[i].RevenueBaseBySource[src] = rv
			}
		}
		if len(rep.Days[i].RevenueBaseBySource) == 0 {
			rep.Days[i].RevenueBaseBySource = nil
		}
		if dayReachImpr[i] > 0 {
			rep.Days[i].ThumbnailImpressions = dayReachImpr[i]
			rep.Days[i].ThumbnailCTR = math.Round((dayReachClicks[i]/float64(dayReachImpr[i]))*10000) / 10000
		}
	}

	// Finalize account totals, aggregate totals, and monetization goals.
	for i := range rep.Accounts {
		a := &rep.Accounts[i]
		if a.Impressions > 0 {
			a.EngagementRate = float64(a.Engagements) / float64(a.Impressions)
		}
		a.WatchHours = round2(a.WatchHours)
		a.RevenueBase = round2(a.RevenueBase)
		if a.RevenueBase > 0 {
			k := acctKey{source: a.Source, account: a.Account}
			views := acctRevViews[k]
			if views <= 0 {
				views = a.Impressions
			}
			if views > 0 {
				a.RPM = round2(a.RevenueBase / (float64(views) / 1000.0))
			}
		}
		rep.Totals.Followers += a.Followers
		rep.Totals.Following += a.Following
		rep.Totals.Listed += a.Listed
		rep.Totals.LifetimePosts += a.LifetimePosts
		rep.Totals.NetFollowers += a.NetFollowers
		if !acctHasPosts[acctKey{source: a.Source, account: a.Account}] {
			rep.Totals.PostsInRange += a.PostsInRange
		}
		rep.Goals = append(rep.Goals, socialGoalsFor(*a)...)
	}
	rep.Totals.WatchHours = round2(rep.Totals.WatchHours)
	rep.Totals.WatchHoursPrev = round2(rep.Totals.WatchHoursPrev)
	rep.Totals.RevenueBase = round2(rep.Totals.RevenueBase)
	rep.Totals.RevenueBasePrev = round2(rep.Totals.RevenueBasePrev)
	if rep.Totals.RevenueBase > 0 {
		views := totalRevViews
		if views <= 0 {
			views = rep.Totals.Impressions
		}
		if views > 0 {
			rep.Totals.RPM = round2(rep.Totals.RevenueBase / (float64(views) / 1000.0))
		}
	}
	if rep.Totals.Following > 0 {
		rep.Totals.FollowerRatio = float64(rep.Totals.Followers) / float64(rep.Totals.Following)
	}
	if rep.Totals.Impressions > 0 {
		rep.Totals.EngagementRate = float64(rep.Totals.Engagements) / float64(rep.Totals.Impressions)
	}

	// Sort top posts by impressions descending, then newest first.
	sort.Slice(rep.Posts, func(i, j int) bool {
		if rep.Posts[i].Impressions != rep.Posts[j].Impressions {
			return rep.Posts[i].Impressions > rep.Posts[j].Impressions
		}
		return rep.Posts[i].PublishedAt.After(rep.Posts[j].PublishedAt)
	})
	if len(rep.Posts) > 50 {
		rep.Posts = rep.Posts[:50]
	}

	// Build YouTube creator-growth insights when YouTube is present in scope.
	if hasYouTube {
		yt := &core.SocialYouTubeInsights{
			TrafficSources: []core.SocialTrafficPoint{},
			Videos:         ytVideos,
		}
		if ytAVDWeight > 0 {
			yt.AvgViewDurationSec = round2(ytAVDSum / ytAVDWeight)
			yt.HasRetention = true
		}
		if ytAVDPrevW > 0 {
			yt.AvgViewDurationPrev = round2(ytAVDPrevSum / ytAVDPrevW)
		}
		if ytRetWeight > 0 {
			yt.AvgViewPercentage = round2(ytRetSum / ytRetWeight)
			yt.HasRetention = true
		}
		if ytRetPrevW > 0 {
			yt.AvgViewPercentagePrev = round2(ytRetPrevSum / ytRetPrevW)
		}
		if ytReachImpr > 0 || ytReachPrev > 0 {
			yt.HasReach = true
			yt.ThumbnailImpressions = ytReachImpr
			yt.ThumbnailImpressionsPrev = ytReachPrev
			if ytReachImpr > 0 {
				yt.ThumbnailCTR = math.Round((ytReachClicks/float64(ytReachImpr))*10000) / 10000
			}
			if ytReachPrev > 0 {
				yt.ThumbnailCTRPrev = math.Round((ytReachPrevClicks/float64(ytReachPrev))*10000) / 10000
			}
		}
		if ytSubViews > 0 || ytNonSubViews > 0 {
			yt.HasAudienceSplit = true
			yt.SubscriberViews = ytSubViews
			yt.NonSubscriberViews = ytNonSubViews
			yt.SubscriberWatchHours = round2(ytSubWatch)
			yt.NonSubscriberWatchHours = round2(ytNonSubWatch)
		}

		// Traffic sources breakdown sorted by views descending.
		totalTrafficViews := 0
		for _, v := range ytTrafficViews {
			totalTrafficViews += v
		}
		for src, views := range ytTrafficViews {
			share := 0.0
			if totalTrafficViews > 0 {
				share = math.Round((float64(views)/float64(totalTrafficViews))*10000) / 10000
			}
			yt.TrafficSources = append(yt.TrafficSources, core.SocialTrafficPoint{
				Source:     src,
				Views:      views,
				WatchHours: round2(ytTrafficWatch[src]),
				Share:      share,
			})
		}
		sort.Slice(yt.TrafficSources, func(i, j int) bool {
			if yt.TrafficSources[i].Views != yt.TrafficSources[j].Views {
				return yt.TrafficSources[i].Views > yt.TrafficSources[j].Views
			}
			return yt.TrafficSources[i].Source < yt.TrafficSources[j].Source
		})

		// Attach window reach impressions & CTR to each YouTube video, sort by
		// views descending, and flag top subscriber-driving "gateway" videos.
		for i := range yt.Videos {
			v := &yt.Videos[i]
			if impr := videoReachImpr[v.PostID]; impr > 0 {
				v.ThumbnailImpressions = impr
				v.ThumbnailCTR = math.Round((videoReachClicks[v.PostID]/float64(impr))*10000) / 10000
			}
		}
		sort.Slice(yt.Videos, func(i, j int) bool {
			if yt.Videos[i].Views != yt.Videos[j].Views {
				return yt.Videos[i].Views > yt.Videos[j].Views
			}
			return yt.Videos[i].PublishedAt.After(yt.Videos[j].PublishedAt)
		})
		if len(yt.Videos) > 50 {
			yt.Videos = yt.Videos[:50]
		}
		markYouTubeGatewayVideos(yt.Videos)
		rep.YouTube = yt
	}

	return rep, nil
}

// markYouTubeGatewayVideos flags the strongest subscriber-converting videos so
// the Brand tab highlights "gateway" videos bringing new subscribers in.
func markYouTubeGatewayVideos(videos []core.SocialYouTubeVideo) {
	if len(videos) == 0 {
		return
	}
	idxBySubs := make([]int, 0, len(videos))
	for i := range videos {
		if videos[i].SubscribersGained >= 5 {
			idxBySubs = append(idxBySubs, i)
		}
	}
	sort.Slice(idxBySubs, func(a, b int) bool {
		ia, ib := idxBySubs[a], idxBySubs[b]
		if videos[ia].SubscribersGained != videos[ib].SubscribersGained {
			return videos[ia].SubscribersGained > videos[ib].SubscribersGained
		}
		return videos[ia].SubscriberRate > videos[ib].SubscriberRate
	})
	for rank, idx := range idxBySubs {
		if rank < 2 && videos[idx].SubscribersGained >= 10 {
			videos[idx].Gateway = true
		}
	}
	for i := range videos {
		if videos[i].Views >= 500 && videos[i].SubscribersGained >= 5 && videos[i].SubscriberRate >= 12.0 {
			videos[i].Gateway = true
		}
	}
}

func socialGoalsFor(a core.SocialAccount) []core.SocialGoal {
	switch a.Source {
	case "x":
		return []core.SocialGoal{
			makeGoal(a, "Creator Revenue Sharing", "followers", a.Followers, 500),
			makeGoal(a, "Creator Revenue Sharing", "impressions_90d", a.Impressions90d, 5_000_000),
		}
	case "instagram":
		return []core.SocialGoal{
			makeGoal(a, "Instagram Gifts", "followers", a.Followers, 500),
			makeGoal(a, "Instagram Subscriptions", "followers", a.Followers, 10_000),
		}
	case "facebook":
		return []core.SocialGoal{
			makeGoal(a, "Facebook Stars", "followers", a.Followers, 500),
			makeGoal(a, "Facebook Subscriptions", "followers", a.Followers, 10_000),
		}
	case "youtube":
		goals := []core.SocialGoal{
			makeGoal(a, "YouTube Partner (Fan Funding)", "subscribers", a.Followers, 500),
			makeGoal(a, "YouTube Partner (Ad Revenue)", "subscribers", a.Followers, 1_000),
		}
		if a.WatchHours365d > 0 || a.ShortsViews90d == 0 {
			goals = append(goals, makeGoal(a, "YouTube Partner (Ad Revenue)", "watch_hours_365d", int(math.Round(a.WatchHours365d)), 4_000))
		}
		if a.ShortsViews90d > 0 {
			goals = append(goals, makeGoal(a, "YouTube Partner (Ad Revenue)", "shorts_views_90d", a.ShortsViews90d, 10_000_000))
		}
		return goals
	case "tiktok":
		return []core.SocialGoal{
			makeGoal(a, "TikTok LIVE", "followers", a.Followers, 1_000),
			makeGoal(a, "Creator Rewards Program", "followers", a.Followers, 10_000),
			makeGoal(a, "Creator Rewards Program", "impressions_30d", a.Impressions30d, 100_000),
		}
	case "threads":
		// Meta does not currently offer a public native monetization threshold
		// on Threads; follower milestones still fire as drops.
		return nil
	default:
		return nil
	}
}

func makeGoal(a core.SocialAccount, program, metric string, current, target int) core.SocialGoal {
	prog := 0.0
	if target > 0 {
		prog = float64(current) / float64(target)
		if prog > 1 {
			prog = 1
		}
		if prog < 0 {
			prog = 0
		}
	}
	return core.SocialGoal{
		Source:     a.Source,
		SourceName: a.SourceName,
		Account:    a.Account,
		Program:    program,
		Metric:     metric,
		Current:    current,
		Target:     target,
		Progress:   prog,
		Met:        current >= target,
	}
}

func (s *Store) socialEnabled(ctx context.Context) (bool, error) {
	strict, strictArgs := s.scopeStrict("e")
	var found bool
	err := s.q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM events e WHERE e.kind IN (?, ?, ?, ?)`+strict+`)`,
		append([]any{core.KindSocialProfile, core.KindSocialPost, core.KindAdRevenue, core.KindSocialReach}, strictArgs...)...).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("social enabled: %w", err)
	}
	return found, nil
}

// socialProfiles returns the newest social_profile snapshot per
// (source, product, day, account) up through `to`.
func (s *Store) socialProfiles(ctx context.Context, to string) ([]snapshotRow, error) {
	strict, strictArgs := s.scopeStrict("e")
	args := append([]any{core.KindSocialProfile, to}, strictArgs...)
	rows, err := s.q.QueryContext(ctx, `
		SELECT source, product, day, payload FROM (
			SELECT e.source AS source, e.product AS product, e.day AS day, e.payload AS payload,
			       ROW_NUMBER() OVER (
			           PARTITION BY e.source, e.product, e.day, json_extract(e.payload, '$.account')
			           ORDER BY e.observed_at DESC, e.id DESC) AS rn
			FROM events e
			WHERE e.kind = ? AND e.day <= ?`+strict+`)
		WHERE rn = 1
		ORDER BY day, source`, args...)
	if err != nil {
		return nil, fmt.Errorf("social profiles: %w", err)
	}
	defer rows.Close()

	var out []snapshotRow
	for rows.Next() {
		var r snapshotRow
		if err := rows.Scan(&r.source, &r.product, &r.day, &r.payload); err != nil {
			return nil, fmt.Errorf("scan social profile: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate social profiles: %w", err)
	}
	return out, nil
}

// socialPosts returns the newest social_post snapshot per
// (source, product, post_id) whose publish day sits in [from, to].
func (s *Store) socialPosts(ctx context.Context, from, to string) ([]snapshotRow, error) {
	strict, strictArgs := s.scopeStrict("e")
	args := append([]any{core.KindSocialPost, from, to}, strictArgs...)
	rows, err := s.q.QueryContext(ctx, `
		SELECT source, product, day, payload FROM (
			SELECT e.source AS source, e.product AS product, e.day AS day, e.payload AS payload,
			       ROW_NUMBER() OVER (
			           PARTITION BY e.source, e.product, json_extract(e.payload, '$.post_id')
			           ORDER BY e.observed_at DESC, e.id DESC) AS rn
			FROM events e
			WHERE e.kind = ? AND e.day BETWEEN ? AND ?`+strict+`)
		WHERE rn = 1
		ORDER BY day, source`, args...)
	if err != nil {
		return nil, fmt.Errorf("social posts: %w", err)
	}
	defer rows.Close()

	var out []snapshotRow
	for rows.Next() {
		var r snapshotRow
		if err := rows.Scan(&r.source, &r.product, &r.day, &r.payload); err != nil {
			return nil, fmt.Errorf("scan social post: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate social posts: %w", err)
	}
	return out, nil
}

func (s *Store) socialBreakouts(ctx context.Context) (map[string]bool, error) {
	strict, strictArgs := s.scopeStrict("e")
	args := append([]any{core.KindPostBreakout}, strictArgs...)
	rows, err := s.q.QueryContext(ctx, `
		SELECT e.source, COALESCE(json_extract(e.payload, '$.post_id'), '')
		FROM events e
		WHERE e.kind = ?`+strict, args...)
	if err != nil {
		return nil, fmt.Errorf("social breakouts: %w", err)
	}
	defer rows.Close()

	out := make(map[string]bool)
	for rows.Next() {
		var src, id string
		if err := rows.Scan(&src, &id); err != nil {
			return nil, fmt.Errorf("scan social breakout: %w", err)
		}
		if id != "" {
			out[src+"\x1f"+id] = true
		}
	}
	return out, rows.Err()
}

type socialRevenueRow struct {
	source     string
	day        string
	amountBase float64
	payload    json.RawMessage
}

// socialRevenues returns the newest ad_revenue ledger row per
// (source, product, day, account) in [from, to].
func (s *Store) socialRevenues(ctx context.Context, from, to string) ([]socialRevenueRow, error) {
	strict, strictArgs := s.scopeStrict("e")
	args := append([]any{core.KindAdRevenue, from, to}, strictArgs...)
	rows, err := s.q.QueryContext(ctx, `
		SELECT source, day, amount_base, payload FROM (
			SELECT e.source AS source, e.day AS day, e.amount_base AS amount_base, e.payload AS payload,
			       ROW_NUMBER() OVER (
			           PARTITION BY e.source, e.product, e.day, COALESCE(json_extract(e.payload, '$.account'), e.app)
			           ORDER BY e.observed_at DESC, e.id DESC) AS rn
			FROM events e
			WHERE e.kind = ? AND e.day BETWEEN ? AND ?`+strict+`)
		WHERE rn = 1
		ORDER BY day, source`, args...)
	if err != nil {
		return nil, fmt.Errorf("social revenues: %w", err)
	}
	defer rows.Close()

	var out []socialRevenueRow
	for rows.Next() {
		var r socialRevenueRow
		if err := rows.Scan(&r.source, &r.day, &r.amountBase, &r.payload); err != nil {
			return nil, fmt.Errorf("scan social revenue: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate social revenues: %w", err)
	}
	return out, nil
}

// socialReaches returns the newest social_reach snapshot per
// (source, product, day, account) in [from, to].
func (s *Store) socialReaches(ctx context.Context, from, to string) ([]snapshotRow, error) {
	strict, strictArgs := s.scopeStrict("e")
	args := append([]any{core.KindSocialReach, from, to}, strictArgs...)
	rows, err := s.q.QueryContext(ctx, `
		SELECT source, product, day, payload FROM (
			SELECT e.source AS source, e.product AS product, e.day AS day, e.payload AS payload,
			       ROW_NUMBER() OVER (
			           PARTITION BY e.source, e.product, e.day, COALESCE(json_extract(e.payload, '$.account'), e.app)
			           ORDER BY e.observed_at DESC, e.id DESC) AS rn
			FROM events e
			WHERE e.kind = ? AND e.day BETWEEN ? AND ?`+strict+`)
		WHERE rn = 1
		ORDER BY day, source`, args...)
	if err != nil {
		return nil, fmt.Errorf("social reaches: %w", err)
	}
	defer rows.Close()

	var out []snapshotRow
	for rows.Next() {
		var r snapshotRow
		if err := rows.Scan(&r.source, &r.product, &r.day, &r.payload); err != nil {
			return nil, fmt.Errorf("scan social reach: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate social reaches: %w", err)
	}
	return out, nil
}
