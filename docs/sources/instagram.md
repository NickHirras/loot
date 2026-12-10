# Instagram

Tracks your personal brand on Instagram via the Instagram Graph API: daily
profile counts (followers, following, lifetime posts), recent posts and Reels
performance (views, saves, shares, likes, comments), follower milestone drops,
breakout post drops, daily chest summaries, and progress toward Instagram
monetization thresholds (500 followers for Instagram Gifts, 10,000 followers
for Instagram Subscriptions).

> **Account requirement:** Meta only exposes profile and media insights for
> **Instagram Professional accounts** (Creator or Business). Switching a
> personal account to Creator or Business in the Instagram app is free and
> reversible.

## 1. Choose a token path

Meta offers two official ways to authenticate with the Instagram Graph API.
Loot supports both automatically:

### Option A: Meta Business System User token (recommended for servers)

Best if your Instagram Professional account is linked to a Facebook Page in
Meta Business Suite (or if you already run `sources.metaads`):

1. Link your Instagram Professional account to a Facebook Page in Meta Business
   Suite (**Business settings → Accounts → Instagram accounts**).
2. Create or reuse a **System user** (**Users → System users**), assign your
   Instagram account and linked Facebook Page with view access, and generate a
   token with **`instagram_basic`** and **`instagram_manage_insights`** (plus
   `pages_read_engagement` if required by your app). System user tokens do not
   expire when you change your password.
3. Find your numeric **Instagram Professional Account ID** (for example,
   `17841400123456789`) from Graph API Explorer (`GET /<page_id>?fields=instagram_business_account`)
   or Business settings.

Tokens from Facebook / Business Login use `https://graph.facebook.com`
automatically. If you already configure `sources.metaads.access_token_path`
with a system user token that also has `instagram_basic` and
`instagram_manage_insights`, you may omit `sources.instagram.access_token_path`
and Loot will reuse it.

### Option B: Instagram Login token (no Facebook Page required)

Best if your Creator/Business account is not linked to a Facebook Page:

1. In the Meta App Dashboard, add the **Instagram API with Instagram Login**
   product and authorize your account with **`instagram_business_basic`** and
   **`instagram_business_manage_insights`**, exchanging the short-lived token
   for a 60-day long-lived token.
2. Put `"me"` (or your numeric Instagram account ID) in `accounts`.

Tokens beginning with `IG` automatically target `https://graph.instagram.com`.
You can also set `base_url` explicitly if needed.

## 2. Configure (single or multiple accounts)

You can track multiple Instagram accounts at once — e.g. both your personal
Creator account and business/app accounts — and mix a shared Meta Business
System User token with per-account tokens (such as an Instagram Login `IG…`
token for a personal account that isn't linked to a Facebook Page). Map each
handle under `apps:` to separate personal brand from each business in the
header scope filter:

```yaml
apps:
  - name: Personal Brand
    match:
      x: ["@yourhandle"]
      instagram: ["@yourpersonalig"]
      facebook: ["@yourcreatorpage"]
  - name: My App
    match:
      appstore: ["My App"]
      instagram: ["@myappig"]
      facebook: ["@myapppage"]

sources:
  instagram:
    # Default token for accounts that don't set their own.
    # Leave empty to reuse sources.metaads.access_token_path.
    access_token: ""
    access_token_path: "/etc/loot/instagram-token"
    accounts:
      - "17841400123456789"   # business account using default token
      - "17841400987654321"   # another business account using default token
      - id: "me"              # personal Creator account via Instagram Login
        access_token_path: "/etc/loot/instagram-personal-token"
    # api_version: v27.0
    # base_url: ""          # auto per token: graph.instagram.com for IG* tokens, else graph.facebook.com
    track_posts: true
    post_window_days: 14
    max_posts_per_poll: 25
    breakout_impressions: 10000 # views threshold for post_breakout drops
    breakout_bookmarks: 50      # saves threshold for post_breakout drops
    poll_interval: 3h
```

Environment overrides: `LOOT_INSTAGRAM_ACCESS_TOKEN`,
`LOOT_INSTAGRAM_ACCESS_TOKEN_PATH`, `LOOT_INSTAGRAM_ACCOUNTS`
(comma-separated), `LOOT_INSTAGRAM_API_VERSION`, `LOOT_INSTAGRAM_BASE_URL`,
`LOOT_INSTAGRAM_TRACK_POSTS`, `LOOT_INSTAGRAM_POST_WINDOW_DAYS`,
`LOOT_INSTAGRAM_MAX_POSTS_PER_POLL`, `LOOT_INSTAGRAM_BREAKOUT_IMPRESSIONS`,
`LOOT_INSTAGRAM_BREAKOUT_BOOKMARKS`, `LOOT_INSTAGRAM_POLL_INTERVAL`.

Loot never logs your token: `access_token` is scrubbed from every URL and error
message before it reaches logs or `/api/sources`.

## 3. Check it

```bash
./bin/loot check
```

`loot check` verifies the token, resolves the first account, and (when
`track_posts` is enabled) checks `/media` and `/insights` on the latest post.
If the profile and media read work but insights permissions are missing, `check`
prints a warning instead of failing so you know views/saves/shares will read as
`0` until `instagram_manage_insights` (or `instagram_business_manage_insights`)
is granted.

## Events emitted

| Kind | Behavior | Details |
| --- | --- | --- |
| `social_profile` | Silent snapshot | Daily `followers`, `following`, `posts` |
| `social_post` | Silent snapshot | Post/Reel `impressions` (Meta `views`), `bookmarks` (`saved`), `likes`, `replies` (`comments`), `reposts` (`shares`) |
| `followers_milestone` | Drop (`rare` / `epic` / `legendary`) | Crossed 50, 100, 250, 500, 1k, 2.5k, 5k, 10k, … |
| `post_breakout` | Drop (`rare` / `epic` on record) | Post/Reel crossed `breakout_impressions` (views) or `breakout_bookmarks` (saves); clicks through to the permalink |
| `social_day` | Daily chest drop (`common` / `epic` on record) | Yesterday's net followers, posts, views, engagements, saves |

The first poll establishes a baseline so existing accounts do not replay old
milestones or historical viral posts into the feed.

## Notes & limits

- **Views replace legacy impressions/plays:** Starting with Graph API v22+,
  Meta unified feed impressions, carousel impressions, and Reel plays into the
  `views` metric. Loot requests `views,saved,shares,reach` first and falls back
  automatically if an older pinned `api_version` or media format rejects a
  metric.
- **Pre-conversion posts:** Media published before an account switched from
  Personal to Creator/Business returns Graph subcode `2108006` for insights;
  Loot skips insights for those posts cleanly while still keeping their likes
  and comments.
- **Insights delay:** Meta can take up to 48 hours to finalize insights on a
  brand-new post. Because Loot refreshes the trailing `post_window_days`
  (default 14) on every poll, views, saves, and shares update automatically as
  they settle.
- **Rate limits:** If Meta returns HTTP 429 or Graph throttling codes (`4`,
  `17`, `32`, `613`, `80000`–`80014`), Loot pauses polling until the cooldown
  passes without losing state.
