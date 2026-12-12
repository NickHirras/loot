# Radar

Open **Radar → Add to Radar**. Paste an Apple App Store or Google Play link and select the product it competes with. **Related product** defaults to the current dashboard selection. You can choose any product without changing the filter. After saving outside the filter, follow the confirmation link to see the watch. For example, use **Lumen Notes** as the related product, **Competitor** for a competing app, and **My listing** for your own App Store URL. Loot reads the storefront from each link. Use the same store and country for both. You can watch a competitor even if you have no listing on that platform.

An App Store watch uses the [Apple Lookup API](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html). The request sends only a numeric listing ID, territory and software type to the fixed Apple service. The store defaults to the territory in the link, or US when absent. The link is normalized and tracking parameters are discarded. Loot saves rating count, average stars, version and the displayed download price when available. In-app purchases and subscription pricing are outside this view.

For Google Play, paste a public app details URL such as [VLC for Android](https://play.google.com/store/apps/details?id=org.videolan.vlc). Loot keeps the package ID and country, drops referral parameters and requests the English public page on `play.google.com`. The country defaults to the link’s `gl` parameter, then US. No Play Console key is needed. Loot reads the exact count, stars and download price from structured listing data when available. This page can change or be unavailable. The country selects a storefront and does not guarantee country-specific ratings. Rounded counts, downloads and version guesses are excluded.

A lookup runs when adding a listing and once per UTC date while Loot serves. Missed snapshots stay missing. If a store is unavailable, the watch shows an error and keeps the last successful reading. It retries on the next hourly pass. Demo mode blocks live lookups and uses fictional listings in the separate demo database.

## Find and fix a watch

Radar starts in A–Z order across the selected products. Search also matches the country and listing URL. **No product** finds unassigned watches. **By product** groups your own listings above competitors. Sort by weekly rating gains or total ratings to see the biggest changes or largest listings. Unknown counts sort last. Filters never remove the underlying comparison data.

A **Storefront mismatch** appears immediately when a competitor uses a different country from every listing of yours for the same product and store. Inspirations, unassigned watches and other stores are excluded. Expand **Review competitors** to correct one outlier. When you have a single listing with no matches and one competitor country leads, Radar also offers to change your country or track both. A tie produces no preferred country. Review the proposed code and save to apply it. A matching country still needs a full week of readings before a comparison can appear.

## Reading a watch

- The line shows observed totals spaced by calendar date. Hover a point for its value or expand **Observations** for exact dates, missing fields and notes.
- The two changes are net differences over seven days each. Counts on the end date, seven days earlier and fourteen days earlier are needed to assess momentum. Today's or yesterday's reading can be the end date. Older observations and failed checks cannot trigger a signal.
- **Picking up speed** means a gain of at least 10 and at least 1.5 times the preceding gain, treating a previous loss as zero. **Slowing down** uses the reverse test. These thresholds flag changes worth investigating. They do not measure statistical significance.
- A decline in a ratings count could mean a reset, so it suppresses comparison for the affected window. [Apple summary ratings vary by territory and can reset after a release](https://developer.apple.com/app-store/ratings-and-reviews/).
- A direct comparison with your own watch appears only for listings with the same store, related product, country and seven-day observation window. Ratings activity cannot establish a competitor's downloads, subscriptions, profit or market share.

## Automatic tracking

**Listing changes** shows changes in the last 90 readings, newest first. Search both the old and new values. Loot compares public titles, the first 240 characters of descriptions and download prices, plus Apple versions and categories. Missing fields never count as changes. The two dates show the last known value and the first observation of its replacement. Your display name stays separate from the public title. Existing watches start collecting the new fields on their next successful store check.

Open [Discover](discovery.md) for Apple search and chart movement. [Review themes](market-reviews.md) compares recurring topics across recent Apple reviews. From **Ads**, use the public library link or enable [automatic ad monitoring](market-ads.md) for competitor listings on either store. The latter sends a public title phrase and country to a third party and may incur costs. No social channel lookup runs in Radar.

The watchlist combines recent momentum with related review evidence where available. A rising search candidate can also surface here. Choose **Market changes** and select **Radar metrics** in Ask Loot to investigate further. [Inbox](notifications.md) can surface these changes automatically.

Older observations remain available under **Saved history**. Existing integrations can still push counts and notes through the HTTP API. Loot never fetches those external links. Use public HTTPS links without credentials or sensitive parameters.

The standard Radar API and read-only MCP tool allow clients to read watch URLs, research notes and recent history. Protect access like your other reports. The report displays the latest 90 observation dates per listing. Choose **Edit** on a card to rename it, change its relationship or move it to another product. History stays intact. To correct a country, change the two-letter override in **Edit**. Pasting a new link clears the override. Confirm and save to start a new history if the listing or country changes. Loot verifies the new listing first. Failed lookups and duplicates leave the original watch intact. To keep both histories, use **Add to Radar**. **Delete** asks for confirmation, then permanently removes that watch and its local history.

## HTTP endpoints

Use the same authentication settings as other Loot endpoints. Writes require a write-capable token or signed-in session where configured.

| Method | Path | Content |
| --- | --- | --- |
| GET | `/api/radar?app=Lumen%20Notes` | Optional product scope. Returns `demo` and `targets` with history, signal, weekly net changes and last count date. |
| POST | `/api/radar` | Create a watch, returning its `id`. Duplicate product, normalized URL and metric combinations return 409. |
| POST | `/api/radar/{id}/observations` | JSON with optional UTC `day` (YYYY-MM-DD, default today), optional nonnegative integer `value` for manual targets, and optional `note`. Supply at least one note or count. |
| POST | `/api/radar/{id}` | Update `name`, `app` and `role` together. Use an empty app for an unassigned listing. To replace an automatic watch, also send the existing canonical URL as `replace_url`, the desired `url` and optional `country`. A changed listing or country replaces the watch and its history and returns 200 with a new `id`. Metadata-only edits preserve history and return 204. |
| DELETE | `/api/radar/{id}` | Delete a watch and all observations, returning 204. |

The store is inferred from the URL. You can also specify `kind` as `apple` or `googleplay`. Replace these example URLs with the listings you want to track.

```json
{"url":"https://apps.apple.com/us/app/id123456789","country":"US","role":"competitor","app":"Lumen Notes"}
```

```json
{"url":"https://play.google.com/store/apps/details?id=org.example.notes","app":"Lumen Notes"}
```

Roles are `competitor`, `own` and `inspiration`. For compatibility, external feeds use `kind: "manual"` with a `metric` of `ads`, `followers`, `subscribers`, `ratings`, `reviews` and `views`.
