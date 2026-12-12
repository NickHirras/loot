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
| Who stopped using the app? | Of users active in the preceding 28 days, count those entirely absent in the latest 28 days. Supply both values together. Billing status is separate. | 110 of 500, or 22% |
| Which features see use? | For each of up to 20 features, count distinct active users who used it that day. | 39 of 180 shared a note |

Activation and day-seven rates use total successes divided by total eligible users across reporting days. Loot compares rates only when both four-week periods have all 28 days and at least 100 eligible users each. A drop of five percentage points prompts an investigation. It cannot prove what caused a change. Inactivity is a snapshot, so consecutive readings are never added.

### Example daily query

This SQLite query assumes one app's event history with a stable local user key, UTC dates and meaningful activity events. Replace the sample actions with your own. Run it in the app's analytics job, then send its one JSON result to Loot. Keep full history for first-use dates and at least 56 days for inactivity. Skip incomplete imports rather than treating them as zero.

```sql
WITH daily AS (
  SELECT user_key,
         min(day) AS first_day,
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
    'new_users', count(*) FILTER (WHERE first_day = :day),
    'previous_active_28d', count(*) FILTER (WHERE prior),
    'inactive_28d', count(*) FILTER (WHERE prior AND NOT recent),
    'features', json_object('note_shared', count(*) FILTER (WHERE shared))
  )
) FROM daily;
```
