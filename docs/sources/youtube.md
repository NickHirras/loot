# YouTube

Tracks your YouTube channels via the **YouTube Data API v3**, **YouTube
Analytics API v2**, and (optionally) **YouTube Reporting API v1**: daily
subscriber growth, channel-wide views, watch hours, Average View Duration &
retention %, Traffic Sources (Browse, Suggested, Search, Shorts, External),
Discovery vs. Loyalty (`subscribedStatus` non-subscribers vs. subscribers),
YouTube Partner Program (YPP) eligibility progress (500 / 1,000 subscribers,
4,000 public 365-day watch hours, 10M 90-day Shorts views), per-video retention
& subscriber conversion ("Gateway" videos), optional Thumbnail Impressions &
CTR (`channel_reach_basic_a1` bulk CSV jobs), breakout video drops, daily
chests, and — for monetized channels — daily YPP revenue & RPM flowing into
both the **Brand** tab and **Vault / Hearth** revenue.

## 1. Choose an auth path

Google requires **OAuth 2.0** (not a service account) for YouTube Analytics and
monetization data, and supports a simpler **API Key** for public stats only.
Loot supports both — and lets you mix them across channels in the same config:

### Option A: OAuth 2.0 (recommended — full growth, watch hours, YPP & revenue)

1. In [Google Cloud Console](https://console.cloud.google.com/), create or
   select a project and enable:
   - **YouTube Data API v3**
   - **YouTube Analytics API**
   - **YouTube Reporting API** *(optional — enables bulk `channel_reach_basic_a1`
     CSV jobs for thumbnail Impressions & CTR using the exact same OAuth token)*
2. Under **APIs & Services → OAuth consent screen**, configure your app
   (External → Testing is fine for your own channels; add your Google account(s)
   under **Test users**). Note that apps left in *Testing* expire refresh tokens
   after 7 days; publishing the consent screen (or using an internal Workspace
   app) keeps refresh tokens long-lived.
3. Under **APIs & Services → Credentials → Create credentials → OAuth client ID**,
   choose **Desktop app**. Copy the **Client ID** and **Client secret**.
4. Run Loot's built-in loopback helper once per channel / Brand Account:

```bash
./bin/loot auth youtube \
  --client-id "YOUR_CLIENT_ID.apps.googleusercontent.com" \
  --client-secret "YOUR_CLIENT_SECRET" \
  --out /etc/loot/youtube-main-refresh-token
```

Open the printed URL in your browser, pick the Google Account **and the specific
YouTube channel / Brand Account** you want to authorize, and approve the three
read-only scopes:

- `youtube.readonly` (channel metadata, subscribers, recent uploads)
- `yt-analytics.readonly` (daily views, watch time, net subscribers, YPP
  365-day watch hours & 90-day Shorts views)
- `yt-analytics-monetary.readonly` (optional YPP `estimatedRevenue`, AdSense +
  YouTube Premium breakdown, CPM/RPM — pass `--no-monetary` to omit)

Repeat `loot auth youtube --out /etc/loot/youtube-second-refresh-token` for each
additional channel or Brand Account.

### Option B: Public API key (no OAuth — public stats only)

If you only want standing subscriber counts, lifetime views, video counts, and
recent upload views/likes/comments (no watch hours, no exact daily Analytics
deltas, no revenue):

1. Enable **YouTube Data API v3** in Google Cloud Console.
2. Create an **API key** (restrict it to **YouTube Data API v3**).
3. Configure `api_key_path` and list channels by `@handle` or `UC…` channel ID.

## 2. Configure (single or multiple channels)

You can track multiple YouTube channels side by side — e.g. your personal
channel, a product channel under a Brand Account, and a public-only channel —
and map each channel's `@handle` under `apps:` to separate personal brand from
each product in Loot's header scope filter:

```yaml
apps:
  - name: Personal Brand
    match:
      x: ["@yourhandle"]
      instagram: ["@yourpersonalig"]
      facebook: ["@yourcreatorpage"]
      youtube: ["@yourchannel"]
  - name: My App
    match:
      appstore: ["My App"]
      youtube: ["@myappchannel"]

sources:
  youtube:
    client_id_path: "/etc/loot/youtube-client-id"
    client_secret_path: "/etc/loot/youtube-client-secret"
    # Default refresh token for channels that do not specify their own:
    refresh_token_path: "/etc/loot/youtube-main-refresh-token"
    # Optional Data API v3 key for public-only channels:
    # api_key_path: "/etc/loot/youtube-api-key"
    channels:
      - id: "mine"                  # primary channel using default refresh token
      - id: "mine"                  # second channel / Brand Account with its own token
        refresh_token_path: "/etc/loot/youtube-second-refresh-token"
      # - "@public_channel"         # public-only channel via api_key
    currency: "USD"                 # Analytics Monetary API currency (default USD)
    track_posts: true               # set false for channel metrics only
    track_revenue: true             # set false to skip YPP monetary queries
    track_reach: true               # poll Reporting API channel_reach_basic_a1 for impressions & CTR
    post_window_days: 30            # trailing days of uploads refreshed each poll
    max_posts_per_poll: 25          # 1..50
    breakout_views: 10000           # views threshold for post_breakout drops
    backfill_days: 90               # Analytics history loaded on first run (1..365)
    poll_interval: 3h
```

Environment overrides: `LOOT_YOUTUBE_CLIENT_ID`, `LOOT_YOUTUBE_CLIENT_ID_PATH`,
`LOOT_YOUTUBE_CLIENT_SECRET`, `LOOT_YOUTUBE_CLIENT_SECRET_PATH`,
`LOOT_YOUTUBE_REFRESH_TOKEN`, `LOOT_YOUTUBE_REFRESH_TOKEN_PATH`,
`LOOT_YOUTUBE_API_KEY`, `LOOT_YOUTUBE_API_KEY_PATH`, `LOOT_YOUTUBE_CHANNELS`
(comma-separated), `LOOT_YOUTUBE_CURRENCY`, `LOOT_YOUTUBE_TRACK_POSTS`,
`LOOT_YOUTUBE_TRACK_REVENUE`, `LOOT_YOUTUBE_TRACK_REACH`, `LOOT_YOUTUBE_POST_WINDOW_DAYS`,
`LOOT_YOUTUBE_MAX_POSTS_PER_POLL`, `LOOT_YOUTUBE_BREAKOUT_VIEWS`,
`LOOT_YOUTUBE_BACKFILL_DAYS`, `LOOT_YOUTUBE_POLL_INTERVAL`.

Loot scrubs API keys and tokens from all error messages before they reach logs
or `/api/sources`.

## 3. Check it

```bash
./bin/loot check
```

`loot check` verifies each channel against Data API v3, checks recent uploads
(when `track_posts` is enabled), and for OAuth channels tests both YouTube
Analytics and Monetary Analytics. If a channel is not yet enrolled in the
YouTube Partner Program (HTTP 403 on monetary queries), `loot check` prints an
advisory warning and still succeeds — growth, watch hours, and YPP eligibility
progress continue working normally.

## Events emitted

| Kind | Behavior | Details |
| --- | --- | --- |
| `social_profile` | Silent snapshot | Daily `followers` (subscribers), `posts` (videos), `lifetime_views`, `day_views`, `day_watch_hours`, `avg_view_duration_sec`, `avg_view_percentage`, `traffic_sources`, `subscriber_views` / `non_subscriber_views`, `watch_hours_365d`, `shorts_views_90d`, `monetized` |
| `social_post` | Silent snapshot | Recent video `impressions` (views), `watch_hours`, `avg_view_duration_sec`, `avg_view_percentage`, `subscribers_gained`, `likes`, `replies` (comments), `reposts` (shares), `duration_seconds` |
| `social_reach` | Silent snapshot | Daily channel & per-video `thumbnail_impressions` and weighted clicks/CTR from YouTube Reporting API (`channel_reach_basic_a1`) |
| `ad_revenue` | Silent ledger row (`is_ledger: true`, `quantity: 0`) | Settled daily YPP `estimatedRevenue` (AdSense + YouTube Premium, CPM/RPM); flows into Vault & Hearth revenue and Brand monetization without inflating app sales units |
| `followers_milestone` | Drop (`rare` / `epic` / `legendary`) | Crossed 50, 100, 250, 500, 1k, 2.5k, 5k, 10k, … subscribers |
| `post_breakout` | Drop (`rare` / `epic` on record) | Video crossed `breakout_views`; clicks through to YouTube |
| `social_day` | Daily chest drop (`common` / `epic` on record) | Yesterday's net subscribers, views, watch hours, and settled revenue |

The first poll backfills up to `backfill_days` of silent Analytics history and
settled revenue so Brand and Vault immediately have real curves, while recording
existing milestones and viral videos as a baseline so the live feed is never
flooded with old drops.

## Notes & limits

- **Thumbnail Impressions & CTR (YouTube Reporting API):** Google does not
  expose thumbnail impressions or CTR through the real-time Analytics API v2.
  When `track_reach` is enabled (the default for OAuth channels) and the
  **YouTube Reporting API** is enabled in Google Cloud, Loot automatically
  creates a `channel_reach_basic_a1` reporting job and downloads each daily CSV
  as Google publishes it. Google starts generating CSVs from the day the job is
  created (typically 24–48 hours for the first file, with no historical
  backfill prior to job creation). If the Reporting API is not enabled, Loot
  skips reach polling cleanly without failing.
- **2-day Analytics revenue lag:** YouTube Analytics finalizes daily revenue
  roughly two days after the calendar day ends. Loot only writes `ad_revenue`
  ledger rows for settled days (`today - 2 days` and older) so partial days are
  never locked into the Vault.
- **YPP watch hours exclude Shorts:** When computing `watch_hours_365d` for the
  4,000-hour YouTube Partner Program gate, Loot queries `creatorContentType`
  and excludes Shorts watch time (counting Shorts separately toward the 90-day
  Shorts views goal), matching YouTube Studio's eligibility rules.
- **Public subscriber rounding:** YouTube Data API v3 abbreviates public
  subscriber counts to 3 significant digits once a channel passes 1,000
  subscribers. OAuth Analytics `subscribersGained` / `subscribersLost` still
  gives exact daily net subscriber changes.
- **Tiny quota footprint:** Listing uploads uses `playlistItems.list` +
  `videos.list` (2 quota units per channel) instead of `search.list` (100
  units), easily fitting inside YouTube's default 10,000 daily quota units even
  with many channels.
