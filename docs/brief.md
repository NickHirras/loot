# The founder brief

Overview starts with what changed and suggests up to three things to check. Open an action for the evidence and the next step. The brief works entirely from local data, with no model or outside network request. The dashboard, agent tools and optional Ask Loot feature use the same numbers.

## Reading the dates

`GET /api/brief` compares two adjacent 28-day periods. Both contain four of every weekday. Today is excluded because it is still changing. Dates are inclusive UTC business days.

The last day normally equals yesterday. If a ledger such as a store or creator platform runs up to three days behind yesterday, the whole comparison ends at the slowest recent report. Older feeds cannot keep the comparison frozen indefinitely. Select a product with `?app=Lumen%20Notes` to use its own reporting dates. The date range can change when you switch products. A product with no reports gets an empty brief.

- **Recorded revenue** follows the Vault ledger, including creator earnings where present. It nets signed refunds, excludes duplicate daily summaries and omits RevenueCat estimates. Check the relevant store report for fees, taxes and settlement rules. The result does not measure profit or recurring revenue.
- **Previous revenue** covers the four weeks immediately before that period. The eight weekly amounts run from oldest to newest. A store breakdown attributes changes arithmetically. It cannot tell you what caused them.
- **Coverage** counts days with ledger rows from every product and source pair seen in either period. An absent row can mean a quiet day or an unreported day. Loot shows the observed totals in either case. It only describes growth when both windows have full daily coverage. A product can qualify for a comparison even if the portfolio does not.
- **Pace** multiplies the latest four-week revenue by 30/28. It needs only the latest 28 days of daily coverage. It assumes conditions stay the same. A launch, promotion or unusual refund can distort it. Plan lets you vary that assumption.
- **Units and downloads** use Vault and store definitions. Units exclude downloads and refunds, but can include free trial or promotional transactions. Where a store reports dedicated install counts, those take precedence over the same store’s app sales. Downloads alone cannot establish engagement.
- **Active subscriptions** use recent store snapshots, with a 14-day freshness limit. RevenueCat purchases, renewals, cancellations and expirations count events recorded during the period. A cancellation can precede expiration, and a purchase can be nonrenewing. Neither number alone gives subscriber churn.
- **Ratings** reflect the latest store summaries as in Reviews. The low-review count covers written one- and two-star reviews in the current 28 days.
- **Social** combines follows across accounts. A person can follow multiple accounts. A growth comparison needs snapshots at both ends of each window for every account. Impression definitions can vary by network.
- **Advertising** shows platform spend in the display currency. A missing exchange rate hides spend. A spending ad with no tracking signal suppresses the combined conversion figure. A tracked result means the action configured for that platform, which can be a button tap. Store revenue cannot be attributed to those ads from this evidence.

## What makes an action appear

Recommendations are investigation prompts. Open stability issues, missing ad tracking and large revenue drops take priority over watch items and opportunities. A revenue decline needs at least 10 prior units and a fall of 10% or more. Larger absolute revenue changes are considered first. Refund alerts need at least five refunds, double the prior count, a rise of more than 50% in refunds per unit and at least ten units in each window.

Loot also checks for three or more low reviews, falling day-seven retention, rising landing-page costs and tracked spend with no conversions. The [marketing thresholds](funnel.md) apply to advertising. A quiet final week can merit investigation even when the rest of the month had conversions. A rise in net follows of at least 25% from a base of ten or more can prompt a content experiment.

No actions means none of the rules fired on the available data. Check coverage notes before drawing conclusions.

## Sending aggregate product usage and MRR

Use Apps to enter a daily report, or post a JSON object to `POST /api/usage`. Use the same [authentication](api.md) as other write operations. Use the canonical app name and a completed UTC day. Each request replaces that app’s report for that day, including the optional MRR snapshot. Include all counts when correcting a report.

```json
{
  "app": "Lumen Notes",
  "day": "2026-06-15",
  "active": 128,
  "activated": 14,
  "cohort": 20,
  "retained": 8,
  "mrr": 425.50,
  "currency": "USD"
}
```

- Count distinct active users on that day. Choose a meaningful first action for activation, such as saving a first note. Count each user once on their activation day. Loot needs only aggregate counts.
- The cohort consists of users who started exactly seven days earlier. Retained users are the members of that cohort who returned on the report day. For the example above, 8 of 20 returned, or 40%. A zero cohort has no rate.
- The brief sums retained users and divides by the sum of cohorts. This weights a large cohort more heavily than a small one. An action needs 28 daily reports and at least 100 cohort members in each period, with a drop of at least five percentage points. This threshold prompts a check and does not establish statistical significance.
- `mrr` is optional monthly recurring revenue from your subscription provider. Send a nonnegative amount in the display currency. Omit it or send null for no snapshot. Send zero for a real zero. A supplied currency must match the configured display currency. Loot never estimates MRR from total cash sales.
- Each product shows the latest MRR snapshot within 14 days of the period end. The comparison uses a snapshot exactly 28 days earlier. Portfolio MRR covers reporting products only, with the oldest contributing date shown. Previous MRR requires a matched snapshot for each included product. Historic entries in other currencies are excluded.

`GET /api/plan?app=Lumen%20Notes` includes the recent daily inputs. Reports after the brief’s closing date are stored and will enter its calculations as the window advances.

## Plan and the business timeline

Open **Plan** to adjust the daily revenue assumption over 30, 90 or 365 days. The slider changes the baseline once. A 10% increase projects 110% of the recent daily amount every day, without compounding. A separate subscription scenario takes net additions every 30 days. Neither scenario changes stored data.

For a sparse ledger, Overview shows the recorded totals with counts of days that had entries. A day with at least one entry can still be missing another store’s report. You can explicitly count missing entries as zero for a scenario in Plan. This applies to that view only. It never changes the automatic pace, recommendations, goal progress or data sent to a model. No scenario is offered without any ledger activity in the current period.

Choose **Add entry** to record a 30-day revenue goal, a one-off expense, an experiment, a release, business context or a note. The current app selector sets the scope. All-app context appears in every product's plan. A portfolio expense stays with the portfolio, so Loot never allocates shared costs arbitrarily.

- **Goal progress** compares current 30-day pace with the target. The date records your deadline. Loot does not assume revenue will grow to meet it.
- **After recorded costs** subtracts tracked ad spend and expenses dated inside the displayed period. Omit any cost already counted in the ledger or marketing report. Unreported costs and taxes can still affect profit.
- **Plan a test** opens a prefilled experiment. Edit the hypothesis and save it. For experiments and releases in the last 90 days, Loot compares the seven complete days before and after the change, skipping the day itself. Each contributing product and source needs rows on all 14 days. This comparison can highlight a change but cannot tell you what caused it. Edit the entry to record a result and mark it complete.

The timeline is available through the [API](api.md). Anyone with read access to Loot can read your business notes. Omit secrets and customer details.
