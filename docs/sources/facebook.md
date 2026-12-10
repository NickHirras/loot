# Facebook Pages

Tracks one or more Facebook Pages via the Meta Graph API: daily follower counts,
recent published posts' performance (`post_media_view` views, reactions,
comments, shares), follower milestone drops, breakout post drops, daily chest
summaries, and progress toward Facebook monetization thresholds (500 followers
for Facebook Stars, 10,000 followers for Facebook Subscriptions).

> **Pages only:** Meta's Graph API only exposes **Facebook Pages** (including
> creator Pages and business/app Pages), not personal Facebook profiles (even
> with Professional Mode enabled).

## 1. Choose a token path

### Option A: Meta Business System User token (recommended for servers)

Best when your Pages live in Meta Business Suite (or if you already run
`sources.metaads` or `sources.instagram`):

1. In **Meta Business Suite → Business settings → Users → System users**, create
   or reuse a System user and **Assign assets** for every Facebook Page you want
   to track (with view/analyze access).
2. Generate a token with **`pages_show_list`**, **`pages_read_engagement`**, and
   **`read_insights`**.
3. Loot automatically calls `GET /me/accounts` to resolve each Page's own Page
   Access Token (cached once per poll per token), so one System User token can
   poll multiple Pages cleanly without manual token exchange.

If `sources.metaads.access_token_path` already holds a System User token with
those permissions, you may omit `sources.facebook.access_token_path` and Loot
will reuse it.

### Option B: Direct Page Access Token

If you want to track a Page outside your Business portfolio (for example, a
separate personal creator Page alongside business Pages), supply its Page Access
Token directly on that entry under `pages:`.

## 2. Configure (single or multiple Pages)

You can track as many Pages as you want — sharing one default token, using
per-Page tokens, or mixing both — and group them under `apps:` so the header
scope selector separates personal brand from each business/app:

```yaml
apps:
  - name: Personal Brand
    match:
      x: ["@yourhandle"]
      instagram: ["@yourighandle"]
      facebook: ["@yourcreatorpage"]
  - name: My App
    match:
      appstore: ["My App"]
      instagram: ["@myapp"]
      facebook: ["@myapppage"] # or the Page's display name if it has no @username

sources:
  facebook:
    # Default token for Pages that don't set their own.
    # Leave empty to reuse sources.metaads.access_token_path.
    access_token: ""
    access_token_path: "/etc/loot/meta-business-token"
    pages:
      - "102938475611111"        # uses default token
      - "102938475622222"        # uses default token
      - id: "102938475633333"    # separate Page with its own Page Access Token
        access_token_path: "/etc/loot/fb-creator-page-token"
    # api_version: v27.0
    track_posts: true
    post_window_days: 14
    max_posts_per_poll: 25
    breakout_impressions: 10000  # views threshold for post_breakout drops
    poll_interval: 3h
```

Environment overrides: `LOOT_FACEBOOK_ACCESS_TOKEN`,
`LOOT_FACEBOOK_ACCESS_TOKEN_PATH`, `LOOT_FACEBOOK_PAGES` (comma-separated Page
IDs), `LOOT_FACEBOOK_API_VERSION`, `LOOT_FACEBOOK_BASE_URL`,
`LOOT_FACEBOOK_TRACK_POSTS`, `LOOT_FACEBOOK_POST_WINDOW_DAYS`,
`LOOT_FACEBOOK_MAX_POSTS_PER_POLL`, `LOOT_FACEBOOK_BREAKOUT_IMPRESSIONS`,
`LOOT_FACEBOOK_POLL_INTERVAL`.

Loot never logs your tokens: both the configured token and any exchanged Page
Access Token are scrubbed from every URL and error message.

## 3. Check it

```bash
./bin/loot check
```

`loot check` verifies every configured Page, its `/published_posts` read, and
post insights on the latest post. If profile and posts work but `read_insights`
is missing, `check` prints a warning so you know views will read as `0` until
that permission is granted.

## Events emitted

| Kind | Behavior | Details |
| --- | --- | --- |
| `social_profile` | Silent snapshot | Daily Page `followers` (`followers_count`, falling back to `fan_count`) |
| `social_post` | Silent snapshot | Post `impressions` (`post_media_view`), `likes` (reactions), `replies` (comments), `reposts` (shares) |
| `followers_milestone` | Drop (`rare` / `epic` / `legendary`) | Crossed 50, 100, 250, 500, 1k, 2.5k, 5k, 10k, … |
| `post_breakout` | Drop (`rare` / `epic` on record) | Post crossed `breakout_impressions` views; clicks through to `permalink_url` |
| `social_day` | Daily chest drop (`common` / `epic` on record) | Yesterday's net followers, posts published, views, engagements |

The first poll establishes a baseline so existing Pages do not flood the feed
with historical milestones or old viral posts.

## Notes & limits

- **`post_media_view` replaces `post_impressions`:** Meta retired legacy
  `post_impressions` in favor of `post_media_view`. Loot queries
  `post_media_view` first and falls back automatically if an older `api_version`
  is configured.
- **No following / bookmarks count:** Facebook Pages do not expose a following
  count or post saves in the Graph API; the Brand tab omits those fields cleanly
  for Facebook rows.
- **Rate limits:** If Meta returns HTTP 429 or Graph throttling codes (`4`,
  `17`, `32`, `613`, `80000`–`80014`), Loot pauses polling until the cooldown
  passes without losing state.
