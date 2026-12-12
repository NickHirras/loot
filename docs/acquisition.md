# Which ads and posts brought in paying customers?

Open **Marketing → Inspect ads and posts**. Loot lists reported first-time payers beside the ad or post that earned credit. It also shows ads with spend and no payer report. The app selector and date range apply to this list.

**Start with the tracking check.** If an ad has spend and no conversion signal, follow its destination link and confirm the configured event fires in the platform’s test tools. A broken link or missing event can look like a bad campaign. The [funnel](funnel.md) still shows the ad platform’s chosen event, such as a store button tap. A tap alone cannot establish that someone installed or paid.

## Connect first payments

Loot reads ad delivery from your existing integration. To credit an ad or post with a payment, your backend or attribution provider must be able to connect those two events. Loot cannot reconstruct that link from aggregate sales data. When the connection is unavailable, leave the outcome missing.

1. Preserve a campaign’s stable ad or post ID, platform and acquisition date through your link and signup flow when the platform supports it.
2. In your backend, use confirmed first payments. Exclude free trials and repeat payments. Choose one consistent credit rule, such as the first known referring post or ad, to avoid counting the same payer twice. Keep individual customer records in your backend.
3. Automate a daily export of aggregate counts by app, acquisition day, platform, channel and ID. Include a real zero when a cohort has been measured and no one paid. Omit unmeasured days. Refresh recent cohorts for late payments.

Send one JSON object per cohort to `POST /api/acquisition` with [write access](api.md). Keep write credentials on your server. The example shows one ad with three first-time payers.

```json
{
  "app": "Lumen Notes",
  "day": "2026-01-12",
  "source": "metaads",
  "channel": "ad",
  "asset_id": "123456",
  "payers": 3
}
```

A post can have a descriptive title. The ID still identifies the post if its title changes.

```json
{
  "app": "Lumen Notes",
  "day": "2026-01-12",
  "source": "youtube",
  "channel": "post",
  "asset_id": "example-video",
  "title": "My first week using a journal",
  "payers": 1
}
```

| Field | What to send |
| --- | --- |
| `app` | Exact product name, including capitalization, as shown by `GET /api/apps`. Use the product acquired, even if the post was published by a different brand. |
| `day` | UTC date of acquisition in YYYY-MM-DD format. When a January 12 visitor pays on January 19, revise January 12. |
| `source` | Platform identifier. For ads, match the `source` from `GET /api/funnel`. |
| `channel` | `ad` or `post`. |
| `asset_id` | Stable ID up to 256 characters, using ASCII letters, digits, underscores, periods, colons and hyphens. Match the platform’s `ad_id` for paid campaigns. |
| `title` | Optional display label. An imported ad name takes precedence. |
| `payers` | Required nonnegative whole number of unique first-time payers attributed to this cohort. |

A successful write returns 204. Repeating the same key **replaces the count**. Send the full revised value each time. If you change a key, correct the old cohort too. These counts are separate from ledger income and do not change your revenue. Loot trusts the export and cannot deduplicate individuals across cohorts. Do not send customer identifiers, receipts, access tokens or personal information in the payload.

## Reading the results

`GET /api/acquisition?app=Lumen%20Notes&days=14` covers the last 14 UTC days including today. The range is limited to 1–90 days. Remove `app` for all products. Marketing also appears when the only reports are post attributions.

- Results are ordered by reported payer count. Compare like periods and give recent cohorts time to convert. Attribution describes who received credit, without proving incremental impact.
- A dash for payers means no outcome report was received. A reported zero can change as more payments arrive. The report counts only days sent by the integration.
- **Spending days with payer reports** shows how much of an ad’s run can be matched. If coverage looks low, check the app, source, ad ID and acquisition dates.
- **Spend per payer** divides reported ad spend by reported first-time payers. It appears only when every positive-spend day has an outcome, every positive outcome has matching spend, all amounts can be converted to the display currency, and there is at least one payer. It excludes other costs. A social post has no corresponding ad spend.

## Observe Meta referrals in Android GA4

For a Firebase app that already collects consented Android events, add
`meta_attribution: true` to its existing `sources.googleanalytics.properties`
entry. Keep the platform filter inclusive of Android. Restart Loot with the
updated configuration. This optional read uses the existing read-only service
account. It never sends app events to Meta.

1. For a new ad, preserve the ad ID as an exact string in the Google Play
   link's URL-encoded `referrer`. For example, its **decoded** contents
   would be `utm_source=meta&utm_medium=paid&utm_campaign=demo&utm_content=123456789012345678`.
   Use the stable ad ID. Leave click IDs and user identifiers out.
2. Check a resolved link offline and compare `utm_content` to the ad ID
   reported in Marketing. Confirm that the GA4 app property receives tagged
   first sessions and purchase events in your own controlled testing.
3. Read Marketing or `GET /api/acquisition?days=30`. The optional
   `ga4_meta` array holds each property's latest successful snapshot.
   Rows show first-session dates for matching ad IDs with spend in the
   selected time range and product. GA4 calendar dates use the property's
   time zone. Conversions later in the observation window count toward
   the original cohort. The source refreshes 90 days through yesterday,
   so recent results may change. Check `as_of` before interpreting them.

GA4's [firstTimePurchasers](https://developers.google.com/analytics/devguides/reporting/data/v1/api-schema)
counts first purchase events. Free redemptions can appear in that count,
and gross purchase revenue can include repeat sales. Consent, missing
referrers, store delays and unsupported links can limit coverage. Loot skips
sampled, thresholded, truncated or restricted reports. An empty list of
cohorts gives no evidence of a zero. Apple campaigns are outside this
Android report. Use the billing export above for confirmed first payments
and spend per payer. GA4 observations never create payer reports or income.
