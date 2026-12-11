<div align="center">

# ◆ Loot

**A self-hosted, gamified dashboard for indie app developers.**

Every install, subscription and cancellation becomes a *drop*, with a rarity, a colour and a sound.

[![CI](https://github.com/NickHirras/loot/actions/workflows/ci.yml/badge.svg)](https://github.com/NickHirras/loot/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/NickHirras/loot?label=release&color=a855f7)](https://github.com/NickHirras/loot/releases/latest) [![Image](https://img.shields.io/badge/ghcr.io-nickhirras%2Floot-3b82f6?logo=docker&logoColor=white)](https://github.com/NickHirras/loot/pkgs/container/loot) [![License](https://img.shields.io/github/license/NickHirras/loot?color=64748b)](LICENSE)

<img src="docs/screenshots/hearth.png" alt="The Hearth: a turning globe with a lit settlement for every country you have sold in, beside an era ladder and a settlement list" width="100%">

<sub>The Hearth, on demo data. Every screenshot here is `loot serve --demo` (see below).</sub>

</div>

---

Shipping an indie app means watching numbers scattered across half a dozen dashboards that all look like accounting software. Loot collects those numbers into one place and treats them like what they actually feel like: loot. A new subscriber is an **uncommon** drop. Their first annual plan is **rare**. Your best install day ever on Flathub is **epic**. The first sale from a country you have never sold in before is a **new settlement**. A cancellation is **cursed**, and it sounds like it.

Money that arrives a whole day at a time (App Store and Play sales reports) does not interrupt the feed. It goes into a **daily chest** that you open when you are ready, and the drops cascade out one by one, quietest first, so the day ends on its best news. Every amount is also converted into one display currency, so the **vault** can answer "how did this month go?" in a single number.

Every country you sell in becomes a settlement on a slowly turning globe (the **Hearth**) that grows from an outpost to a metropolis as customers arrive, and flies each new drop home to your capital as an arc of light. Leave it full screen on a spare monitor and it will tell you how the day is going without you reading a single number.

Loot is a single Go binary with an embedded Svelte dashboard and a SQLite database. There is no cloud service, no account, and no telemetry. You run it on a VPS, a Raspberry Pi or your laptop, point your webhooks at it, and leave the feed open on a second monitor. Sources push or poll into one pipeline: every event is deduplicated, stored, classified into a rarity by a YAML rules engine, and streamed live to every connected browser over a websocket. `loot tail` does the same thing in your terminal, and rings the bell when something good lands.

<div align="center">

| rarity | meaning | example |
|---|---|---|
| ⬜ **common** | routine good news | a renewal, an ordinary install day |
| 🟩 **uncommon** | genuinely nice | a new subscriber |
| 🟦 **rare** | worth looking up for | an annual plan, a first-ever country |
| 🟪 **epic** | a record | best install day you have ever had |
| 🟨 **legendary** | reserved for the big ones | (yours to define) |
| 🟥 **cursed** | bad news | cancellation, billing issue, expiration |

</div>

## Try it in 10 seconds (demo mode)

Loot ships with a whole fictional business inside it. `--demo` fills a **separate** database with four months of plausible history for three invented apps (an App Store subscription business, a weather app that spikes at weekends, a Linux tide clock on Flathub) plus personal-brand X (`@mira_builds`), Instagram (`@mira.builds`), Facebook (`@mirabuilds`), monetized YouTube (`@mira_builds`), Threads (`@mira.builds`), and TikTok (`@mira_builds`) accounts, and then keeps emitting live events while you watch.

```bash
docker run --rm -p 8080:8080 -e LOOT_DEMO=1 ghcr.io/nickhirras/loot:latest
# or, from source:
make build && ./bin/loot serve --demo
```

Then open <http://localhost:8080>. You get a feed with a few thousand drops behind it, a vault with real curves in it, a globe with forty-odd settlements, an era well into **Kingdom**, and **yesterday's chest still shut**, because opening one is the best thing Loot does and you should get to do it.

What you are looking at:

- **Nothing real is touched.** Demo mode writes to `<data_dir>/demo.db` and never opens `loot.db`. It configures no sources, so it never polls a store, never reads a credential and never accepts a webhook. Every event it stores it invented, but it invented them in the shape the real App Store, Google Play, Flathub and RevenueCat sources emit, and pushed them through the same pipeline, so the drops, chests, settlements and XP are all genuinely Loot's.
- **The same binary and the same image.** There is no separate demo build; `LOOT_DEMO=1` (or `demo.enabled: true`) is all it takes, and the container needs no volume.
- **It is reproducible.** The world is generated from a fixed seed (`demo.seed`), so the same seed always produces the same history and the same screenshots.
- **It keeps up.** Leave it a week and the next start quietly generates the days you missed, up to yesterday.

A few knobs:

```bash
./bin/loot serve --demo --demo-pace 5   # five times faster, for recording a video
./bin/loot serve --demo --demo-reset    # rebuild the demo world from scratch first
./bin/loot demo reset                   # delete data/demo.db (asks nothing; it is generated data)
```

`demo.pace` also lives in the config file, along with `demo.seed` and `demo.days`; `LOOT_DEMO`, `LOOT_DEMO_PACE`, `LOOT_DEMO_SEED` and `LOOT_DEMO_DAYS` are the environment equivalents. The dashboard wears a small **demo** pill next to the live indicator the whole time, so nobody mistakes an invented number for one of yours.

## What it looks like

Ten screens, all of them demo data at 1400×900. Because the demo world comes from a fixed seed, they are reproducible: [`docs/screenshots/capture.mjs`](docs/screenshots/capture.mjs) re-shoots every one of them against `loot serve --demo`.

<table>
<tr>
<td width="50%">
<img src="docs/screenshots/feed.png" alt="The live feed: drops stacked newest first, each with a rarity badge, an amount and a country">
<b>Feed</b>: every drop as it lands, rarest colours loudest. Cards whose event lives somewhere (the GitHub issue, the store page, the Sentry ticket) click through to it. The chest in the top right is yesterday, still shut, with 8 drops in it.
</td>
<td width="50%">
<img src="docs/screenshots/chest.png" alt="The chest cascade: a rare drop revealed on top of the drops already opened">
<b>The cascade</b>: a chest opens one drop at a time, 600 ms apart, quietest first, so the day ends on its best news. (A backlog of chests can be emptied in one go instead; see <a href="#the-daily-chest">the daily chest</a>.)
</td>
</tr>
<tr>
<td width="50%">
<img src="docs/screenshots/vault.png" alt="The vault: revenue, units and refunds over ninety days, with a stacked area chart and breakdowns">
<b>Vault</b>: ninety days of settled revenue in one display currency, stacked by source, with units underneath and the change against the window before it.
</td>
<td width="50%">
<img src="docs/screenshots/quests.png" alt="The quests tab: weekly and monthly goals with progress bars, and mysteries with sparklines">
<b>Quests</b>: goals generated from your own history, and the anomalies Loot could not explain, waiting for you to write down why.
</td>
</tr>
<tr>
<td width="50%">
<img src="docs/screenshots/hearth-trend-audience.png" alt="Hearth metric drill-in: Tidewatch all-time audience stacked by store over time with daily additions underneath">
<b>Hearth trends (audience)</b>: click any product or store in the Hearth sidebar to drill into its curve over 7d, 30d, 90d, YTD, 1Y or all time, stacked by store with daily bars underneath.
</td>
<td width="50%">
<img src="docs/screenshots/hearth-trend-population.png" alt="Hearth metric drill-in: civilization population over time with daily additions underneath and the globe below">
<b>Hearth trends (civilization)</b>: settlements, population, revenue, the fleet, GitHub release downloads, individual countries and total XP all open inline beside the sidebar.
</td>
</tr>
<tr>
<td width="50%">
<img src="docs/screenshots/brand.png" alt="The Brand tab: followers, impressions, watch hours, creator revenue with RPM, daily trend chart, accounts and monetization eligibility">
<b>Brand</b>: personal-brand growth across X, Instagram, Facebook Pages and YouTube — followers, views, watch hours, creator revenue &amp; RPM, and monetization eligibility gates.
</td>
<td width="50%">
<img src="docs/screenshots/brand-youtube.png" alt="YouTube growth and packaging: thumbnail CTR, average view duration, non-subscriber share, traffic sources, discovery vs loyalty and YouTube videos table">
<b>YouTube growth &amp; packaging</b>: thumbnail CTR &amp; impressions, average view duration &amp; retention, traffic sources, discovery vs. loyalty split, and top/gateway subscriber-driving videos.
</td>
</tr>
<tr>
<td width="50%">
<img src="docs/screenshots/ambient.png" alt="Ambient mode: a full-bleed globe on a starfield with an era label and a ticker of arrivals">
<b>Ambient</b>: the Hearth with everything else taken away, for the spare monitor. <kbd>Esc</kbd> leaves.
</td>
<td width="50%">
<img src="docs/screenshots/chest-haul.png" alt="The end of a chest: total XP, the best drop of the day, and the full haul listed underneath">
<b>The haul</b>: what the chest was worth, the best thing in it, and then it settles into the feed tagged 📦.
</td>
</tr>
</table>

## Quickstart

### A release binary

Every tag publishes one static binary per platform: macOS (Apple silicon and Intel), Linux (x86-64 and arm64) and Windows. Each has the dashboard already embedded in it. Nothing else needs installing; there is no runtime and no cgo.

```bash
VERSION=v0.1.0                  # or whatever the latest release says
PLATFORM=darwin_arm64           # darwin_amd64, linux_amd64, linux_arm64
BASE=https://github.com/NickHirras/loot/releases/download/$VERSION

curl -fsSL "$BASE/loot_${VERSION}_${PLATFORM}.tar.gz" | tar -xz
sudo install "loot_${VERSION}_${PLATFORM}/loot" /usr/local/bin/loot

loot serve --demo               # or just `loot serve`
```

Windows gets `loot_<version>_windows_amd64.zip`. Every release also carries a `checksums.txt`:

```bash
curl -fsSLO "$BASE/checksums.txt"
shasum -a 256 -c checksums.txt --ignore-missing
```

### From source

```bash
git clone https://github.com/nickhirras/loot.git
cd loot
make build            # builds the Svelte app, then the binary with it embedded
./bin/loot serve --dev # dashboard on http://localhost:8080
```

`--dev` mounts a dev panel in the UI so you can fire synthetic drops of each rarity and hear what they sound like before any real data arrives.

To configure it properly, copy the example config:

```bash
cp configs/loot.example.yaml loot.yaml
$EDITOR loot.yaml
./bin/loot serve            # reads ./loot.yaml by default
./bin/loot serve --config /etc/loot/loot.yaml
```

### With Docker

The published image is multi-arch (`linux/amd64` and `linux/arm64`, so a Raspberry Pi 4 and a VPS pull the same tag):

```bash
docker run -d --name loot \
  -p 8080:8080 \
  -v "$PWD/data:/data" \
  -e LOOT_REVENUECAT_SECRET=choose-a-long-random-string \
  -e LOOT_FLATHUB_APPS=org.example.YourApp \
  ghcr.io/nickhirras/loot:latest
```

| tag | what it is |
|---|---|
| `latest` | the newest release |
| `1.2.3`, `1.2` | that exact release, and the newest patch of that minor |
| `edge` | the tip of `main`, rebuilt on every push; newer than `latest`, and less careful |

Building it yourself is `docker build -t loot .`, or `make docker`.

The image is a distroless static binary (~14 MB). Mount a volume at `/data` to keep `loot.db` across restarts. Every config field has a `LOOT_*` environment override, so no config file is required.

### Install it as an app

The dashboard is a PWA, so it can live outside the browser. Open it and use your browser's install
control: the ⊕ or "Install" button in Chrome/Edge's address bar, **File → Add to Dock** in Safari on
macOS, or **Share → Add to Home Screen** on iOS and Android. You get a standalone window with the Loot
gem as its icon, no tab bar, and the app's own dark background behind the status bar.

Loot's service worker caches the shell only: HTML, JavaScript, CSS and icons. It never caches
`/api`, `/ws` or `/hooks`, so a number on screen is always a number the server just sent; open the app
with no connection and you get an honest "offline" screen rather than yesterday's revenue. Updates
need no action: each navigation fetches fresh HTML when you're online, so one reload after a deploy
is enough.

Installing over plain HTTP works on `localhost` only. On a real hostname, put Loot behind TLS
(see [Security note](#security-note)) or the browser won't offer to install it. The manifest link
sends credentials (`crossorigin="use-credentials"`) so installing works behind HTTP Basic Auth or an
authenticating reverse proxy; if Android's background WebAPK updates hit a `401`, exempting the
static manifest and icon paths (`/manifest.webmanifest`, `/icon-*.png`, `/apple-touch-icon.png`,
`/favicon*`, `/mask-icon.svg`) in your proxy avoids it.

### Tail it in your terminal

```bash
./bin/loot tail                              # defaults to http://localhost:8080
./bin/loot tail --url https://loot.example.com
```

```
19:55:27 LEGENDARY A legendary drop · synthetic test event [+1000 xp dev BR]
19:55:27 CURSED    Subscriber lost · cancellation · app_indie_1 [+5 xp revenuecat JP]
19:55:28 COMMON    587 installs on Flathub · org.gnome.Calculator [+10 xp flathub]
```

Rare and above ring the terminal bell. Use `--no-bell` if your coworkers object, `--no-color` for logs. Drops that came out of a chest are marked 📦.

### Check your configuration

```bash
./bin/loot check
```

```
✓ flathub      2 app(s)
✗ revenuecat   no secret set: anyone who can reach /hooks/revenuecat can inject drops

1 of 2 sources ready
```

`loot check` builds every configured source, calls its `Check` (Flathub fetches one app's stats, RevenueCat reports whether the webhook is protected) and exits non-zero if anything is wrong. That makes it a usable container healthcheck or post-deploy smoke test.

## Configuring sources

### RevenueCat (webhook, real time)

Set a secret in your config (or `LOOT_REVENUECAT_SECRET`):

```yaml
sources:
  revenuecat:
    enabled: true
    secret: "choose-a-long-random-string"
```

Then in the RevenueCat dashboard go to **Project settings → Integrations → Webhooks** and add:

- **URL**: `https://your-loot-host/hooks/revenuecat`
- **Authorization header**: `Bearer choose-a-long-random-string`

Loot handles `INITIAL_PURCHASE`, `RENEWAL`, `NON_RENEWING_PURCHASE`, `CANCELLATION`, `UNCANCELLATION`, `BILLING_ISSUE`, `EXPIRATION`, `PRODUCT_CHANGE` and `TEST`. Unknown event types are still recorded rather than dropped, so a new RevenueCat event type will not go missing.

Test it without waiting for a real sale:

```bash
curl -X POST http://localhost:8080/hooks/revenuecat \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer choose-a-long-random-string' \
  -d '{
    "api_version": "1.0",
    "event": {
      "id": "evt-test-001",
      "type": "INITIAL_PURCHASE",
      "app_id": "app_indie_1",
      "app_user_id": "user-777",
      "product_id": "pro_annual",
      "period_type": "ANNUAL",
      "price": 29.99,
      "currency": "USD",
      "country_code": "JP",
      "store": "APP_STORE",
      "environment": "PRODUCTION",
      "event_timestamp_ms": 1755500000000,
      "transaction_id": "txn-777"
    }
  }'
```

```json
{"dedupe_key":"rc:evt-test-001","kind":"purchase","ok":true}
```

Send it twice. RevenueCat retries deliveries, so Loot keys every event on `rc:<event.id>`: the second POST still returns `200`, but no second event and no second drop are created. Watch `/api/drops` to confirm.

### Flathub (polling, hourly)

```yaml
sources:
  flathub:
    apps:
      - org.gnome.Calculator
      - org.example.YourApp
    backfill_days: 7
```

Loot polls `https://flathub.org/api/v2/stats/{app_id}` once an hour and, for each app and each **completed** day (today is still accumulating, so it is never emitted; its count would be frozen at a partial value), stores a silent `install` row (`flathub:<app>:<date>`) and mints one chest-bound `installs_day` drop (`flathub:installs_day:<app>:<date>`). That is the same shape as Google Play, so a day's installs land in that day's chest instead of the live feed. Re-polling is free.

`backfill_days` limits what the *first* poll emits. The API returns roughly 180 days of history, and replaying all of it would bury you in drops; the default of 7 gives the feed some history and gives the "best day ever" rule a baseline to beat. Set it to `0` to emit nothing on the first run and only report days from here on. For a one-off bootstrap from a specific date:

```bash
./bin/loot serve --since 2026-01-01
```

The Flathub API also returns `installs_per_country`, but those figures are cumulative and carry no dates, so they cannot be turned into events without double counting. Flathub installs therefore sail with the Hearth's [fleet](#the-capital-and-the-fleet), not with any settlement.

### App Store Connect (polling, hourly)

The App Store source reads Apple's own Sales and Trends reports, so its figures are settled developer proceeds rather than estimates.

**1. Create an API key.** In App Store Connect go to **Users and Access → Integrations → App Store Connect API**, stay on **Team Keys**, and generate a key with the **Sales and Reports** role (older accounts show this role as **Sales**; Finance and Admin also work). Download the `AuthKey_<KEY_ID>.p8` file (Apple lets you download it exactly once) and note the **Key ID** and the **Issuer ID** shown at the top of the same page.

**2. Find your vendor number.** It is on **Payments and Financial Reports**, beside your legal entity name: an eight digit number, usually starting with `8`. It is not your team ID and not your Apple ID.

**3. Point Loot at both.**

```yaml
sources:
  appstore:
    key_id: "2X9R4HXF34"
    issuer_id: "11111111-2222-3333-4444-555555555555"
    private_key_path: "/etc/loot/AuthKey_2X9R4HXF34.p8"
    vendor_number: "80123456"
    apps: []            # optional: only these Apple IDs (the numeric app ids)
    backfill_days: 30
```

The section counts as *configured* only when `key_id`, `issuer_id`, `private_key_path` and `vendor_number` are all set, and Loot checks that the `.p8` exists at startup rather than at the first poll.

Every field also has an environment override (`LOOT_APPSTORE_KEY_ID`, `LOOT_APPSTORE_ISSUER_ID`, `LOOT_APPSTORE_PRIVATE_KEY_PATH`, `LOOT_APPSTORE_VENDOR_NUMBER`, `LOOT_APPSTORE_APPS`, `LOOT_APPSTORE_BACKFILL_DAYS`), so a container needs no config file. Keep the `.p8` mounted read-only; it is a credential for your whole team's sales data.

Then check it before you wait an hour for the first poll:

```bash
./bin/loot check
```

```
✓ appstore     vendor 80123456
```

`check` signs a real ES256 token (no JWT library, just `crypto/ecdsa` and 40 lines) and asks Apple for a real report. A wrong key, issuer or vendor number fails immediately with Apple's own explanation; a day Apple has not published yet counts as a pass, because it proves the credentials were accepted.

**What it reads.** Two daily reports, both keyed on a **Pacific** calendar day:

| report | version | what Loot takes from it |
|---|---|---|
| `SALES` / `SUMMARY` | `1_1` | every unit sold, refunded or downloaded |
| `SUBSCRIPTION` / `SUMMARY` | `1_3` | how many subscriptions were active that day |

Loot polls hourly and walks forward one day at a time, oldest first. Apple publishes a day's report a few hours after that day closes in Pacific time (usually between 05:00 and 08:00 PT), and until then the endpoint answers `404`. That is **not** an error and never lights up `last_error`: the cursor simply stays put and the next poll tries again. Columns are addressed by name rather than by position, so Apple inserting a column (it does) cannot silently shift every value one place to the left.

**What it emits.** One **silent ledger row event** per report row (`sale`, `iap`, `subscription`, `refund` or `download`), carrying that row's country, units and developer proceeds in the row's own proceeds currency. Update rows are counted but never emitted; an update is not a sale. On top of those sits one **`sales_day` summary per app per day**, whose drop goes into that day's chest.

The first poll backfills `backfill_days` (30 by default) of history. Those days land as chests, not as a live-feed flood: one chest per day, oldest first, each opening into its own cascade. Set it lower if you would rather not spend an evening opening chests; `loot serve --since 2026-01-01` overrides it once for a one-off bootstrap.

Because Apple pays euros for the euro zone and yen for Japan, one day usually contains several proceeds currencies. Each row keeps its own currency and the vault converts every one of them into your `display_currency`, so revenue is always right. The single-currency `sales_day` headline reports the day's **dominant** proceeds currency and marks itself `proceeds_mixed`, with the full split in `payload.by_currency`.

Subscription counts arrive as one `subscription_snapshot` event per app per day, which is what the vault's `subscriptions.active` reads. An account with no subscriptions has no such report; after a few 404s Loot stops asking, and looks again a week later in case that changed.

### Google Play (polling, every 6 hours)

Play has no sales API. It writes its reports as files into a private Cloud Storage bucket that belongs to your developer account, and a service account with read access is how anything else gets at them. Setting it up is three steps in two consoles.

**1. Make a service account.** In the [Google Cloud console](https://console.cloud.google.com/iam-admin/serviceaccounts), pick or create any project, create a service account (no project roles are needed, since the grant that matters is the Play one), then open it, go to **Keys → Add key → Create new key → JSON**, and save the file somewhere Loot can read it. That file is a credential: `chmod 600` it and keep it out of your repo.

**2. Grant it access in Play Console.** Go to **Play Console → Users and permissions → Invite new users** and invite the service account's email address (the long `…@….iam.gserviceaccount.com` one from the key file). Under **Account permissions**, tick:

- **View app information and download bulk reports**: the statistics files
- **View financial data, orders, and cancellation survey responses**: the sales files

Play can take up to 24 hours to propagate a new grant to the bucket, so a `403` right after inviting is usually patience rather than a mistake.

**3. Find the bucket id.** **Play Console → Download reports → Statistics**, then **Copy Cloud Storage URI**. It looks like `gs://pubsite_prod_rev_01234567890`. Loot accepts it with or without the `gs://` prefix.

```yaml
sources:
  googleplay:
    service_account_json_path: "/etc/loot/play-reports.json"
    bucket: "pubsite_prod_rev_01234567890"
    packages: []          # optional: only these package names
    backfill_months: 2
```

The section counts as *configured* only when both `service_account_json_path` and `bucket` are set, and Loot checks that the key file exists at startup rather than at the first poll.

Then check it before you wait six hours to find out:

```bash
./bin/loot check
```

```
✓ googleplay   bucket pubsite_prod_rev_01234567890
```

A failure says which of the two things went wrong: a `403` prints the exact Play Console permissions to tick, a `404` prints where the bucket id comes from.

**What Loot reads.** Two report families, both monthly files that Play rewrites in place every day:

| file | becomes |
|---|---|
| `sales/salesreport_YYYYMM.zip` | one **silent ledger row** per order line (`sale`, `iap`, `subscription` or `refund`), plus one `sales_day` chest summary per app per day |
| `stats/installs/installs_<package>_YYYYMM_overview.csv` | silent `install` and `active_devices` counters, plus one `installs_day` chest drop per day |
| `stats/installs/installs_<package>_YYYYMM_country.csv` | silent per-country `install` events, which is what founds **settlements** |

The other statistics dimensions (device, os_version, carrier, language, app_version…) are ignored. Buyer city, state and postal code are columns of the sales report and are deliberately never stored.

> [!IMPORTANT]
> **Estimated sales are gross.** `Charged Amount` is what the customer paid. Play's 15–30% service fee and any withheld tax are still in it, so the vault will read high against your bank statement. Every Play payload carries `"gross": true` and says so. The monthly **earnings** report is the net truth; ingesting it is a later quest.

Because the current month's file is still being rewritten and late rows genuinely arrive, a day only gets its `sales_day` summary once it is older than yesterday in Pacific Time (the timezone Play states financial reports in; statistics are UTC). Rows for an unsettled day are still stored the moment they appear (the vault sums rows, not summaries). They just do not mint a chest yet. If a row for an already-summarized day turns up later, it is stored and the summary is *not* re-emitted, so a day can never be counted twice.

The first poll reads `backfill_months` months (the current one and last, by default) and turns every settled day in them into a chest. That is roughly six weeks of history waiting to be opened, and it gives the "best day ever" rules a baseline to beat. Afterwards each poll re-lists the bucket but only downloads a file whose `md5Hash` has changed, so a quiet day costs two listings and nothing else.

### More sources: Microsoft Store, Snapcraft, GitHub, X, Instagram, Facebook, YouTube, Threads, TikTok, generic webhook

Each has its own guide with setup steps, config (YAML + env), what it emits, and caveats:

| Source | Guide | What it produces |
|---|---|---|
| Microsoft Store (Partner Center analytics, 6h) | [docs/sources/microsoftstore.md](docs/sources/microsoftstore.md) | ledger rows per app/market/day (gross prices, settled after 3 days), `sales_day` chests, subscription snapshots |
| Snapcraft (Snap Store metrics, 6h) | [docs/sources/snapcraft.md](docs/sources/snapcraft.md) | weekly devices per snap, in total and per country (`audience` snapshots: settlements that can shrink), audience milestones |
| GitHub (poll 10 min + `POST /hooks/github`) | [docs/sources/github.md](docs/sources/github.md) | stars, star milestones, forks, issues opened/closed ("a quest appears"), PRs, releases |
| X / Twitter (API v2, 3h) | [docs/sources/x.md](docs/sources/x.md) | daily profile snapshots (followers, following, posts, listed), recent post metrics (impressions, bookmarks, engagements), follower milestones, breakout post drops, `social_day` chests |
| Instagram (Graph API, 3h) | [docs/sources/instagram.md](docs/sources/instagram.md) | daily profile snapshots (followers, following, posts), recent post & Reel insights (views, saves, shares, likes, comments), follower milestones, breakout post drops, `social_day` chests |
| Facebook Pages (Graph API, 3h) | [docs/sources/facebook.md](docs/sources/facebook.md) | daily Page follower snapshots, recent post performance (`post_media_view`, reactions, comments, shares), follower milestones, breakout post drops, `social_day` chests |
| YouTube (Data API v3 + Analytics API v2 + optional Reporting API, 3h) | [docs/sources/youtube.md](docs/sources/youtube.md) | daily channel growth (subscribers, views, watch hours), retention (AVD &amp; avg % viewed), traffic sources, discovery vs. loyalty (`subscribedStatus`), YPP eligibility (500/1k subs, 4k watch hours/365d, 10M Shorts views/90d), per-video sub conversion &amp; Gateway videos, optional thumbnail impressions &amp; CTR (`channel_reach_basic_a1`), settled YPP revenue (`ad_revenue` into Vault, Hearth &amp; Brand), `social_day` chests |
| Threads (Graph API, 3h) | [docs/sources/threads.md](docs/sources/threads.md) | daily follower snapshots (`threads_insights`), recent post insights (views, likes, replies, reposts, quotes, shares), follower milestones, breakout post drops, `social_day` chests |
| TikTok (Display API v2, 3h) | [docs/sources/tiktok.md](docs/sources/tiktok.md) | daily profile snapshots (followers, following, videos), recent video metrics (views, likes, comments, shares), automatic OAuth2 refresh-token rotation, follower milestones, breakout drops, `social_day` chests |
| Generic webhook (`POST /hooks/webhook`) | [docs/sources/webhook.md](docs/sources/webhook.md) | anything: name your kind, rarity, title; batch posts; optional ledger amounts |
| Play Vitals (Developer Reporting API, 6h) | [docs/sources/crashes.md](docs/sources/crashes.md) | daily crashes/ANRs per version (reuses the Play service account); feeds boss fights |
| Sentry (`POST /hooks/sentry`) | [docs/sources/crashes.md](docs/sources/crashes.md) | issue created/regressed → crashes; resolved → slays the boss |
| Crash webhook (`POST /hooks/crash`) | [docs/sources/crashes.md](docs/sources/crashes.md) | any crash reporter; includes a Firebase Cloud Function relaying Crashlytics velocity alerts |

`loot check` validates all of them.

## Apps and the scope filter

Every store names your app differently: App Store Connect by title, RevenueCat by app id, Google Play by package name. An `apps:` block in your config maps them onto one **product** so the whole dashboard can be scoped to it:

```yaml
apps:
  - name: Nistis
    match:
      appstore: ["Nistis: Fasting Timer"]
      revenuecat: ["app5525946104"]
      googleplay: ["com.example.nistis"]
```

The header's **All apps ▾** selector (and `?app=<product>` on every read endpoint) narrows the feed, Vault, Hearth, quests, mysteries, Codex records and bosses to one product. Money, units, installs and settlements are strictly per product; Loot's realm-wide news (achievements, global quests) still shows in every scope; XP/level/era, trophies and the daily chest stay global. `loot apps` lists what each source has called your apps and what is still unmapped; `loot apps remap` reapplies a changed mapping to history. See [docs/apps.md](docs/apps.md).

## The daily chest

A ledger source does not report a sale when it happens; it reports yesterday, all at once, as hundreds of rows. Loot handles that with two kinds of event:

- **silent row events**: stored, counted in the vault and in stats, but they produce no drop at all. This is where the money lives.
- **one summary event per app per day** (`kind: sales_day`), whose drop is filed into that day's **chest** instead of being published.

A chest is opened from the dashboard, by `loot chest open`, or by itself once its day is `chest.auto_open_after_hours` old (36 by default, measured from midnight UTC of the chest's own day, so yesterday's chest springs open around noon). Opening it cascades the drops onto the websocket 600 ms apart, ordered cursed → common → … → legendary, so the reveal builds instead of dumping.

```bash
./bin/loot chest                      # what is waiting
./bin/loot chest open                 # open the oldest chest
./bin/loot chest open 2026-08-17      # open a specific day
./bin/loot chest open --all           # open every chest waiting, oldest first
```

```
📦 2026-08-17  4 drops  +1265 xp  1 common, 1 rare, 1 legendary, 1 cursed
📦 opened 2026-08-17 — 4 drops
   CURSED    A cursed drop · synthetic test event [+5 xp dev]
   COMMON    412 sales · 1,204.55 USD · com.example.app [+10 xp appstore]
   RARE      New settlement: 🇧🇷 BR · first customer via appstore [+250 xp loot]
   LEGENDARY Best day ever on appstore [+1000 xp appstore]
   total +1265 xp
```

In the dashboard a chest icon appears in the header with the number of drops waiting. Clicking it opens the chest overlay: the chests by date with their counts, XP and rarity dots, and an **Open** button per chest (or one for the oldest). The lid swings open, the drops cascade in one at a time as they arrive over the websocket (each with its rarity sound) and settle into a growing haul, ending on the total XP and the best drop. The haul then sits in the feed, tagged 📦.

**Opening all of them.** Come back from a holiday, or wire up a source that backfills a month, and there are thirty chests waiting. At 600 ms a drop, that is a quarter of an hour of clicking. With two or more waiting the overlay offers a second button, **Open all · N chests**, and `POST /api/chest/open` takes `{"all": true}` (as does `loot chest open --all`). Every chest is claimed atomically on its own, oldest day first, drops still ordered cursed → common → … → legendary inside each one; the reply is one flat haul in that order, with `opened_dates` naming each day and `opened` still the oldest for anything that only reads one date. A bulk open is a *fill* rather than a cascade, and deliberately so: the bus gets the whole haul roughly 60 ms a drop, squeezed tighter if that would run past four seconds, followed by one chest update. Thirty seconds of bells in `loot tail` is exactly the tedium the button exists to remove. The dashboard fills a compact grid in about six seconds however many drops there are, plays a sound only for rare and above, and ends on a combined haul screen: total XP, the six rarity counters, the best drop, and any settlements and trophies listed by name, because those are the ones worth reading. Opening one chest is untouched: that ritual is the point, and it stays a ritual.

Everything an unopened chest holds is invisible until it is opened: `GET /api/drops` excludes it, `GET /api/stats` does not count its XP, and the vault does not count its drops. Set `chest.enabled: false` to publish everything the moment it is ingested.

## Currency

Every event keeps the amount and currency its source reported. Loot stores a converted copy alongside it (`amount_base`) in `display_currency`, and it is that copy the vault sums.

```yaml
display_currency: "USD"
fx:
  enabled: true
```

Rates are the ECB daily reference rates, fetched from [frankfurter.app](https://frankfurter.app) (no API key) every 12 hours and cached in the database. A snapshot of ~30 currencies is embedded in the binary, so conversion works offline, on the first run, and with `fx.enabled: false`. A currency with no known rate leaves `amount_base` at 0 and logs once; it is never silently guessed at.

```bash
./bin/loot fx rates       # which rates would be used, and how old they are
./bin/loot fx recompute    # re-convert every stored amount (stop the server first)
```

### Language

The dashboard picks a language for itself, and `language` says whether you get a say:

```yaml
language: "auto"   # or a BCP-47 tag: "de", "pt-BR", "zh-Hans"
```

`auto` (the default, and what an empty value means) lets each reader's browser decide, negotiated against the languages Loot ships: `en`, `de`, `es`, `fr`, `it`, `pt-BR`, `ja`, `ko`, `zh-Hans`, `ru`, `nl`. A tag names one of those instead, for everybody who opens this Loot. Either way `?lang=xx` on the URL wins (`http://localhost:8080/?lang=de`) and is remembered in that browser afterwards, which makes it the quick way to check a translation or to read your own dashboard in a different language from the household's.

Numbers, currencies and dates follow the chosen language too, through `Intl`, so the same revenue figure reads `$1,234.00` or `1.234,00 $` without a second setting.

**Drop titles follow too.** A drop's headline ("New annual subscriber", "Best day ever on the App Store") is written by a rarity rule at ingest and stored as text, so it is re-rendered per reader rather than translated: each drop records which rule wrote it, and Loot re-runs that rule's translation of itself against the original event on the way out. That applies to the feed, the chest, the globe's arrivals ticker and the live websocket alike.

Three things follow from that, all of them deliberate:

- **Your own words are never translated.** If you point `rules_path` at a rules file of your own and rewrite a title, that title is what every reader sees, in every language. A rule you did not touch still translates, because Loot compares the template text against the defaults rather than trusting the rule's name.
- **History stays as it was written.** Drops minted before this version did not record their rule, so there is nothing to re-render them from; they keep the language they were written in forever. New drops from the same rules do translate.
- **A fixed `language` is written, not just displayed.** With `language: "de"` the drops themselves are stored in German, so `loot tail` and anything reading the websocket say what the dashboard says.

Anything untranslated falls back to English, key by key, so a language that is thin is thin rather than broken and a half-filled catalog never shows a blank label.

### Translations

**English is the only language anybody writes.** There are exactly two hand-maintained files:

| hand-maintained file | what it holds |
|---|---|
| `web/messages/en.json` | every string in the dashboard |
| `internal/rules/default.yaml` | the drop headlines, as Go templates |

Every other language is generated from those two by Claude, through [`tools/translate`](tools/translate/README.md) and the `Translate` workflow. When English changes on `main`, the workflow retranslates **only the keys whose English actually moved**, validates each one, and opens a pull request titled `i18n: update generated translations` with a table of what it did. No key is ever paid for twice, and a run that changes nothing opens no pull request.

```bash
make translate-plan     # what a run would do, without calling the API
make translate          # do it (needs ANTHROPIC_API_KEY)
```

**To fix a wrong translation, just fix it.** Edit the string in `web/messages/de.json`, or the entry in `internal/rules/locales/default.de.yaml`, and commit. Your version stays exactly as you wrote it until the *English* it translates changes. The tool compares a hash of the English source recorded in `i18n.lock.json`, and never looks at the translation itself. To fix a word everywhere rather than one string, pin it in `tools/translate/glossary.yaml`: Loot's own vocabulary lives there (drop, chest, vault, hearth, codex, settlement, quest, mystery, boss, era, the rarity names, XP, level, streak, record), each with a slot per language that ships empty and is honoured once filled.

**To add a language**, add its BCP-47 tag to `web/project.inlang/settings.json` (that list is the single source of truth for both catalogs) and run the `Translate` workflow from the Actions tab with **Run workflow**. It takes an optional `languages` box, so you can translate just the new one, and a `force` checkbox that retranslates everything from scratch.

One repository secret:

- **`ANTHROPIC_API_KEY`**: required. Nothing translates without it.

No token beyond the default `GITHUB_TOKEN` is needed. A pull request opened with it does not trigger workflows on its own, so the Translate workflow dispatches CI on the branch itself; the checks attach to the commit and show up on the PR as usual.

**CI validates the translations on every pull request** with `go -C tools/translate run . -check`, which never calls the API. It fails on a dropped or invented `{placeholder}`, a rewritten `{{…}}` expression, a plural message whose arms are not the categories its language actually uses (Russian needs four, Japanese one), a translation more than four times the length of its English, or an overlay naming a rule that does not exist.

**Cost.** The workflow uses Claude Sonnet (`claude-sonnet-5`); the `model` input on a manual run, or `LOOT_TRANSLATE_MODEL` locally, switches to Opus for a one-off pass where quality is the point. A full first run (about 554 messages and 96 rule templates into ten languages) is a couple of dollars, once. After that a run costs whatever the day's English edits cost, which is usually cents: the system prompt and glossary are one cached prefix shared by every batch, and untouched keys are never sent at all.

## The vault

The dashboard's **Vault** tab draws this: a range picker (7d/30d/90d/365d, remembered), stat tiles with a change against the preceding window, revenue per day as an area chart stacked by source with units underneath, and breakdowns by source, app and country. `GET /api/vault/summary?range=7d|30d|90d|365d` is the money view behind it. Its cardinal rule is that **only ledger rows count as revenue**:

- RevenueCat amounts are pre-tax, pre-store-cut estimates. They are reported separately, as `realtime`, and never added to revenue.
- `sales_day` summaries are a rollup of the rows beside them, so they are excluded too. Otherwise every ledger day would count twice.
- A refund is a ledger row whose kind is `refund` or whose quantity is negative, stored with a negative amount. Revenue nets out; `units` and `refunds` are reported as two positive counts, so a day with 10 sales and 2 refunds reads as "10 / 2", not "8".

```jsonc
{
  "display_currency": "USD",
  "range": { "from": "2026-07-21", "to": "2026-08-19", "days": 30 },
  "totals":      { "revenue_base": 4192.4, "units": 731, "refunds": 9,
                   "drops": 214, "events": 5120, "countries": 37 },
  "prev_totals": { /* the same shape, for the preceding 30 days */ },
  "series":    [ { "day": "2026-07-21", "revenue_base": 132.4, "units": 22,
                   "by_source": { "appstore": 110.0, "googleplay": 22.4 } } ],
  "by_source": [ { "source": "appstore", "revenue_base": 3100.0, "units": 540, "share": 0.7394 } ],
  "by_app":    [ { "app": "com.example.app", "revenue_base": 4192.4, "units": 731, "share": 1 } ],
  "by_country":[ { "country": "US", "revenue_base": 2100.0, "units": 380, "share": 0.5009 } ],
  "subscriptions": { "active": 412, "as_of": "2026-08-18" },
  "realtime":      { "revenuecat_purchases_today": 6, "revenuecat_amount_base_today": 178.94 }
}
```

`series` is zero-filled, one point per day, so a chart never has holes. `by_country` lists the top 25 and folds the tail into a row called `other`. `subscriptions` sums the newest `subscription_snapshot` event of each (source, app), and is `null` when no source has ever reported one.

## The Hearth

The **Hearth** tab is the map of what you have built: a slowly turning globe where every country you have ever sold in has a settlement, lit up like a city seen from orbit. The night side of the planet is real (the terminator is computed from the sun's actual position), and settlements on the dark side glow brighter, because that is when city lights show. Drag to turn the world, scroll to zoom, double click to go home, hover a city for its numbers.

When a drop lands, it *arrives*: an arc leaves its country and flies to your capital in its rarity's colour, bursting on impact while the origin pulses. A country's first ever customer founds a settlement, with an expanding ring and a label. A cancellation does not fly anywhere. It flashes red where it happened, and stays there.

### Population

A settlement's size is its **population**, and where the number comes from depends on what the store is willing to say.

**A store that reports who is still there** is read as exactly that. Snapcraft publishes how many distinct devices it saw in the last week, per country, and Google Play publishes its active device installs. Loot stores each day's reading as a silent `audience` snapshot and the population is **the newest one**: nothing is added up, and a settlement shrinks when its people leave. Everything else that source reports about arrivals (installs, downloads, sales units) is ignored for the population, because those are the same people.

**A store that only reports who came** is counted by arrivals, which can only grow:

| counted as one person | where it comes from |
|---|---|
| each unit on a ledger row of kind `sale`, `iap`, `subscription` or `download` | App Store and Microsoft Store financial reports |
| each `install` | Flathub, or Google Play before its first audience snapshot |
| each RevenueCat `purchase` | the RevenueCat webhook |

Only positive quantities count there, so a refund nets out of revenue but does not evict anybody. Deliberately excluded are the `sales_day` and `installs_day` rollups (they are a summary of the rows beside them), cancellations and expirations (bad news does not add people), and Loot's own synthetic `settlement` event. Revenue per country follows the vault's rule exactly: ledger rows only, signed, `sales_day` excluded.

### Audience

The **Audience** card beside the globe is the same data without the metaphor: one line per app per store, each labelled with what it actually counts.

| label | what it is |
|---|---|
| *devices this week* | Snapcraft's weekly installed base: distinct devices seen in the trailing seven days |
| *active devices* | Google Play's active device installs |
| *all-time* | a store with no current figure, so every arrival it has reported; listed, but never added to the app's total |

The number beside the app's name is the sum of the first two kinds only. These are devices, not people, and each store defines "active" its own way, so treat the total as a size rather than a census. When an app's audience on a store first reaches a rung of the ladder in [`internal/core/audience.go`](internal/core/audience.go) (5, 10, 25, 50, 75, 100, 150, 200…), Loot mints one `audience_milestone` drop into that day's chest.

The **Downloads** card counts release files fetched from GitHub (`.deb`, `.rpm`, Flatpak bundles, AppImages, archives), from the counters GitHub keeps per file. Downloads are not people: a mirror is a download, and so is every update fetched by hand. They are never added to an audience. `GET /api/hearth` returns both as `audience`, one entry per product.

### Metric trends

Click any card or row in the Hearth sidebar (an app or individual store in **Audience**, **Settlements**, **Population** or **Revenue** in **Civilization**, a vessel in **The fleet**, a product or package format in **Downloads**, any country in **Settlements**, or the **Era / XP** card) to open its trend chart beside the sidebar over `7d`, `30d`, `90d`, `YTD`, `1Y` or `All` time.

Every chart follows the same counting rules as the Hearth itself, so the right edge agrees with the card that opened it:

- **Installed-base stores** (Snapcraft weekly devices, Google Play active devices) plot as levels that can move up or down, with diverging green/red daily change bars underneath. Days before a store's first snapshot or past its latest published day stay blank rather than faking zeros.
- **Arrival-based stores, downloads, revenue and XP** plot as running cumulative totals with daily additions underneath. Multi-store products and multi-format GitHub downloads stack by series, and clicking a legend entry drills straight into that single store or format.

`GET /api/hearth/trend?metric=<metric>&range=7d|30d|90d|ytd|1y|all` serves the series (`metric` is one of `audience`, `population`, `settlements`, `revenue`, `fleet`, `downloads`, `country`, `xp`, plus `product`, `source`, `format` or `country` as needed, and honours `?app=` scope).

### Tiers

A settlement's tier is **relative to your biggest country**, not an absolute headcount, so the map looks the same whether you have 300 customers or three million, and growth shows up as a changing skyline instead of everything maxing out at once.

| tier | share of the largest settlement |
|---|---|
| **metropolis** | ≥ 50% |
| **city** | ≥ 15% |
| **town** | ≥ 5% |
| **village** | ≥ 1% |
| **hamlet** | ≥ 0.2% |
| **outpost** | anything else; one customer is still a place on the map |

### Eras

The whole account sits on an era ladder, unlocked by total XP. Each rung costs roughly four times the last, so an era is a milestone rather than a weekly event.

| era | XP | era | XP |
|---|---|---|---|
| Camp | 0 | Kingdom | 75,000 |
| Village | 1,000 | Empire | 250,000 |
| Town | 5,000 | Dynasty | 1,000,000 |
| City | 20,000 | | |

Both tables live in [`internal/core/hearth.go`](internal/core/hearth.go), which is the only place to tune them.

### The capital, and the fleet

Every arc flies to your **capital**. By default that is your biggest settlement, which needs no configuring; set `home_country` if you would rather it were where *you* are:

```yaml
home_country: "NZ"   # ISO 3166-1 alpha-2, or "" for the biggest settlement
```

`LOOT_HOME_COUNTRY` overrides it. A country you have never sold in is still a valid capital: it is where you are, not where your customers are.

Events with no country at all are counted apart, as **the fleet**. Flathub reports how many people installed but never says from where, every store's per-country file lags its overview file by a poll or two, and Snapcraft files the devices it cannot locate under a series that is not a country at all. Those people should not be invented into a country or silently dropped, so each source that has them gets a ship, anchored in open ocean, sized on the same tier ladder as a settlement: *The Flathub Freighter*, *Snapcraft Platform Nine* (a rig, off Ubuntu's homeland), *The Cupertino Clipper*, *The Play Trawler*.

Be clear about what the ships are: **a visualization, not a location**. These people have no position at all. The anchorage says only which source could not place them. A vessel is never a country: it does not count toward your settlements, your continents, the Cartographer and Settler trophies, or any quest that counts countries, and it is drawn cold and hull-shaped precisely so it cannot be mistaken for a city. `GET /api/hearth` returns them as `fleet`, one entry per source, with the scalar `unknown` bucket kept beside it as their sum. The tables live in [`web/src/lib/sea.ts`](web/src/lib/sea.ts).

### Ambient mode

<http://localhost:8080/#/ambient> (or the **⤢ Ambient** button, or `#/hearth?ambient=1`) is the Hearth with everything else taken away: full-bleed globe on a starfield, the era and its progress in one corner, a ticker of recent arrivals along the bottom, and a cursor that gets out of the way after three seconds. <kbd>Esc</kbd> leaves. It is meant to be left running on a spare monitor or an iPad all day, so the globe idles at 30fps, pauses its own rotation for five seconds after you touch it, and honours `prefers-reduced-motion` by not spinning at all.

`GET /api/hearth` is the aggregate behind all of it: settlements, the fleet, capital, era, tier ladder and the last 30 country-bearing drops. It is cached for five seconds server-side; the page refetches once a minute and merges live websocket drops in between, so a new country appears the instant its first customer does.

## Brand

If you are building a personal brand or creator channels alongside your apps, the **Brand** tab (`#/brand`) tracks social growth and creator monetization without mixing followers into your app install counts or Hearth settlements. Like **Road**, the tab stays hidden until a social source has reported data.

- **Shared social model**: **X** ([docs/sources/x.md](docs/sources/x.md)), **Instagram** ([docs/sources/instagram.md](docs/sources/instagram.md)), **Facebook Pages** ([docs/sources/facebook.md](docs/sources/facebook.md)), and **YouTube** ([docs/sources/youtube.md](docs/sources/youtube.md)) emit normalized snapshots (`social_profile`, `social_post`, `social_reach`) and gamified drops (`followers_milestone`, `post_breakout`, `social_day` chests), supporting multiple accounts and per-account tokens.
- **Growth & monetization**: followers/subscribers and period net gain, views/impressions, watch hours, engagement rate, creator revenue & RPM, clickable top/breakout posts, and platform monetization eligibility progress bars (X Creator Revenue Sharing, Instagram Gifts/Subscriptions, Facebook Stars/Subscriptions, and YouTube Partner Program Fan Funding + Ad Revenue 500/1k subs, 4,000 watch hours/365d, and 10M Shorts views/90d).
- **YouTube growth & packaging**: for OAuth-connected YouTube channels (run `loot auth youtube` once per Google/Brand Account), Loot surfaces **Average View Duration & Retention %**, **Traffic Sources** (Browse, Suggested, Search, Shorts, External), **Discovery vs. Loyalty** (`subscribedStatus` non-subscribers vs. subscribers), **Thumbnail Impressions & CTR** (via the optional YouTube Reporting API `channel_reach_basic_a1` job), and a dedicated **YouTube videos** table flagging top subscriber-converting **Gateway** videos. Settled YPP revenue also emits silent `ad_revenue` ledger rows so it flows into **Vault** and **Hearth** revenue automatically without inflating app unit counts.
- **Scoped cleanly**: map your social handles and YouTube channels to a product in `apps:` (e.g. `Personal Brand`) to isolate brand drops, revenue, and metrics in the header selector, or leave it on **All apps** to see your whole indie empire together.

## Quests & mysteries

The **Quests** tab gives you goals worth chasing and puzzles worth poking at (see [docs/quests.md](docs/quests.md) for the full design and API).

- **Quests** are generated from your own history each week and month (after the sources' first poll, and only for metrics with at least a week of data) ("Beat last week's revenue · $1,240", "Settle 2 new countries this month", "Earn 10,900 XP this week"), plus custom ones you create. Completing one mints a rare (weekly) or epic (monthly) drop. An unmet quest quietly ends as "ended · 62%", never red, never a broken streak.
- **Mysteries** are anomalies Loot noticed in your data and turned into open questions: "Google Play installs tripled on Fri Aug 14. Why?", refund spikes, a cluster of new countries, or a source that has gone quiet (usually broken credentials; Loot allows for each store's normal reporting lag, asks once, and dismisses the question itself when data resumes). Each card has a 28-day sparkline; write a one-line explanation and **Solve** it for a drop, or dismiss it. Solved mysteries become a notebook of your own explanations.

## Boss fights

Crashes are the least fun data you have, so Loot makes them a fight you can win. See [docs/bosses.md](docs/bosses.md). When a day's crashes spike past 3× your baseline (or a Crashlytics velocity alert relays in), a named boss appears (*Torbrak the Off-By-One Gargoyle*, *The Segfault Hydra of v2.3.1*) as a cursed drop, with HP equal to that day's crashes. Every completed day the HP tracks the crash count for that version/issue, so it drains as your fix rolls out (and enrages if it gets worse). Two quiet days, a Sentry "resolved", or **Mark slain** ends it with an epic drop, legendary if it was big or lasted a week. A boss that just goes silent fades quietly; nothing is ever framed as your failure. Bosses live at the top of the **Quests** tab with a red badge while one is alive.

## Codex & season recap

The **Codex** tab is the permanent record; see [docs/codex.md](docs/codex.md).

- **Trophy wall**: 49 achievements in bronze/silver/gold/legendary tiers (first sale, Settler I–IV, Cartographer for a settlement on every inhabited continent, lifetime revenue and install milestones, Steady 7/30 earning days, quests and mysteries, GitHub stars, era achievements…). Each unlock is a drop with a sound. On an existing database the first pass dates every trophy to the day you actually earned it and files the drops into today's chest instead of blasting them live.
- **Records & totals**: best revenue/units/install day (overall and per source), longest run of earning days, biggest drop, lifetime totals.
- **Season recap**: a poster-shaped summary of any month (or the year so far), listing revenue with a neutral delta, best day, new countries, top app/country/source, drops by rarity, achievements unlocked, and highlights in plain words. **Copy summary** puts a text version on your clipboard.

## Rarity rules

Classification is a small ordered YAML rule list. The defaults are embedded in the binary ([`internal/rules/default.yaml`](internal/rules/default.yaml)); point `rules_path` at your own file to override them.

```yaml
rules:
  - name: revenuecat-annual
    match:
      source: revenuecat
      kinds: [purchase]
      payload_match:
        event.period_type: ANNUAL
    then:
      rarity: rare
      title: "New annual subscriber"
      subtitle: "{{.AmountFmt}} · {{.App}}"
      xp: 150

  # Floor rules do not terminate matching; they only ever RAISE rarity.
  - name: weekend-bonus
    floor: true
    match:
      min_amount: 500
    then:
      rarity: epic
      title: "A big one"

fallback:
  rarity: common
  title: "{{.Source}} · {{.Kind}}"
```

The first non-floor rule that matches wins. Then every matching floor rule may raise the rarity, which is how "anything over $500 is *at least* epic" works without repeating the condition in every rule. Because `cursed` outranks `legendary`, a floor rule can never relabel a cancellation as a celebration.

The first sale from a country Loot has never seen does not use a floor rule. The pipeline synthesizes a second event for it (`{source: loot, kind: settlement}`, carrying the country and `payload.via`), so the settlement gets its own **rare** drop and the event that revealed it keeps its own headline. Silent ledger rows found settlements too: the country is the news, not the row.

**Match fields**: `source`/`sources`, `kind`/`kinds`, `app`, `min_amount`, `max_amount`, `min_quantity`, `is_ledger`, `has_country`, `country_first`, `record_high`, `payload_match` (dotted JSON paths into the raw source payload).

`country_first` and `record_high` are answered by the database: the first is true when no earlier event carries that country, the second when the event's quantity beats every previous event for the same source, app and kind.

**Template fields** for `title` and `subtitle`: `.Source .Kind .App .Day .Country .Flag .Amount .AmountFmt .AmountBase .AmountBaseFmt .Currency .Quantity .QuantityFmt .Payload`, plus `.BaseTitle` in floor rules. `.AmountBaseFmt` is the amount in your display currency.

**Translations** live beside the defaults, in [`internal/rules/locales/`](internal/rules/locales/), one `default.<lang>.yaml` per language. An overlay carries nothing but titles and subtitles, keyed by rule name. Rarity, XP and matching are decisions rather than words, and stay in `default.yaml` alone:

```yaml
rules:
  - name: revenuecat-annual
    then:
      title: "Neues Jahresabo"
      subtitle: "{{.AmountFmt}}{{if .App}} · {{.App}}{{end}}"
```

Every `{{…}}` expression is the English one; reordering them around the sentence is the point, changing what they say is not. An overlay entry applies only while the rule it names still has `default.yaml`'s own wording, which is what keeps a customised rules file in its author's words. See the **Language** section above.

## Development

```bash
make dev      # Go server on :8080 + Vite dev server on :5173 (proxies /api, /ws, /hooks)
make test     # go test ./...
make check    # go vet + gofmt + svelte-check
make build    # frontend, then binary with the SPA embedded
make dist     # cross-compile every release archive into dist/
make help     # everything else
```

Prefer two terminals? `go run ./cmd/loot serve --config configs/loot.example.yaml --dev` in one, `cd web && npm run dev` in the other, then open <http://localhost:5173>.

The dashboard synthesizes all of its sounds with the Web Audio API. No audio files ship with Loot. Browsers block audio until a user gesture, so the UI shows a "click to enable drop sounds" banner until you do. Press <kbd>m</kbd> to mute; the setting persists in `localStorage`.

### CI and releases

Two workflows, and nothing to run by hand:

| workflow | when | what it does |
|---|---|---|
| [`ci.yml`](.github/workflows/ci.yml) | every push to `main`, every PR | `svelte-check`, `vite build`, `gofmt -l`, `go vet`, `go test`, then a `docker build` that pushes nowhere, purely so the Dockerfile cannot drift away from the tree |
| [`release.yml`](.github/workflows/release.yml) | push to `main` | builds `linux/amd64` + `linux/arm64` and pushes `ghcr.io/nickhirras/loot:edge` |
| | push of a `v*` tag | the same image as `latest`, `<semver>` and `<major.minor>`, plus the five release archives and their checksums, attached to a GitHub Release |

Cutting a release is one command:

```bash
git tag v0.1.0 && git push origin v0.1.0
```

To see exactly what the tag will produce, build it locally first (same cross-compile, same archive layout, published nowhere):

```bash
make dist                 # dist/loot_<version>_<os>_<arch>.tar.gz|.zip + checksums.txt
make dist VERSION=v0.1.0  # with the version string the tag would stamp in
```

> [!NOTE]
> **One manual step, once.** A package GHCR creates from a workflow starts out private, and `GITHUB_TOKEN` cannot change that. There is no API for it. After the first successful push, go to the [package page](https://github.com/NickHirras/loot/pkgs/container/loot) → **Package settings** → **Danger Zone** → **Change visibility** → **Public**, and while you are there, **Manage Actions access** → add the `loot` repository with **Write** so later runs keep the permission. Until that is done, `docker pull ghcr.io/nickhirras/loot:edge` asks strangers for a login.

## Architecture

```
                    ┌──────────────┐
  RevenueCat ──POST─▶ /hooks/{src} │
                    └──────┬───────┘
                           │ emit(Event)
  Flathub ◀──poll── scheduler──────┤
                                   ▼
                            ┌─────────────┐
                            │  pipeline   │
                            └──────┬──────┘
              dedupe on dedupe_key │  (duplicate ⇒ stop here, no drop)
                                   ▼
                            store.InsertEvent
                                   ▼
                            rules.Classify ──▶ rarity, title, XP
                                   ▼
                            store.InsertDrop
                                   ▼
                              bus.Publish
                             ╱           ╲
                       /ws (browsers)   loot tail
```

| package | responsibility |
|---|---|
| `internal/core` | `Event`, `Drop`, `Rarity`, the `Source` interface, ULID generation |
| `internal/store` | SQLite via `modernc.org/sqlite` (pure Go, no cgo); migrations, dedupe, queries |
| `internal/rules` | YAML rarity engine with embedded defaults |
| `internal/fx` | currency conversion: ECB rates, SQLite cache, embedded fallback snapshot |
| `internal/sources/*` | one package per integration |
| `internal/pipeline` | ingest path and the polling scheduler |
| `internal/bus` | in-process pub/sub, non-blocking so a slow browser cannot stall ingest |
| `internal/server` | JSON API, websocket hub, embedded SPA with history fallback |
| `web` | Svelte 5 + Vite + TypeScript, embedded via `go:embed` |

Adding a source means implementing `core.Source` (and optionally `core.WebhookHandler`) and registering it in `cmd/loot/serve.go`. Everything downstream (dedupe, rarity, feed, sounds, tail) comes for free.

### CLI, API & AI agents (MCP)

Every metric and report in Loot can be pulled programmatically — by scripts, cron jobs, or AI agents — without scraping the web UI. See [docs/api.md](docs/api.md) for the complete integration guide.

- **CLI reports (`loot report`):** pull a combined executive overview or any individual view (`vault`, `hearth`, `trend`, `reviews`, `funnel`, `recap`, `codex`, `stats`, `drops`, `quests`, `mysteries`, `bosses`, `sources`, `apps`) in plain text or `--json`:

```bash
export LOOT_URL=https://loot.example.com
export LOOT_API_TOKEN=your-read-only-token   # optional; also supports LOOT_API_HEADERS

loot report                                  # combined overview: revenue, audience, ratings, funnel, alerts
loot report --app Nistis --range 30d --json  # single-app JSON snapshot
loot report vault --range 90d --json         # revenue, units, breakdowns, scorecards
loot report reviews --stars low --json       # 1-2★ reviews across stores
loot report trend --metric audience --product Nistis --range 30d --json
```

- **Built-in MCP server (`loot mcp`):** the same `loot` binary runs a zero-dependency Model Context Protocol stdio server (**read-only by default**; pass `--allow-writes` to also enable action tools) exposing 16 metric/report tools (`loot_report`, `loot_vault`, `loot_hearth`, `loot_trend`, `loot_reviews`, `loot_funnel`, `loot_recap`, `loot_codex`, `loot_drops`, `loot_stats`, `loot_quests`, `loot_mysteries`, `loot_bosses`, `loot_sources`, `loot_apps`, `loot_chests`) to Claude Code, Codex, Cursor, Claude Desktop, or any MCP client:

```json
{
  "mcpServers": {
    "loot": {
      "command": "/usr/local/bin/loot",
      "args": ["mcp"],
      "env": {
        "LOOT_URL": "https://loot.example.com",
        "LOOT_API_TOKEN": "your-read-only-token"
      }
    }
  }
}
```

- **Scoped API tokens:** configure `api.read_tokens` / `api.write_tokens` (or `*_path` / `LOOT_API_READ_TOKENS` / `LOOT_API_WRITE_TOKENS`) to protect `/api/*` and `/ws` with `Authorization: Bearer <token>` or `X-API-Key: <token>`. Read-only tokens allow `GET`/`HEAD` and `/ws` and reject writes with `403`.

### HTTP API

Every read endpoint accepts `?app=<product>` to scope results to one app. See [docs/api.md](docs/api.md) for all query parameters, write endpoints and `curl` examples.

| endpoint | purpose |
|---|---|
| `GET /api/report?range=30d` | combined executive report: stats, vault revenue & scorecards, audience, ratings/reviews, funnel, open alerts, source health |
| `GET /api/vault/summary?range=30d` | revenue, units, refunds, daily series, breakdowns, active subscriptions and per-app scorecards |
| `GET /api/hearth` | settlements with population and tier, audience per product & store, GitHub downloads, fleet, capital, era, recent arrivals |
| `GET /api/hearth/trend?metric=population&range=30d` | daily time series for one Hearth metric (`audience`, `population`, `settlements`, `revenue`, `fleet`, `downloads`, `country`, `xp`) over `7d`, `30d`, `90d`, `ytd`, `1y` or `all` |
| `GET /api/reviews?range=90d` | rating averages, per-app/store breakdown, star distribution, daily rating trend and written reviews (`source`, `stars=1..5\|low`, `limit`) |
| `GET /api/funnel?days=14` | acquisition funnel: ad spend, impressions, clicks, conversions, installs, revenue, `as_of` lag and automated notes |
| `GET /api/social?days=30` | personal brand report: profile standings, daily follower/impression/watch-hour/revenue curves, top/breakout posts, monetization eligibility gates, and YouTube growth insights (retention, traffic sources, audience split, thumbnail CTR, gateway videos) |
| `GET /api/recap?month=YYYY-MM` | monthly or yearly (`?season=YYYY`) recap with period deltas and highlights |
| `GET /api/codex` | achievements, lifetime totals and all-time records |
| `GET /api/stats` | XP total, drop counts by rarity and source, countries seen, chests waiting, badge counts, known apps |
| `GET /api/drops?limit=100&before=<id>` | recent drops, newest first, with joined event fields; excludes unopened chests |
| `GET /api/quests`, `/api/mysteries`, `/api/bosses` | active/recent goals, detected anomalies, and crash-spike bosses |
| `GET /api/sources`, `/api/apps`, `/api/healthz` | source poll status & errors, canonical product mappings, and unauthenticated health check |
| `GET /api/chest` | the chests waiting to be opened, oldest first |
| `POST /api/chest/open` | `{"date":"2026-08-17"}` (or `{}` for the oldest, `{"all":true}` for every chest waiting); reveals and returns the cascade |
| `GET /ws` | websocket stream, see below |
| `POST /hooks/{source}` | source webhook receiver |
| `POST /api/dev/fake` | synthetic drop, only when `dev.enabled` |

`GET /api/stats` also carries `"demo": true` when the server is running on synthetic data, which is what puts the **demo** pill in the header.

Every drop that leaves the server (the feed, a chest cascade, the websocket) carries an optional `link`: where that event actually lives. It is **derived on the way out** from the event's source, kind, app and payload rather than stored, so improving a rule makes every drop Loot has ever minted clickable, retroactively. It is either an absolute `http(s)` URL (a GitHub issue, a store page, a Sentry issue) or one of the dashboard's own routes (`#/quests`) for Loot's own news, and it is absent whenever no trustworthy link can be built, which includes every external link in demo mode, where the apps are fictional. Post a `url` to the generic webhook to give your own drops one; see [docs/sources/webhook.md](docs/sources/webhook.md).

The websocket carries four kinds of message:

```jsonc
{"type": "hello"}                                   // on connect
{"type": "drop",  "drop": {…}, "event": {…}}        // a drop landed
{"type": "drop",  "chest": true, "drop": {…}, …}    // a drop revealed by opening a chest
{"type": "chest", "chests": [{"date": "2026-08-17", "count": 4, "xp": 1265,
                              "by_rarity": {"rare": 1, …}}]}   // the waiting set changed
```

In dev mode, `POST /api/dev/fake` takes `{"rarity","kind","app","country","amount","currency","quantity","day","chest","silent"}`. `{"kind":"sales_day"}` imitates a ledger source properly: it stores a silent revenue row *and* a chest-bound summary drop with a real `SalesDaySummary` payload, so the vault and the chest can both be exercised without an App Store account.

### Security note

Demo mode is the one exception worth stating plainly: it is safe to run anywhere, because it reads no credentials and writes only to `demo.db`.

By default, Loot leaves its dashboard and API open (for localhost or Tailscale). For internet-facing deployments behind a TLS reverse proxy (Caddy/Nginx), Loot includes built-in authentication for both humans and agents — see [docs/api.md](docs/api.md):

- **Website login (`auth:`):** set `auth.username` + `auth.password_hash_path` (bcrypt hash via `loot auth hash` or `caddy hash-password`) to protect the dashboard with a signed `HttpOnly` session cookie at `/login` and `/logout`, letting your reverse proxy handle TLS only (`reverse_proxy 127.0.0.1:8080`).
- **Scoped API tokens (`api:`):** set `api.read_tokens` / `api.write_tokens` (via `loot auth token`, files, or `LOOT_API_*` env vars) so agents, `loot report`, and `loot mcp` authenticate to `/api/*` and `/ws` with `Authorization: Bearer <token>` or `X-API-Key: <token>`. Read tokens are restricted to `GET`/`HEAD` and `/ws` (`403` on writes).

Always keep `dev.enabled` off in production and terminate TLS in front of any public deployment.

## Roadmap

Loot ships in quests.

- **Quest 1: First Blood** ✅ The scaffold: event pipeline, SQLite store, rarity rules engine, RevenueCat webhooks, Flathub polling, live feed with synthesized sounds, `loot tail`.
- **Quest 2: The Vault Opens** ✅ Silent ledger events, the **daily chest** with its cascade, currency conversion and the vault API, settlement drops, `loot check` / `loot chest` / `loot fx`, and the dashboard's Vault page and chest-opening ritual.
- **Quest 4: The Hearth** ✅ The globe: a settlement per country that grows with every customer, tiers from outpost to metropolis, eras from Camp to Dynasty, live arcs flying home to your capital, a real day/night terminator, and **ambient mode** for the spare monitor.
- **Quest 3: Know Thy Enemy** ✅ Play Vitals, Sentry and a generic crash webhook (Crashlytics via a relay) as *boss fights*: a crash spike spawns a named boss whose HP drains as you ship the fix.
- **Quest 5: Quests & Mysteries** ✅ Auto-generated weekly/monthly goals from your own history plus custom quests, and anomaly detection surfaced as puzzles with a notebook of your explanations.
- **Quest 6: Codex & Season Recap** ✅ The trophy wall, records, and a poster-style monthly/yearly recap with copyable summary.
- **Quest 7: More Worlds** ✅ Microsoft Store, Snapcraft and GitHub as sources, plus a generic webhook so anything that can POST JSON can drop loot.

Along the way, **demo mode** (`loot serve --demo`) landed with Quest 4's polish: a seeded 120-day world plus a live emitter in a separate `demo.db`, so the project can be tried, screenshotted and recorded without an App Store account.

Further out: RevenueCat as an authoritative ledger for real revenue totals, achievements with permanent trophies, and a shareable read-only "hoard" page.

## License

MIT. See [LICENSE](LICENSE).
