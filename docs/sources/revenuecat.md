# RevenueCat

RevenueCat webhooks work on their own. If you configure the existing
`sources.revenuecat.api_key_path` and `projects` mapping, Loot also reads
project-level snapshots every six hours by default. Map each project to the
app representing its whole audience. A project can cover multiple stores.

The v2 API checks two independent permissions. `charts_metrics:overview:read`
covers the overview, including the rolling 28-day active audience.
`charts_metrics:charts:read` covers charts and their options. `loot check`
probes both. The poller can read charts even when overview access fails,
and an unavailable chart leaves the other feeds intact. These reads do
not change credentials, app instrumentation or project settings.

## Reading the reports

The coverage view uses `rc_overview` and `rc_` followed by each chart name.
RevenueCat supplies the values, dates, units, series names, windows and
resolution. A date can represent the start of a week or month. Keep
counts alongside rates from the same series and window. Never add the
rates or mix cohort sizes with outcomes.

| Chart | Interpretation |
| --- | --- |
| `customers_new` | Customers grouped by their RevenueCat cohort date, which may differ from a download date |
| `conversion_to_paying`, `initial_conversion` | Customer cohort conversion by the provider's window. Loot's daily usage field `first_payers` instead counts on the payment date |
| `trial_conversion` | The funnel from new customers through trial and paid conversion |
| `subscription_retention` | Paying subscription cohorts. Column zero counts the cohort. Use the following columns' labels for the ages |
| `churn` | Churn relative to subscriptions active at the start of the period |
| `ltv_per_customer`, `ltv_per_paying_customer` | Realized LTV with distinct customer and paying-customer denominators. LTV never enters the proceeds ledger |
| `paywall_encounter`, `paywall_conversion` | Exposure among eligible customers and conversion of tracked impressions respectively |

Paywall charts require Charts v3 and recorded exposure. A custom native
paywall without impression tracking has no measurable encounter or
conversion rate here. Loot conservatively shows these charts as unavailable
unless the report provides positive evidence of tracked exposure. A zero
conversion value can still be measured when impressions are present.
None of these reports measures app activation or exact D1, D7 or D30
app retention. They stay separate from daily usage imports.

## Refresh and gaps

Loot requests realtime charts through the REST v2 API for the last 90
calendar days including today. Subscription retention starts at the first
day of the same month last year. Each successful refresh replaces the
series for each returned project, chart and cohort date. Earlier dates
remain available. Late changes outside that window won't be picked up
automatically. Incomplete periods are marked pending. Null values are
omitted. Missing permissions, unsupported response shapes and empty
charts appear in coverage without removing earlier observations.
A rate limit pauses the remaining charts until the next poll.

See RevenueCat's [Charts and metrics API](https://www.revenuecat.com/docs/api-v2/charts-and-metrics),
[rate limits](https://www.revenuecat.com/docs/api-v2) and
[paywall tracking requirements](https://www.revenuecat.com/docs/dashboard-and-metrics/charts/paywall-encounter-chart).
