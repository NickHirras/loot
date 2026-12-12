# Review opportunities in Radar

In **Radar**, add a competitor's Apple App Store link and choose its related product. Mark your own listing for that product as **My listing** in the same country. Radar checks them automatically. The reviews view shows topics that appear repeatedly, the number of reviews behind each suggestion and what to try next. A **Draft experiment** link opens Plan for the related product with an editable hypothesis, evidence and a metric. Nothing is saved until you confirm it.

For example, in the fictional demo, 7 of 32 reviews for Sunbeam Journal and 3 of 24 for Lumen Notes mention sync or backups and give the app one to three stars. Check the original reviews before deciding which problem to solve. One experiment is to show when changes last synced and let people retry a failed sync. Daily activity is one possible measure. A shift after a release alone cannot establish causality.

## How to interpret the evidence

- Each check uses page one of [Apple’s public customer review feed](https://itunes.apple.com/us/rss/customerreviews/page=1/id=284882215/sortby=mostrecent/json) for the watch’s country and store ID. The sample includes up to 50 distinct written reviews updated in the last 30 UTC calendar days, including today. Popular listings may only show a small fraction of that period.
- The denominator includes reviews at all star levels. Loot scans titles and text of one-, two- and three-star reviews locally for English terms about sync and backups, stability, pricing, account access, difficult workflows and ads. Each review counts once per topic and may mention several. Keyword matches can miss other languages or mistake positive comments for complaints. Reviewers are a self-selected sample.
- Three mentions on one competitor surface an idea. Two mentions on your own listing in the same product and country flag it as shared. Shared topics come first, then larger competitor counts. Only the strongest example on each side is shown for each topic. Review coverage lists every eligible watch with its own sample, date and counts. A missing shared flag can reflect sparse evidence.
- The watch must be an Apple listing linked to a product, marked as your own or a competitor. Inspiration, unassigned listings and Google Play are excluded. These public samples are separate from the private **Reviews** dashboard. No AI provider is involved.

## Collection and privacy

The server checks on startup and hourly for listings due for a daily sample. It sends the validated public Apple ID and storefront to Apple. It spaces requests four seconds apart and processes up to 60 distinct feeds per pass. The public feed can change or be unavailable. A failed check is retried the following UTC day. A retained sample is excluded from ideas after a failed check or when older than yesterday. No current sample is different from a current sample with zero written reviews.

Only the latest counts, topic totals and check dates are stored per watch. A successful sample replaces the previous one to avoid double counting. The collector discards text, review IDs and reviewer details. Deleting or replacing a watch removes its sample. Reassigning the related product moves its evidence. Demo mode uses local fictional examples and makes no requests to Apple.

`GET /api/radar/reviews?app=...` serves the stored report for a product. Omit `app` for all products. Reading the report does not trigger a store request.
