# Product health

Open **Apps → Are people coming back?** or read `GET /api/product-health?app=Lumen%20Notes`. Omit `app` to see every product with usage or a recent activity report. The report uses the last 28 completed UTC days, independent of sales reporting delays.

## Connect existing analytics

GA4, RevenueCat, Google Play and Snapcraft already supply activity readings through their existing sources. Loot compares a reading with the same feed exactly 28 days earlier, keeping distinct users, active installs and weekly devices separate. A dash or a missing comparison means the necessary report is unavailable. Don't add these readings together. A drop can come from fewer new users, lower retention or changes in reporting.

For **feature adoption**, add up to 20 exact GA4 event names to an existing property in [your configuration](../configs/loot.example.yaml).

```yaml
sources:
  googleanalytics:
    service_account_json_path: /etc/loot/analytics-reader.json
    properties:
      - property_id: "123456789"
        app: Lumen Notes
        feature_events: [note_shared, favorite_saved]
```

Restart Loot. For newly collected dates, the optional feature report uses [GA4 activeUsers and eventName](https://developers.google.com/analytics/devguides/reporting/data/v1/api-schema) with the property's platform filters. Loot makes two additional requests per poll with new dates. For each reported feature, it divides users of that feature by daily active users for the same date. One person can use several features. Missing event rows stay unknown. Failed feature requests leave the regular audience report available. GA4 assigns dates in the property's reporting time zone. Existing stored days are unchanged.

## Automate activation and retention

Have your analytics backend send a daily aggregate to `POST /api/usage` after each UTC day closes. Keep the [write token](api.md) on your server. Send only counts and fixed feature names, never customer IDs or user-entered text.

```json
{
  "app": "Lumen Notes",
  "day": "2026-05-12",
  "active": 180,
  "activated": 12,
  "cohort": 24,
  "retained": 6,
  "engagement": {
    "new_users": 30,
    "cohort_1": 25,
    "retained_1": 11,
    "cohort_30": 20,
    "retained_30": 3,
    "first_payers": 4,
    "paywall_viewers": 10,
    "paywall_payers": 2,
    "previous_active_28d": 500,
    "inactive_28d": 110,
    "features": { "note_shared": 39, "favorite_saved": 58 }
  }
}
```

The same app and day replace the entire previous reading. Include any existing MRR and currency when resending a correction. The optional `engagement` fields extend the [existing usage contract](brief.md). Omit a field if you can't measure it. A reported zero counts as a measured value.

| Question | How to compute it | Example |
| --- | --- | --- |
| Did new users reach a meaningful milestone? | Of distinct new users on the day, count how many completed the chosen action that day as `activated`. Include `new_users` to show a rate. | 12 of 30, or 40% |
| Who came back on day seven? | Set `cohort` to the number who started exactly seven days earlier. Count those same users active today as `retained`. | 6 of 24, or 25% |
| Who came back after one or 30 days? | Pair `cohort_1` with `retained_1` and `cohort_30` with `retained_30`. Use each group's original start day and measure activity exactly that many days later. | 11 of 25 and 3 of 20 |
| Who paid for the first time? | Count distinct active users making their first verified payment across all paths as `first_payers`. Exclude promotions, renewals, restores and test transactions. | 4 first payments |
| Did a first paywall visit lead to payment? | Report distinct first-time viewers as `paywall_viewers`. Count only those same viewers making their first payment after seeing the offer that UTC day as `paywall_payers`. | 2 of 10, or 20% |
| Who stopped using the app? | Of users active in the preceding 28 days, count those entirely absent in the latest 28 days. Supply both values together. Billing status is separate. | 110 of 500, or 22% |
| Which features see use? | For each of up to 20 features, count distinct active users who used it that day. | 39 of 180 shared a note |

Supply both members of each optional pair or omit both. Report only measured populations. If you only have unrelated page views and store totals, omit paywall conversion. Purchases after the first view day still count toward first payments on their payment date. An app with a long free trial should also evaluate mature cohorts at a fixed age. A purchase-day count is separate from [campaign credit](acquisition.md) on the acquisition date. Never sum the two.

Read the report with `loot_product_health`. The original `retention` field covers day seven. `retention_1`, `retention_30` and `paywall` have the same count, base and coverage fields. A zero base has no rate. Missing `first_payers` is null and `payer_days` counts days with a measurement.

Activation, return and paywall rates use total successes divided by total eligible users across reporting days. Loot compares rates only when both four-week periods have all 28 days and at least 100 eligible users each. A drop of five percentage points prompts an investigation. It cannot prove what caused a change. Inactivity is a snapshot, so consecutive readings are never added.

### Example daily query

This SQLite query assumes one app's event history with a stable local user key, UTC dates and meaningful activity events. Replace the sample actions with your own. The example assumes your backend has already verified first payments and flagged the subset that followed a first paywall view on the same day. Remove the corresponding output fields when those events are unavailable. Run it in the app's analytics job, then send its one JSON result to Loot. Keep full history for first-use dates and at least 56 days for inactivity. Skip incomplete imports rather than treating them as zero.

```sql
WITH daily AS (
  SELECT user_key,
         min(day) AS first_day,
         min(CASE WHEN action = 'first_paywall_view' THEN day END) AS first_wall,
         min(CASE WHEN action = 'verified_first_payment' THEN day END) AS first_paid,
         max(day = :day AND action = 'first_payment_after_first_wall_today') AS converted,
         max(day = :day) AS active,
         max(day = :day AND action = 'note_saved') AS saved,
         max(day = :day AND action = 'note_shared') AS shared,
         max(day BETWEEN date(:day, '-55 days') AND date(:day, '-28 days')) AS prior,
         max(day BETWEEN date(:day, '-27 days') AND :day) AS recent
  FROM app_events
  WHERE day <= :day AND user_key IS NOT NULL
  GROUP BY user_key
)
SELECT json_object(
  'app', :app, 'day', :day,
  'active', count(*) FILTER (WHERE active),
  'activated', count(*) FILTER (WHERE first_day = :day AND saved),
  'cohort', count(*) FILTER (WHERE first_day = date(:day, '-7 days')),
  'retained', count(*) FILTER (WHERE first_day = date(:day, '-7 days') AND active),
  'engagement', json_object(
    'cohort_1', count(*) FILTER (WHERE first_day = date(:day, '-1 day')),
    'retained_1', count(*) FILTER (WHERE first_day = date(:day, '-1 day') AND active),
    'cohort_30', count(*) FILTER (WHERE first_day = date(:day, '-30 days')),
    'retained_30', count(*) FILTER (WHERE first_day = date(:day, '-30 days') AND active),
    'first_payers', count(*) FILTER (WHERE first_paid = :day),
    'paywall_viewers', count(*) FILTER (WHERE first_wall = :day),
    'paywall_payers', count(*) FILTER (WHERE first_wall = :day AND first_paid = :day AND converted),
    'new_users', count(*) FILTER (WHERE first_day = :day),
    'previous_active_28d', count(*) FILTER (WHERE prior),
    'inactive_28d', count(*) FILTER (WHERE prior AND NOT recent),
    'features', json_object('note_shared', count(*) FILTER (WHERE shared))
  )
) FROM daily;
```

## Provider coverage and attribution

Open **Apps → Report coverage** for each provider's first and last observation, latest stored check, expected delays, unavailable or suppressed readings and suggested action. Select a report and date window to inspect individual series and their dimensions. Historical observations remain visible after a failed refresh. A missing row can reflect privacy rules, eligibility, permissions or an absent file. It does not establish zero activity.

* [Apple Analytics Reports](sources/appstore.md) use existing requests. Usage depends on consent. Keep campaign slices separate from standard metrics.
* [Google Play](sources/googleplay.md) reports overlapping visitors by traffic and country. **Other** may combine small groups. Keep customer charges separate from merchant proceeds.
* [RevenueCat Charts](sources/revenuecat.md) group customers or subscriptions by cohort and window. Keep trial and subscription retention separate from people returning to the app. A cohort conversion is distinct from first payment on a calendar day. Custom paywalls without tracked impressions have no measurable exposure rate.

No provider writes to the daily usage endpoint. Send only genuine app-defined daily aggregates to that endpoint. A console export of devices, weekly users, subscriptions or cumulative conversions cannot replace a daily usage row or establish exact day 1, 7 or 30 retention. Loot does not turn downloads into activation.

The campaign builder works locally. Use the public provider token from an [Apple campaign link](https://developer.apple.com/help/app-store-connect-analytics/acquisition/campaign-links/) and a campaign name, or a Play package and UTM tags. Apple uses a 24-hour first-download window and requires five individual first-time downloaders for a campaign to appear. Play can group small campaigns. Point an existing [Cloudflare tracked link](sources/cloudflareanalytics.md) at the generated destination if you want separate visit counts. Neither a visit nor a store listing acquisition proves that a specific person paid.
