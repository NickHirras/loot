# Store and subscription setup

### RevenueCat (webhook, real time)

Set a secret in your config (or `LOOT_REVENUECAT_SECRET`):

```yaml
sources:
  revenuecat:
    enabled: true
    secret: "choose-a-long-random-string"
```

Then in the RevenueCat dashboard go to **Project settings → Integrations → Webhooks** and add:

- **URL**: `https://your-loot-host/hooks/revenuecat`
- **Authorization header**: `Bearer choose-a-long-random-string`

Loot handles `INITIAL_PURCHASE`, `RENEWAL`, `NON_RENEWING_PURCHASE`, `CANCELLATION`, `UNCANCELLATION`, `BILLING_ISSUE`, `EXPIRATION`, `PRODUCT_CHANGE` and `TEST`. Unknown event types are still recorded rather than dropped, so a new RevenueCat event type will not go missing.

Test it without waiting for a real sale:

```bash
curl -X POST http://localhost:8080/hooks/revenuecat \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer choose-a-long-random-string' \
  -d '{
    "api_version": "1.0",
    "event": {
      "id": "evt-test-001",
      "type": "INITIAL_PURCHASE",
      "app_id": "app_indie_1",
      "app_user_id": "user-777",
      "product_id": "pro_annual",
      "period_type": "ANNUAL",
      "price": 29.99,
      "currency": "USD",
      "country_code": "JP",
      "store": "APP_STORE",
      "environment": "PRODUCTION",
      "event_timestamp_ms": 1755500000000,
      "transaction_id": "txn-777"
    }
  }'
```

```json
{"dedupe_key":"rc:evt-test-001","kind":"purchase","ok":true}
```

Send it twice. RevenueCat retries deliveries, so Loot keys every event on `rc:<event.id>`: the second POST still returns `200`, but no second event and no second drop are created. Watch `/api/drops` to confirm.

### Flathub (polling, hourly)

```yaml
sources:
  flathub:
    apps:
      - org.gnome.Calculator
      - org.example.YourApp
    backfill_days: 7
```

Loot polls `https://flathub.org/api/v2/stats/{app_id}` once an hour and, for each app and each **completed** day (today is still accumulating, so it is never emitted; its count would be frozen at a partial value), stores a silent `install` row (`flathub:<app>:<date>`) and mints one chest-bound `installs_day` drop (`flathub:installs_day:<app>:<date>`). That is the same shape as Google Play, so a day's installs land in that day's chest instead of the live feed. Re-polling is free.

`backfill_days` limits what the *first* poll emits. The API returns roughly 180 days of history, and replaying all of it would bury you in drops; the default of 7 gives the feed some history and gives the "best day ever" rule a baseline to beat. Set it to `0` to emit nothing on the first run and only report days from here on. For a one-off bootstrap from a specific date:

```bash
./bin/loot serve --since 2026-01-01
```

The Flathub API also returns `installs_per_country`, but those figures are cumulative and carry no dates, so they cannot be turned into events without double counting. Flathub installs therefore sail with the Hearth's [fleet](#the-capital-and-the-fleet), not with any settlement.

### App Store Connect (polling, hourly)

The App Store source reads Apple's own Sales and Trends reports, so its figures are settled developer proceeds rather than estimates.

**1. Create an API key.** In App Store Connect go to **Users and Access → Integrations → App Store Connect API**, stay on **Team Keys**, and generate a key with the **Sales and Reports** role (older accounts show this role as **Sales**; Finance and Admin also work). Download the `AuthKey_<KEY_ID>.p8` file (Apple lets you download it exactly once) and note the **Key ID** and the **Issuer ID** shown at the top of the same page.

**2. Find your vendor number.** It is on **Payments and Financial Reports**, beside your legal entity name: an eight digit number, usually starting with `8`. It is not your team ID and not your Apple ID.

**3. Point Loot at both.**

```yaml
sources:
  appstore:
    key_id: "2X9R4HXF34"
    issuer_id: "11111111-2222-3333-4444-555555555555"
    private_key_path: "/etc/loot/AuthKey_2X9R4HXF34.p8"
    vendor_number: "80123456"
    apps: []            # optional: only these Apple IDs (the numeric app ids)
    backfill_days: 30
```

The section counts as *configured* only when `key_id`, `issuer_id`, `private_key_path` and `vendor_number` are all set, and Loot checks that the `.p8` exists at startup rather than at the first poll.

Every field also has an environment override (`LOOT_APPSTORE_KEY_ID`, `LOOT_APPSTORE_ISSUER_ID`, `LOOT_APPSTORE_PRIVATE_KEY_PATH`, `LOOT_APPSTORE_VENDOR_NUMBER`, `LOOT_APPSTORE_APPS`, `LOOT_APPSTORE_BACKFILL_DAYS`), so a container needs no config file. Keep the `.p8` mounted read-only; it is a credential for your whole team's sales data.

Then check it before you wait an hour for the first poll:

```bash
./bin/loot check
```

```
✓ appstore     vendor 80123456
```

`check` signs a real ES256 token (no JWT library, just `crypto/ecdsa` and 40 lines) and asks Apple for a real report. A wrong key, issuer or vendor number fails immediately with Apple's own explanation; a day Apple has not published yet counts as a pass, because it proves the credentials were accepted.

**What it reads.** Two daily reports, both keyed on a **Pacific** calendar day:

| report | version | what Loot takes from it |
|---|---|---|
| `SALES` / `SUMMARY` | `1_1` | every unit sold, refunded or downloaded |
| `SUBSCRIPTION` / `SUMMARY` | `1_3` | how many subscriptions were active that day |

