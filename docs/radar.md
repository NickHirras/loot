# Radar

Open **Radar → Add to Radar**. Paste an App Store link and select the product it competes with. For example, use **Lumen Notes** as the related product, **Competitor** for a competing app, and **My listing** for your own App Store URL. Choose the same storefront for both. Both public listings use the same method, regardless of the private sources connected to Loot.

An App Store watch uses the [Apple Lookup API](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html). The request sends only a numeric listing ID, territory and software type to the fixed Apple service. The store defaults to the territory in the link, or US when absent. The link is normalized and tracking parameters are discarded. Loot saves rating count, average stars, version and the displayed download price when available. In-app purchases and subscription pricing are outside this view.

A lookup runs when adding a listing and once per UTC date while Loot serves. Missed snapshots stay missing. If Apple is unavailable, the watch shows an error and keeps the last successful reading. It retries on the next hourly pass. Demo mode blocks live lookups and uses fictional listings in the separate demo database.

## Reading a watch

- The line shows observed totals spaced by calendar date. Hover a point for its value or expand **Observations** for exact dates, missing fields and notes.
- The two changes are net differences over seven days each. Counts on the end date, seven days earlier and fourteen days earlier are needed to assess momentum. Today's or yesterday's reading can be the end date. Older observations and failed checks cannot trigger a signal.
- **Picking up speed** means a gain of at least 10 and at least 1.5 times the preceding gain, treating a previous loss as zero. **Slowing down** uses the reverse test. These thresholds flag changes worth investigating. They do not measure statistical significance. An increase in active ad count says nothing about advertising cost or success.
- A decline in a ratings count could mean a reset, so it suppresses comparison for the affected window. [Apple summary ratings vary by territory and can reset after a release](https://developer.apple.com/app-store/ratings-and-reviews/).
- A direct comparison with your own watch appears only for Apple listings with the same related product, country, and seven-day observation window. Ratings activity cannot establish a competitor's downloads, subscriptions, profit or market share.

## Channels, ads and review research

Use **Manual** for a public channel, advertiser, other store, website or brand. Pick one metric per watch. Loot stores your HTTPS link for reference and never requests it automatically. Use a public link without credentials or sensitive parameters. Enter counts only from sources you have permission to save.

**Log observation** accepts a dated count, a research note or both. Enter the total visible on that date. A corrected count replaces the prior reading for the same day. Notes append, including on Apple watches where only Apple can supply counts. Record a new ad message, link to an offer, a change in positioning, or an anonymized review excerpt. Put a review excerpt on one line beginning with `Review: ` for optional inclusion in Ask Loot's comparison. Remove personal details first.

The standard Radar API and read-only MCP tool allow clients to read watch URLs, research notes and recent history. Protect access like your other reports. The report displays the latest 90 observation dates per listing. **Stop watching** asks for confirmation, then permanently deletes the watch and its entire local observation history.

## HTTP endpoints

Use the same authentication settings as other Loot endpoints. Writes require a write-capable token or signed-in session where configured.

| Method | Path | Content |
| --- | --- | --- |
| GET | `/api/radar?app=Lumen%20Notes` | Optional product scope. Returns `demo` and `targets` with history, signal, weekly net changes and last count date. |
| POST | `/api/radar` | Create a watch, returning its `id`. Duplicate product, normalized URL and metric combinations return 409. |
| POST | `/api/radar/{id}/observations` | JSON with optional UTC `day` (YYYY-MM-DD, default today), optional nonnegative integer `value` for manual targets, and optional `note`. Supply at least one note or count. |
| DELETE | `/api/radar/{id}` | Delete a watch and all observations, returning 204. |

Example watch bodies follow. Replace the illustration URLs before sending.

```json
{"kind":"apple","url":"https://apps.apple.com/us/app/id123456789","country":"US","role":"competitor","app":"Lumen Notes"}
```

```json
{"kind":"manual","url":"https://example.com/company/ads","name":"Example campaigns","metric":"ads","role":"inspiration","app":"Lumen Notes"}
```

Roles are `competitor`, `own` and `inspiration`. Manual metrics are `ads`, `followers`, `subscribers`, `ratings`, `reviews` and `views`.
