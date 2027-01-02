# Google Play bulk reports

Loot uses the existing [Play reporting bucket configuration](../stores.md#google-play-polling-every-6-hours) and the Cloud Storage read-only scope. No SDK, app update or new credentials are required. Access depends on the existing Play Console account permissions for bulk reports and financial data. An empty listing alone does not prove access to individual reports.

## Money

* Estimated sales contain gross buyer charges in the currency of sale. The charged date is the date in the sales CSV. Google documents this field in UTC.
* Monthly earnings contain signed merchant-currency entries. Loot groups each file by package, Pacific transaction date, merchant currency and transaction type. The report month can differ from the transaction month. Add signed charges, refunds, fees, tax, rebills, reversals and adjustments within a currency to get reported proceeds. Keep estimated sales separate. Matching by order or calendar day can fail for non-order adjustments, currency conversions and different reporting clocks.
* The report normally arrives by the fifth of the following month. Payout can follow weeks later. Loot does not infer a payment date, bank deposit or confirmed settlement from these reports.
* An unassigned account-level fee belongs to `googleplay-unallocated`. A package allowlist excludes these lines, so a scoped sum may differ from the account total. Loot does not distribute fees among apps.
* The poller reads `earnings/earnings_YYYYMM.zip` and independently tracks additional files with an underscore or hyphen suffix. It initially reads the configured backfill window, always including the previous month for earnings. On upgrade Loot also reconciles months with existing Play sales in the ledger, then checks imported statements for corrections. Increase `backfill_months` to import older months.
* A changed object replaces that object's active entries, preserving superseded earnings for audit. An invalid, missing or empty file leaves the previous data in place. A separate adjustment file contributes only its own signed amounts. Loot keeps no order identifiers or buyer address in these snapshots.

## Store listing performance

Under `stats/store_performance/`, the monthly `country` and `traffic_source` files describe overlapping visitors. Choose one breakdown. Never add the two. Summing daily visitors can count the same person on multiple days. A listing visitor is eligible if they did not already have the app on another device. An acquisition is a qualifying visitor who installed it. Neither is a measure of in-app activation.

Loot stores Google's conversion fraction alongside acquisitions and visitors. A missing rate stays unavailable, even if the two counts are present. A measured zero remains zero. Traffic records preserve search term, UTM source and UTM campaign where reported. Google can group low-volume values into **Other**. The count remains a measured group total, with no attribution to specific campaigns or terms. Bulk statistics may lag three to seven days.

See Google's [monthly export formats and reporting schedule](https://support.google.com/googleplay/android-developer/answer/6135870?hl=en).
