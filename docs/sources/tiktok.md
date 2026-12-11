# TikTok

Tracks one or more TikTok accounts via the TikTok Display API v2
(`open.tiktokapis.com`): daily profile counts (followers, following, lifetime
videos), recent videos' metrics (views, likes, comments, shares), follower
milestone drops, breakout video drops, daily chest summaries, and progress
toward TikTok monetization gates (**TikTok LIVE** at 1,000 followers;
**Creator Rewards Program** at 10,000 followers and 100,000 30-day video views).

## 1. Create a TikTok app and authorize your account

1. In the [TikTok for Developers Portal](https://developers.tiktok.com/),
   create an app and enable the **Login Kit** and **Display API** products.
2. Note your app's **Client Key** and **Client Secret**.
3. Run the TikTok OAuth v2 authorization flow for your account requesting the
   scopes:
   - **`user.info.basic`** (`open_id`, `display_name`)
   - **`user.info.profile`** (`username`, `profile_deep_link`)
   - **`user.info.stats`** (`follower_count`, `following_count`, `likes_count`, `video_count`)
   - **`video.list`** (recent videos and their views, likes, comments, shares)
4. Exchange the authorization code at `POST https://open.tiktokapis.com/v2/oauth/token/`
   and save the returned **`refresh_token`** (valid up to 365 days) along with
   your `client_secret` to `0600` files outside your repository.

> **Why `refresh_token` is recommended:** TikTok user `access_token` values
> expire after **24 hours**, and TikTok **rotates** the `refresh_token` on
> every refresh (immediately invalidating the old one). When you configure
> `client_key` + `client_secret` + `refresh_token`, Loot automatically refreshes
> access tokens and persists each rotated `refresh_token` inside SQLite
> (`source_state`) on every poll — even if a subsequent API call fails. If you
> ever re-authorize and replace your refresh-token file, Loot detects the
> changed file hash and adopts the new token automatically.

## 2. Configure (single or multiple accounts)

### Single account shorthand

```yaml
sources:
  tiktok:
    client_key: "aw1234567890abcd"
    client_secret_path: "/etc/loot/tiktok-client-secret"
    refresh_token_path: "/etc/loot/tiktok-refresh-token"
    # Or use an externally managed access_token(_path) instead:
    # access_token_path: "/etc/loot/tiktok-access-token"
    track_posts: true
    post_window_days: 14
    max_posts_per_poll: 25
    breakout_impressions: 10000   # views threshold for post_breakout drops
    poll_interval: 3h
```

### Multiple accounts (personal + app/brand)

```yaml
apps:
  - name: Personal Brand
    match:
      x: ["@yourhandle"]
      instagram: ["@yourpersonalig"]
      threads: ["@yourpersonalig"]
      tiktok: ["@yourpersonal"]
  - name: My App
    match:
      appstore: ["My App"]
      tiktok: ["@myapptiktok"]

sources:
  tiktok:
    client_key: "aw1234567890abcd"
    client_secret_path: "/etc/loot/tiktok-client-secret"
    accounts:
      - id: personal
        refresh_token_path: "/etc/loot/tiktok-personal-refresh-token"
      - id: myapp
        refresh_token_path: "/etc/loot/tiktok-myapp-refresh-token"
    track_posts: true
    post_window_days: 14
    max_posts_per_poll: 25
    breakout_impressions: 10000
    poll_interval: 3h
```

Environment overrides (single-account): `LOOT_TIKTOK_CLIENT_KEY`,
`LOOT_TIKTOK_CLIENT_KEY_PATH`, `LOOT_TIKTOK_CLIENT_SECRET`,
`LOOT_TIKTOK_CLIENT_SECRET_PATH`, `LOOT_TIKTOK_ACCESS_TOKEN`,
`LOOT_TIKTOK_ACCESS_TOKEN_PATH`, `LOOT_TIKTOK_REFRESH_TOKEN`,
`LOOT_TIKTOK_REFRESH_TOKEN_PATH`, `LOOT_TIKTOK_BASE_URL`,
`LOOT_TIKTOK_TRACK_POSTS`, `LOOT_TIKTOK_POST_WINDOW_DAYS`,
`LOOT_TIKTOK_MAX_POSTS_PER_POLL`, `LOOT_TIKTOK_BREAKOUT_IMPRESSIONS`,
`LOOT_TIKTOK_POLL_INTERVAL`.

Loot never logs your secrets: `access_token`, `refresh_token`, and
`client_secret` are scrubbed from every error before it reaches logs or
`/api/sources`.

## 3. Check it

```bash
./bin/loot check
```

- When an `access_token` is configured, `loot check` calls `/v2/user/info/` and
  (if `track_posts` is enabled) `/v2/video/list/`. If `video.list` scope is
  missing, it prints a warning so you know video counts and views will read as
  `0` until that scope is granted.
- When only `refresh_token` is configured, `loot check` verifies your config
  and prints a warning instead of hitting `/v2/oauth/token/` — because TikTok
  immediately invalidates the old refresh token upon rotation and `loot check`
  does not write to SQLite state. Live token refresh runs automatically inside
  `loot serve`.

## Events emitted

| Kind | Behavior | Details |
| --- | --- | --- |
| `social_profile` | Silent snapshot | Daily `followers`, `following`, lifetime `posts` (`video_count`) |
| `social_post` | Silent snapshot | Video `impressions` (`view_count`), `likes` (`like_count`), `replies` (`comment_count`), `reposts` (`share_count`) |
| `followers_milestone` | Drop (`rare` / `epic` / `legendary`) | Crossed 50, 100, 250, 500, 1k, 2.5k, 5k, 10k, … |
| `post_breakout` | Drop (`rare` / `epic` on record) | Video crossed `breakout_impressions` views; clicks through to its TikTok URL |
| `social_day` | Daily chest drop (`common` / `epic` on record) | Yesterday's net followers, videos published, views, engagements |

The first poll establishes a baseline so existing accounts do not flood the feed
with historical milestones or old viral videos.

## Notes & limits

- **Partial scope fallback:** TikTok allows users to approve only a subset of
  requested scopes. Loot requests the full user-info field list first and steps
  down automatically if `user.info.profile` or `user.info.stats` was declined.
- **Pagination:** `/v2/video/list/` returns at most 20 videos per request; Loot
  paginates automatically up to `max_posts_per_poll` (default 25) and stops as
  soon as videos fall outside `post_window_days` (default 14).
- **Proactive refresh-token expiry alerts:** Loot persists TikTok's
  `refresh_expires_in` timestamp in SQLite (`source_state`). When 14 days or
  fewer remain before re-authorization is required, Loot emits `token_expiring`
  feed drops (at 14d, 7d, and 2d) and highlights the source in the header
  status pill.
- **Rate limits:** On HTTP 429 or TikTok `rate_limit_exceeded`, Loot pauses
  polling until the cooldown window passes without losing state.
