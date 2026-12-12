# Subscription health

Open **Money → Subscription health**. Use the product picker to focus on one app. The report uses the last 28 complete UTC days, independent of the ledger range selected above it. Each snapshot carries its own date.

## Connect the signals

1. In [the RevenueCat section of the example config](../configs/loot.example.yaml), configure `api_key_path` and `projects` for [RevenueCat overview polling](https://www.revenuecat.com/docs/api-v2/charts-and-metrics). The v2 key needs `charts_metrics:overview:read`. Map each project to the corresponding Loot product. The next completed daily snapshot can include monthly recurring revenue, active subscriptions and active trials when RevenueCat supplies them.
2. Configure a separate webhook secret and send [RevenueCat subscription events](https://www.revenuecat.com/docs/integrations/webhooks/event-types-and-fields) to `POST /hooks/revenuecat` with the matching Authorization header. Map the webhook app IDs to the same product. Send the full lifecycle, including expirations, renewals, billing issues and reinstatements. Loot processes stored production events and excludes family shares and one-off purchases.
3. Check the dates and sources. Polling cannot reconstruct historical webhook events. A quiet week and a delivery gap can look similar. Check delivery in RevenueCat before acting on a small sample or a sudden change.

The overview and webhook provide different evidence. Either can run alone. If an [automatic usage integration](brief.md) supplies MRR, its recent snapshot takes priority.

## Reading the report

| Metric | Interpretation |
| --- | --- |
| Monthly recurring revenue (MRR) | Latest eligible snapshot within 14 completed days, in the display currency. Multiple recent RevenueCat projects mapped to one product suppress its overview metrics to avoid overlap. The change uses the same source and project exactly 28 days earlier. |
| Annual run rate (ARR) | 12 × MRR if the current level holds. Store payments and refunds remain in the ledger. |
| Trial conversion | Among observed trial outcomes in 28 days, the share with an explicitly marked paid conversion. Each subscription counts once. Expired trials form the other group. Open trials and cancellations alone are excluded. This measures outcomes in the window, so it differs from a signup cohort. |
| Paid subscription churn | Share of observed paid subscriptions at the start of the period with an expiration and no subsequent renewal by the end. A cancellation alone does not count. A missing outcome after the expected end date suppresses the rate. |
| Gross per subscription | Average gross USD charges across original subscription transactions with a recorded payment in up to 365 days. Includes renewals, before fees and refunds. Customers can have multiple subscriptions. This is observed value only. Loot strips customer IDs on ingestion, so it cannot derive customer lifetime value from these events. |
| Next 28 days at risk | Last observed paid USD price for each subscription with a billing issue or unsubscribe and a period or grace deadline in the next 28 days. Renewals, reinstatements and expirations clear the flag. Plan changes, discounts and failed deliveries can affect this estimate. Review billing recovery first. |

The lifecycle calculations use up to 365 completed days of history. A missing value means insufficient evidence. A product with no eligible snapshot or linked subscription event does not appear. API clients can use `GET /api/subscription-health?app=Lumen%20Notes` and omit `app` for all products. The response contains product aggregates only. Demo mode marks illustrative outcomes with `example: true`.
