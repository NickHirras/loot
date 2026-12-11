# Threads

Tracks one or more Threads accounts via the Meta Threads API
(`graph.threads.net`): daily follower counts (via `threads_insights`), recent
posts' insights (views, likes, replies, reposts, quotes, shares), follower
milestone drops, breakout post drops, and daily chest summaries.

## 1. Create a Threads API token

Threads uses its own Meta App use case and OAuth tokens on `graph.threads.net`
(separate from Meta Business System User tokens used by `sources.metaads`,
`sources.instagram`, and `sources.facebook`):

1. In the [Meta App Dashboard](https://developers.facebook.com/apps/), create or
   open an app and add the **Access the Threads API** use case.
2. Add your Threads account as a Threads tester (or submit for App Review if
   tracking accounts outside your app's tester list).
3. Authorize the account with **`threads_basic`** and
   **`threads_manage_insights`**, then exchange the short-lived authorization
   token for a **60-day long-lived Threads user access token** via
   `GET https://graph.threads.net/access_token?grant_type=th_exchange_token&client_secret=...&access_token=...`
   (or generate one directly in the Threads API User Token Generator).
4. Save the token to a `0600` file outside your repository (for example
   `/etc/loot/threads-token`).

## 2. Configure (single or multiple accounts)

You can track one account using `"me"` (or its numeric Threads user ID), or
multiple personal and business Threads accounts side by side with per-account
tokens. Map each handle under `apps:` to separate personal brand from each
app/business in the header scope filter:

```yaml
apps:
  - name: Personal Brand
    match:
      x: ["@yourhandle"]
      instagram: ["@yourpersonalig"]
      facebook: ["@yourcreatorpage"]
      threads: ["@yourpersonalig"]
      tiktok: ["@yourtiktok"]
  - name: My App
    match:
      appstore: ["My App"]
      threads: ["@myappthreads"]

sources:
  threads:
    # Default token for accounts that don't set their own.
    access_token: ""
    access_token_path: "/etc/loot/threads-token"
    accounts:
      - "me"                      # uses default token
      - id: "me"                  # second Threads account with its own token
        access_token_path: "/etc/loot/threads-myapp-token"
    # api_version: v1.0
    # base_url: "https://graph.threads.net"
    track_posts: true
    post_window_days: 14
    max_posts_per_poll: 25
    breakout_impressions: 10000   # views threshold for post_breakout drops
    poll_interval: 3h
```

Environment overrides: `LOOT_THREADS_ACCESS_TOKEN`,
`LOOT_THREADS_ACCESS_TOKEN_PATH`, `LOOT_THREADS_ACCOUNTS` (comma-separated),
`LOOT_THREADS_API_VERSION`, `LOOT_THREADS_BASE_URL`,
`LOOT_THREADS_TRACK_POSTS`, `LOOT_THREADS_POST_WINDOW_DAYS`,
`LOOT_THREADS_MAX_POSTS_PER_POLL`, `LOOT_THREADS_BREAKOUT_IMPRESSIONS`,
`LOOT_THREADS_POLL_INTERVAL`.

Loot never logs your token: `access_token` is scrubbed from every URL and error
message before it reaches logs or `/api/sources`.

## 3. Check it

```bash
./bin/loot check
```

`loot check` verifies every configured account's profile, `followers_count`
user insight, and (when `track_posts` is enabled) the latest post's insights.
If the profile works but `threads_manage_insights` is missing, `check` prints a
warning so you know followers and post metrics will read as `0` until that
scope is granted.

## Events emitted

| Kind | Behavior | Details |
| --- | --- | --- |
| `social_profile` | Silent snapshot | Daily `followers` (from `/{user-id}/threads_insights?metric=followers_count`) |
| `social_post` | Silent snapshot | Post `impressions` (`views`), `likes`, `replies`, `reposts` (`reposts + shares`), `quotes` |
| `followers_milestone` | Drop (`rare` / `epic` / `legendary`) | Crossed 50, 100, 250, 500, 1k, 2.5k, 5k, 10k, … |
| `post_breakout` | Drop (`rare` / `epic` on record) | Post crossed `breakout_impressions` views; clicks through to its permalink |
| `social_day` | Daily chest drop (`common` / `epic` on record) | Yesterday's net followers, posts published, views, engagements |

The first poll establishes a baseline so existing accounts do not flood the feed
with historical milestones or old viral posts.

## Notes & limits

- **Repost facades skipped:** Pure reposts of other people's threads
  (`media_type: REPOST_FACADE`) carry no insights in Meta's API and are skipped
  automatically so only your own posts and quote posts appear in Top posts.
- **No following / lifetime post count / bookmarks:** Meta's Threads API does
  not expose following count, lifetime post count, or saves; the Brand tab
  omits those fields cleanly for Threads rows.
- **Monetization goals:** Meta does not currently offer a public native
  monetization program on Threads, so Loot does not invent monetization goals
  for Threads accounts (follower milestone drops still fire normally).
- **Metric fallbacks:** Loot requests `views,likes,replies,reposts,quotes,shares`
  first and steps down automatically if Meta rejects an unsupported metric
  (code `100`) on a particular post.
- **Automatic 60-day token refresh:** Once a configured long-lived token is at
  least 25 hours old, Loot automatically renews it via
  `GET /refresh_access_token?grant_type=th_refresh_token` and persists the
  refreshed token and its expiry inside SQLite (`source_state`), refreshing
  again whenever 30 days or fewer remain. If renewal ever fails long enough
  that fewer than 14 days remain, Loot emits a `token_expiring` drop and flags
  the source in the header status pill.
- **Rate limits:** If Meta returns HTTP 429 or Graph throttling codes (`4`,
  `17`, `32`, `613`, `80000`–`80014`), Loot pauses polling until the cooldown
  passes without losing state.
