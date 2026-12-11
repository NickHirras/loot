# Loot reference

Open **Money** for the Vault and **Audience** for Brand. **More** contains the live Feed, Hearth, Reviews, Quests and Codex.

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

Every other language is generated from those two by Claude, through [`tools/translate`](../tools/translate/README.md) and the `Translate` workflow. When English changes on `main`, the workflow retranslates **only the keys whose English actually moved**, validates each one, and opens a pull request titled `i18n: update generated translations` with a table of what it did. No key is ever paid for twice, and a run that changes nothing opens no pull request.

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

The number beside the app's name is the sum of the first two kinds only. These are devices, not people, and each store defines "active" its own way, so treat the total as a size rather than a census. When an app's audience on a store first reaches a rung of the ladder in [`internal/core/audience.go`](../internal/core/audience.go) (5, 10, 25, 50, 75, 100, 150, 200…), Loot mints one `audience_milestone` drop into that day's chest.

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

Both tables live in [`internal/core/hearth.go`](../internal/core/hearth.go), which is the only place to tune them.

### The capital, and the fleet

Every arc flies to your **capital**. By default that is your biggest settlement, which needs no configuring; set `home_country` if you would rather it were where *you* are:

```yaml
home_country: "NZ"   # ISO 3166-1 alpha-2, or "" for the biggest settlement
```

`LOOT_HOME_COUNTRY` overrides it. A country you have never sold in is still a valid capital: it is where you are, not where your customers are.

Events with no country at all are counted apart, as **the fleet**. Flathub reports how many people installed but never says from where, every store's per-country file lags its overview file by a poll or two, and Snapcraft files the devices it cannot locate under a series that is not a country at all. Those people should not be invented into a country or silently dropped, so each source that has them gets a ship, anchored in open ocean, sized on the same tier ladder as a settlement: *The Flathub Freighter*, *Snapcraft Platform Nine* (a rig, off Ubuntu's homeland), *The Cupertino Clipper*, *The Play Trawler*.

Be clear about what the ships are: **a visualization, not a location**. These people have no position at all. The anchorage says only which source could not place them. A vessel is never a country: it does not count toward your settlements, your continents, the Cartographer and Settler trophies, or any quest that counts countries, and it is drawn cold and hull-shaped precisely so it cannot be mistaken for a city. `GET /api/hearth` returns them as `fleet`, one entry per source, with the scalar `unknown` bucket kept beside it as their sum. The tables live in [`web/src/lib/sea.ts`](../web/src/lib/sea.ts).

### Ambient mode

<http://localhost:8080/#/ambient> (or the **⤢ Ambient** button, or `#/hearth?ambient=1`) is the Hearth with everything else taken away: full-bleed globe on a starfield, the era and its progress in one corner, a ticker of recent arrivals along the bottom, and a cursor that gets out of the way after three seconds. <kbd>Esc</kbd> leaves. It is meant to be left running on a spare monitor or an iPad all day, so the globe idles at 30fps, pauses its own rotation for five seconds after you touch it, and honours `prefers-reduced-motion` by not spinning at all.

`GET /api/hearth` is the aggregate behind all of it: settlements, the fleet, capital, era, tier ladder and the last 30 country-bearing drops. It is cached for five seconds server-side; the page refetches once a minute and merges live websocket drops in between, so a new country appears the instant its first customer does.

## Brand

If you are building a personal brand or creator channels alongside your apps, the **Brand** tab (`#/brand`) tracks social growth and creator monetization without mixing followers into your app install counts or Hearth settlements. Like **Road**, the tab stays hidden until a social source has reported data.

- **Shared social model**: **X** ([docs/sources/x.md](sources/x.md)), **Instagram** ([docs/sources/instagram.md](sources/instagram.md)), **Facebook Pages** ([docs/sources/facebook.md](sources/facebook.md)), and **YouTube** ([docs/sources/youtube.md](sources/youtube.md)) emit normalized snapshots (`social_profile`, `social_post`, `social_reach`) and gamified drops (`followers_milestone`, `post_breakout`, `social_day` chests), supporting multiple accounts and per-account tokens.
- **Growth & monetization**: followers/subscribers and period net gain, views/impressions, watch hours, engagement rate, creator revenue & RPM, clickable top/breakout posts, and platform monetization eligibility progress bars (X Creator Revenue Sharing, Instagram Gifts/Subscriptions, Facebook Stars/Subscriptions, and YouTube Partner Program Fan Funding + Ad Revenue 500/1k subs, 4,000 watch hours/365d, and 10M Shorts views/90d).
- **YouTube growth & packaging**: for OAuth-connected YouTube channels (run `loot auth youtube` once per Google/Brand Account), Loot surfaces **Average View Duration & Retention %**, **Traffic Sources** (Browse, Suggested, Search, Shorts, External), **Discovery vs. Loyalty** (`subscribedStatus` non-subscribers vs. subscribers), **Thumbnail Impressions & CTR** (via the optional YouTube Reporting API `channel_reach_basic_a1` job), and a dedicated **YouTube videos** table flagging top subscriber-converting **Gateway** videos. Settled YPP revenue also emits silent `ad_revenue` ledger rows so it flows into **Vault** and **Hearth** revenue automatically without inflating app unit counts.
- **Scoped cleanly**: map your social handles and YouTube channels to a product in `apps:` (e.g. `Personal Brand`) to isolate brand drops, revenue, and metrics in the header selector, or leave it on **All apps** to see your whole indie empire together.

