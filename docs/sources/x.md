# X (Twitter)

Tracks your personal brand on X via the X API v2: daily profile counts
(followers, following, lifetime posts, listed count), recent posts' public
metrics (impressions, bookmarks, likes, replies, reposts, quotes), follower
milestone drops, breakout post drops, daily chest summaries, and progress
toward X Creator Revenue Sharing eligibility (500 followers and 5M organic
impressions in 90 days).

## Pay-per-use API cost

X bills self-serve API reads per record returned. Loot is built to stay cheap:

- **Profile snapshots** fetch a single user record (`public_metrics`). Loot
  **never** pulls follower or following lists.
- **Recent post metrics** refresh only a trailing window (`post_window_days`,
  default 14 days, capped at `max_posts_per_poll`, default 25) on a relaxed
  cadence (`poll_interval`, default `3h`).
- Set `track_posts: false` if you only want profile counts (followers,
  following, post count, listed) for pennies a month.

Both profile and post `public_metrics` (including `impression_count` and
`bookmark_count`) work with a standard **App-level Bearer Token** from the X
Developer Console—no OAuth user login flow required.

## Configure

```yaml
apps:
  - name: Personal Brand
    match:
      x: ["@yourhandle"]

sources:
  x:
    # Prefer bearer_token_path so the secret stays out of loot.yaml.
    bearer_token: ""
    bearer_token_path: "/etc/loot/x-bearer-token"
    accounts:
      - yourhandle
    track_posts: true
    post_window_days: 14
    max_posts_per_poll: 25
    breakout_impressions: 10000
    breakout_bookmarks: 50
    poll_interval: 3h
```

Environment overrides: `LOOT_X_BEARER_TOKEN`, `LOOT_X_BEARER_TOKEN_PATH`,
`LOOT_X_ACCOUNTS` (comma-separated), `LOOT_X_TRACK_POSTS`,
`LOOT_X_POST_WINDOW_DAYS`, `LOOT_X_MAX_POSTS_PER_POLL`,
`LOOT_X_BREAKOUT_IMPRESSIONS`, `LOOT_X_BREAKOUT_BOOKMARKS`,
`LOOT_X_POLL_INTERVAL`.

Run `loot check` to verify the token and handle before starting the server.

## Events emitted

| Kind | Behavior | Details |
| --- | --- | --- |
| `social_profile` | Silent snapshot | Daily `followers`, `following`, `posts`, `listed` |
| `social_post` | Silent snapshot | Post `impressions`, `bookmarks`, `likes`, `replies`, `reposts`, `quotes` |
| `followers_milestone` | Drop (`rare` / `epic` / `legendary`) | Crossed 50, 100, 250, 500, 1k, 2.5k, 5k, 10k, … |
| `post_breakout` | Drop (`rare` / `epic` on record) | Post crossed `breakout_impressions` or `breakout_bookmarks` (clicks through to the post) |
| `social_day` | Daily chest drop (`common` / `epic` on record) | Yesterday's net followers, posts, impressions, engagements, bookmarks |

The first poll establishes a baseline so existing accounts do not replay old
milestones or historical viral posts into the feed.
