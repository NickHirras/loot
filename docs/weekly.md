# Weekly review

Open **Weekly review** on Overview for a quick recap, then select **Open weekly review** for the full report. The app selector switches between an individual product and the portfolio. Use **Open Plan** to act on a recommendation. **Ask Loot** prepares a question for those exact dates and the selected product. Review its evidence before sending anything to a model. Include Plan there if you want advice about your existing goals and experiments.

Loot calculates the review locally from your connected sources. No model, API key or weekly data entry is required. Every Monday at 00:00 UTC the comparison advances to the newly completed Monday–Sunday week and the seven days immediately before it. For example, on Wednesday, December 9, the review covers November 30–December 6, compared with November 23–29. The four-week brief on Overview can end on a different day. The review uses fixed dates and updates when late reports arrive.

## What to read first

1. **Read the headline and check reporting gaps.** A partial ledger can tell you how much has been recorded. It cannot establish how much revenue grew or fell.
2. **Choose one of the ranked priorities.** Loot suggests up to three actions. Examples include checking an ad link when conversion tracking is incomplete, investigating a rise in refunds or testing a simpler first-use flow after a retention decline. Treat these as leads to investigate.
3. **Check the evidence.** Revenue, engagement, subscriptions, reviews, audience and advertising appear when supported by reports. The largest app movement comes from products with comparable data, so it can still be available when the portfolio comparison is incomplete.
4. **Compare results with Plan.** Active revenue goals, the latest open business context for each product or the portfolio, and newly measurable experiments inform the next steps. The review recognizes broad focus areas such as retention or subscriptions from English keywords in the context title and note.

## Comparison rules

- **Revenue and refunds** use the same ledger as Money. Every product and store pair seen in the two weeks must report all 14 days to support a trend. Missing rows can reflect quiet trading, a new product or reporting delay. Downloads are counts reported for the week.
- **Active users** are the mean of daily totals for apps reporting usage. Each reporting app must cover all 14 days. Someone using two apps can count in each. Seven-day retention divides returning users by the eligible cohort, with at least 20 eligible users in each week.
- **Active subscriptions** compare Sunday snapshots only when the same apps and feeds are present at both boundaries. **Audience growth** requires follower counts on three consecutive Sundays.
- **Ads** report spend in the display currency. Missing exchange rates or reports ending early suppress spend. Untracked conversions stay unknown. Platform conversions can differ from first payments and cannot establish profit.
- **Goals** compare a 30-day target to the revenue pace over 28 complete days ending Sunday, in the same currency. This is a run rate, not cumulative revenue earned toward the target. Goals reflect the current open commitments in Plan, which can change after the week closes.
- **Experiments** appear when their seventh complete post-change day falls in the review week. Checks use the selected metric over the seven full days on either side of the change, excluding the change date. Missing reports make the check inconclusive. Overlapping releases and experiments are flagged. A before-and-after result cannot prove causation.

The report is available at `GET /api/weekly`. Add `?app=...` for one product. The response contains the two inclusive date ranges, headline, outcomes, reporting gaps, priorities, goal progress, context titles and experiment checks. Treat the response as private business data.