## Quests & mysteries

The **Quests** tab gives you goals worth chasing and puzzles worth poking at (see [docs/quests.md](quests.md) for the full design and API).

- **Quests** are generated from your own history each week and month (after the sources' first poll, and only for metrics with at least a week of data) ("Beat last week's revenue · $1,240", "Settle 2 new countries this month", "Earn 10,900 XP this week"), plus custom ones you create. Completing one mints a rare (weekly) or epic (monthly) drop. An unmet quest quietly ends as "ended · 62%", never red, never a broken streak.
- **Mysteries** are anomalies Loot noticed in your data and turned into open questions: "Google Play installs tripled on Fri Aug 14. Why?", refund spikes, a cluster of new countries, or a source that has gone quiet (usually broken credentials; Loot allows for each store's normal reporting lag, asks once, and dismisses the question itself when data resumes). Each card has a 28-day sparkline; write a one-line explanation and **Solve** it for a drop, or dismiss it. Solved mysteries become a notebook of your own explanations.

## Boss fights

Crashes are the least fun data you have, so Loot makes them a fight you can win. See [docs/bosses.md](bosses.md). When a day's crashes spike past 3× your baseline (or a Crashlytics velocity alert relays in), a named boss appears (*Torbrak the Off-By-One Gargoyle*, *The Segfault Hydra of v2.3.1*) as a cursed drop, with HP equal to that day's crashes. Every completed day the HP tracks the crash count for that version/issue, so it drains as your fix rolls out (and enrages if it gets worse). Two quiet days, a Sentry "resolved", or **Mark slain** ends it with an epic drop, legendary if it was big or lasted a week. A boss that just goes silent fades quietly; nothing is ever framed as your failure. Bosses live at the top of the **Quests** tab with a red badge while one is alive.

## Codex & season recap

The **Codex** tab is the permanent record; see [docs/codex.md](codex.md).

- **Trophy wall**: 49 achievements in bronze/silver/gold/legendary tiers (first sale, Settler I–IV, Cartographer for a settlement on every inhabited continent, lifetime revenue and install milestones, Steady 7/30 earning days, quests and mysteries, GitHub stars, era achievements…). Each unlock is a drop with a sound. On an existing database the first pass dates every trophy to the day you actually earned it and files the drops into today's chest instead of blasting them live.
- **Records & totals**: best revenue/units/install day (overall and per source), longest run of earning days, biggest drop, lifetime totals.
- **Season recap**: a poster-shaped summary of any month (or the year so far), listing revenue with a neutral delta, best day, new countries, top app/country/source, drops by rarity, achievements unlocked, and highlights in plain words. **Copy summary** puts a text version on your clipboard.

## Rarity rules

Classification is a small ordered YAML rule list. The defaults are embedded in the binary ([`internal/rules/default.yaml`](../internal/rules/default.yaml)); point `rules_path` at your own file to override them.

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

**Translations** live beside the defaults, in [`internal/rules/locales/`](../internal/rules/locales/), one `default.<lang>.yaml` per language. An overlay carries nothing but titles and subtitles, keyed by rule name. Rarity, XP and matching are decisions rather than words, and stay in `default.yaml` alone:

```yaml
rules:
  - name: revenuecat-annual
    then:
      title: "Neues Jahresabo"
      subtitle: "{{.AmountFmt}}{{if .App}} · {{.App}}{{end}}"
```

Every `{{…}}` expression is the English one; reordering them around the sentence is the point, changing what they say is not. An overlay entry applies only while the rule it names still has `default.yaml`'s own wording, which is what keeps a customised rules file in its author's words. See the **Language** section above.
