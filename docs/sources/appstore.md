# App Store Connect Analytics Reports

Loot reads Analytics Reports with the existing App Store Connect sales key.
The optional reviews key is independent. The same numeric Apple IDs in
`sources.appstore.apps` restrict analytics and sales. An empty list includes
all apps the sales key can list. Include the Apple ID and name in each
product's `appstore` aliases so both resolve if Apple limits metadata access.

## Enabling reports

1. Check for an existing active `ONGOING` Analytics Report Request for the app.
   Only an App Store Connect Admin can create requests. Loot uses GET only.
   The Admin, Finance and Sales and Reports roles can read reports.
2. Allow 1–2 days for initial generation. If Apple marks the request as
   stopped due to inactivity, an Admin needs to request ongoing reports again.
3. For earlier dates an Admin can request a `ONE_TIME_SNAPSHOT` once a month.
   Loot reads existing snapshots and ongoing instances together. Instances
   expire after 35 days. A new snapshot can recover missed history.

Check coverage for `apple_analytics`. A permissions error, missing request,
pending generation or failed download leaves earlier readings intact. A
successful sales check alone does not establish access to Analytics Reports.

## Reading the numbers

| Standard report | Measures retained | Usual completeness |
| --- | --- | --- |
| Discovery and Engagement | Impressions and product page views, excluding other page types and taps | 3 days |
| Downloads | First-time downloads and redownloads, split by type. Updates and restores are excluded | 2 days |
| Purchases | Signed purchase counts by type, including negative refunds | 2 days |
| App Sessions | Sessions among users who agreed to share data | 5 days |
| Installations and Deletions | Installs and deletes among users who agreed to share data | 5 days |

The `source_type` dimension is Apple's attribution. Search can include ads.
The separate `campaign_*` measures use tagged rows from Detailed reports.
They overlap the Standard measures. Apple adds noise and hides rows with
fewer than five users or unique devices, so Loot marks these estimates.
Never add them to Standard counts. A campaign missing from a report can be
below a threshold or absent entirely. Loot preserves explicit suppressed
counts as unavailable readings. Missing data cannot establish a zero.

Counts are additive within matching slices. Loot omits per-slice unique
device and user counts because they overlap. It does not convert these
reports into acquisition cohorts, exact retention, activation, or ledger
entries. Use Sales and Trends for estimated proceeds.

## Refresh and corrections

Loot checks every six hours and processes up to 20 new daily instances per
app per poll, checking hourly during backfill. Weekly and monthly instances
overlap the same days and are excluded. Each daily instance can include
several event dates. Loot reads all segments before replacing any affected
day for that app and report. The newest processing date wins, regardless of
download order. The `processing_date` dimension records Apple's publication
date. A `provisional` flag indicates that Apple processed the report before
its usual completeness window closed. Later corrections remain possible.

See Apple's [download guide](https://developer.apple.com/documentation/appstoreconnectapi/downloading-analytics-reports),
[report catalog](https://developer.apple.com/documentation/analytics-reports),
[privacy rules](https://developer.apple.com/documentation/analytics-reports/privacy)
and [correction examples](https://developer.apple.com/documentation/analytics-reports/data-completeness-corrections).
