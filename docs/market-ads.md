# Public ad messages in Radar

Open **Radar** and choose the ads view. Add an Apple App Store or Google Play listing as a competitor once. Loot uses its latest public title and country to build a [Meta Ad Library](https://www.facebook.com/ads/library/) search. After upgrading, an existing watch may need its next successful store check to get a title. Opening the library link shares the search with Meta.

## Turn on automatic checks

Checks are off by default. To opt in, use [SerpApi’s Meta Ad Library API](https://serpapi.com/meta-ad-library-api), a third-party service. Review its terms and your account’s search allowance first. The service may charge for requests.

Set both environment variables on the **Loot server**, then restart it.

| Variable | Value |
| --- | --- |
| `LOOT_RADAR_SERPAPI_KEY` | Your SerpApi key, injected through your server’s secret manager |
| `LOOT_RADAR_ADS_DAILY_LIMIT` | Whole number from 1 to 100. This is the maximum number of search attempts across the entire Loot database per UTC day. |

For example, a limit of 4 permits at most 124 attempts in a 31-day month. Searches rotate through competitors, starting with the least recently checked. The same phrase and country share one request per day across matching watches. Each attempt uses one local slot even if it fails. Reloading a page only reads the database. Check dates on each card to see the last successful sample and any later lookup error.

Removing either variable and restarting stops future automatic requests. Saved samples stay available until you delete or replace the watch. The demo uses fictional ads and never calls SerpApi.

## What leaves Loot

Enabling both settings lets Loot send a phrase from every watched competitor’s public listing title and its two-letter country to SerpApi. The phrase usually stops before a separator such as a colon or spaced dash. Review the phrase displayed on each card before opting in. Private product assignments, custom display names, notes and financial metrics stay local. SerpApi receives the key in the HTTPS query string. Keep it out of source control and avoid recording outbound URLs in proxy or tracing logs.

## Read the evidence

- Loot requests the first page of active ads for the exact phrase, sorted by most recent. The provider returns up to 30 per page. Generic names may match unrelated advertisers. Verify the page and original ad before acting.
- **Message changed** means the same Meta library ID had a different headline, body excerpt or call to action in the previous successful sample. Dynamic ads can return different variants. **New to sample** simply means the ID was absent from that earlier page. The first check establishes a baseline.
- Loot retains the two latest successful samples per watch, including a short text preview, format, page name, reported start date and library ID. The search resets when its phrase changes. Loot links to the original creative instead of embedding remote media.
- An empty sample cannot rule out advertising. These matches give no reliable measure of spend, conversions or profitability. Treat a new promise as a hypothesis. For example, test a simpler benefit in one of your own ads and compare revenue at equal spend.
- For account errors, check the key, remaining quota and rate limits. Other lookup failures leave the last successful sample intact. See [SerpApi’s response codes](https://serpapi.com/api-status-and-error-codes).