Loot polls hourly and walks forward one day at a time, oldest first. Apple publishes a day's report a few hours after that day closes in Pacific time (usually between 05:00 and 08:00 PT), and until then the endpoint answers `404`. That is **not** an error and never lights up `last_error`: the cursor simply stays put and the next poll tries again. Columns are addressed by name rather than by position, so Apple inserting a column (it does) cannot silently shift every value one place to the left.

**What it emits.** One **silent ledger row event** per report row (`sale`, `iap`, `subscription`, `refund` or `download`), carrying that row's country, units and developer proceeds in the row's own proceeds currency. Update rows are counted but never emitted; an update is not a sale. On top of those sits one **`sales_day` summary per app per day**, whose drop goes into that day's chest.

The first poll backfills `backfill_days` (30 by default) of history. Those days land as chests, not as a live-feed flood: one chest per day, oldest first, each opening into its own cascade. Set it lower if you would rather not spend an evening opening chests; `loot serve --since 2026-01-01` overrides it once for a one-off bootstrap.

Because Apple pays euros for the euro zone and yen for Japan, one day usually contains several proceeds currencies. Each row keeps its own currency and the vault converts every one of them into your `display_currency`, so revenue is always right. The single-currency `sales_day` headline reports the day's **dominant** proceeds currency and marks itself `proceeds_mixed`, with the full split in `payload.by_currency`.

Subscription counts arrive as one `subscription_snapshot` event per app per day, which is what the vault's `subscriptions.active` reads. An account with no subscriptions has no such report; after a few 404s Loot stops asking, and looks again a week later in case that changed.

### Google Play (polling, every 6 hours)

Play has no sales API. It writes its reports as files into a private Cloud Storage bucket that belongs to your developer account, and a service account with read access is how anything else gets at them. Setting it up is three steps in two consoles.

**1. Make a service account.** In the [Google Cloud console](https://console.cloud.google.com/iam-admin/serviceaccounts), pick or create any project, create a service account (no project roles are needed, since the grant that matters is the Play one), then open it, go to **Keys → Add key → Create new key → JSON**, and save the file somewhere Loot can read it. That file is a credential: `chmod 600` it and keep it out of your repo.

**2. Grant it access in Play Console.** Go to **Play Console → Users and permissions → Invite new users** and invite the service account's email address (the long `…@….iam.gserviceaccount.com` one from the key file). Under **Account permissions**, tick:

- **View app information and download bulk reports**: the statistics files
- **View financial data, orders, and cancellation survey responses**: the sales files

Play can take up to 24 hours to propagate a new grant to the bucket, so a `403` right after inviting is usually patience rather than a mistake.

**3. Find the bucket id.** **Play Console → Download reports → Statistics**, then **Copy Cloud Storage URI**. It looks like `gs://pubsite_prod_rev_01234567890`. Loot accepts it with or without the `gs://` prefix.

```yaml
sources:
  googleplay:
    service_account_json_path: "/etc/loot/play-reports.json"
    bucket: "pubsite_prod_rev_01234567890"
    packages: []          # optional: only these package names
    backfill_months: 2
```

The section counts as *configured* only when both `service_account_json_path` and `bucket` are set, and Loot checks that the key file exists at startup rather than at the first poll.

Then check it before you wait six hours to find out:

```bash
./bin/loot check
```

```
✓ googleplay   bucket pubsite_prod_rev_01234567890
```

A failure says which of the two things went wrong: a `403` prints the exact Play Console permissions to tick, a `404` prints where the bucket id comes from.

**What Loot reads.** See [Google Play bulk reports](sources/googleplay.md) for the file formats, timing and correction rules.

| file | becomes |
|---|---|
| `earnings/earnings_YYYYMM.zip` | signed merchant proceeds, including fees, refunds and adjustments |
| `stats/store_performance/` | separate country and traffic breakdowns of listing visitors and acquisitions |
| `sales/salesreport_YYYYMM.zip` | one **silent ledger row** per order line (`sale`, `iap`, `subscription` or `refund`), plus one `sales_day` chest summary per app per day |
| `stats/installs/installs_<package>_YYYYMM_overview.csv` | silent `install` and `active_devices` counters, plus one `installs_day` chest drop per day |
| `stats/installs/installs_<package>_YYYYMM_country.csv` | silent per-country `install` events, which is what founds **settlements** |

The other statistics dimensions (device, os_version, carrier, language, app_version…) are ignored. Buyer city, state and postal code are columns of the sales report and are deliberately never stored.

> [!IMPORTANT]
> **Estimated sales are gross.** Loot counts purchases and refunds from sales rows. Revenue excludes their gross charges, including historical rows, and uses the monthly earnings report for Play proceeds. A missing statement leaves proceeds unknown. Neither Apple's provisional developer proceeds nor Play's merchant amounts confirm a bank payout.

Because the current month's file is still being rewritten and late rows genuinely arrive, a day only gets its `sales_day` summary once it is older than yesterday in Pacific Time (the timezone Play states financial reports in; statistics are UTC). Rows for an unsettled day are still stored the moment they appear (the vault sums rows, not summaries). They just do not mint a chest yet. If a row for an already-summarized day turns up later, it is stored and the summary is *not* re-emitted, so a day can never be counted twice.

The first poll reads `backfill_months` months (the current one and last, by default) and turns every settled day in them into a chest. That is roughly six weeks of history waiting to be opened, and it gives the "best day ever" rules a baseline to beat. Afterwards each poll re-lists the bucket but only downloads a file whose `md5Hash` has changed, so unchanged files need no download.
