package store

import (
	"context"
	"encoding/json"
	"fmt"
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

	type acctKey struct{ source, account string }

	// Group profile snapshots per (source, account), sorted by day ascending.
	type dayProfile struct {
		day string
		p   core.SocialProfile
	}
	byAcct := make(map[acctKey][]dayProfile)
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

	// Ensure accounts that only have posts (no profile snapshot yet) still appear.
	for k := range acctHasPosts {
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

	for _, k := range keys {
		snaps := byAcct[k]
		acc := core.SocialAccount{
			Source:     k.source,
			SourceName: core.SourceDisplayName(k.source),
			Account:    k.account,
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
			acc.LastDay = last.day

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
					if updatedToday && prevSnap != nil {
						rep.Days[di].NetFollowers += cur.p.Followers - prevSnap.p.Followers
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

		if row.day >= rolling90From && row.day <= to {
			rep.Totals.Impressions90d += p.Impressions
			if hasAcct {
				rep.Accounts[ai].Impressions90d += p.Impressions
			}
		}
		if row.day >= prevFrom && row.day <= prevTo {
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
			d.Impressions += p.Impressions
			d.Likes += p.Likes
			d.Replies += p.Replies
			d.Reposts += p.Reposts
			d.Bookmarks += p.Bookmarks
			d.Engagements += eng
		}
		if hasAcct {
			a := &rep.Accounts[ai]
			a.PostsInRange++
			a.Impressions += p.Impressions
			a.Engagements += eng
			a.Bookmarks += p.Bookmarks
		}

		rep.Totals.PostsInRange++
		rep.Totals.Impressions += p.Impressions
		rep.Totals.Likes += p.Likes
		rep.Totals.Replies += p.Replies
		rep.Totals.Reposts += p.Reposts
		rep.Totals.Quotes += p.Quotes
		rep.Totals.Bookmarks += p.Bookmarks
		rep.Totals.Engagements += eng

		rep.Posts = append(rep.Posts, core.SocialPostRow{
			Source:         row.source,
			SourceName:     core.SourceDisplayName(row.source),
			PostID:         p.PostID,
			Account:        p.Account,
			Text:           p.Text,
			URL:            p.URL,
			Day:            row.day,
			PublishedAt:    p.PublishedAt,
			Impressions:    p.Impressions,
			Likes:          p.Likes,
			Replies:        p.Replies,
			Reposts:        p.Reposts,
			Quotes:         p.Quotes,
			Bookmarks:      p.Bookmarks,
			Engagements:    eng,
			EngagementRate: p.EngagementRate(),
			Breakout:       isBreakout,
		})
	}

	// Finalize daily engagement rates.
	for i := range rep.Days {
		if rep.Days[i].Impressions > 0 {
			rep.Days[i].EngagementRate = float64(rep.Days[i].Engagements) / float64(rep.Days[i].Impressions)
		}
	}

	// Finalize account totals, aggregate totals, and monetization goals.
	for i := range rep.Accounts {
		a := &rep.Accounts[i]
		if a.Impressions > 0 {
			a.EngagementRate = float64(a.Engagements) / float64(a.Impressions)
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

	return rep, nil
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
		SELECT EXISTS (SELECT 1 FROM events e WHERE e.kind IN (?, ?)`+strict+`)`,
		append([]any{core.KindSocialProfile, core.KindSocialPost}, strictArgs...)...).Scan(&found)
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
