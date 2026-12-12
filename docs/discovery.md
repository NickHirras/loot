# Finding competitors in Radar

Add your public Apple App Store link to Radar, set its relationship to **My listing**, and choose a related product. Open **Radar → Discover** after the next check. If you track several products or countries, choose a listing there. Google Play watches remain on the watchlist but don't supply search or chart positions.

Select a search phrase or the category’s free chart to compare your listing and competitors in the same storefront. In the demo, Daybreak Diary moved from ninth to second for “daily journal.” Before deciding that an app is a direct competitor, open its listing and compare the problem it solves with yours. **Review & add** fills in the country-specific link and related product for you. Save to start tracking. Loot never enrolls a search result on its own. Demo mode uses fictional samples and keeps store links and additions disabled.

## Reading the positions

- Loot requests up to 50 results from the [Apple Search API](https://performance-partners.apple.com/search-api). It starts with up to three words from the public title, preferring text after a separator such as the colon in “Example: Daily Journal.” A second search can appear when a word or phrase recurs across public competitor titles or between those titles and your public listing. Search order can differ from what someone sees on their device.
- The chart comes from Apple’s public top-free feed for the primary category, for example [US Productivity](https://itunes.apple.com/us/rss/topfreeapplications/limit=50/genre=6007/json). Paid apps may be absent. A category neighbor may serve a different audience.
- An upward arrow means a better position. Loot compares the earliest and latest successful results for the **same request** in the last eight UTC dates. Look at both column dates to see the interval. A new phrase, category or country starts its own comparison.
- A dash for a position means the listing was absent from that sample. A missing observation never becomes a zero rank or an inferred change. A valid search can return fewer than 50 results.
- The three suggestions prioritize rises of at least five places, then the highest current positions. Loot excludes your own Apple apps and listings already watched for this product and country. Position is evidence of visibility in one sample. It cannot establish installs, sales or the reason for a change.

## Collection and privacy

The server checks on startup and hourly for outstanding requests, at most 24 new requests per pass, four seconds apart. Identical searches and charts are reused for the UTC day. The next daily pass retries failures. A failed check or a reading older than yesterday suspends recommendations. Existing watches without public metadata may need their next listing update first.

Only search phrases derived from public listing text, public category identifiers, country codes and fixed search options go to Apple. Private display names, product labels, revenue, notes and other business metrics stay local. Loot retains the ordered public app IDs and titles for eight UTC dates and prunes older samples on subsequent checks. Deleting or replacing a watch removes its history.

`GET /api/radar/discovery?app=...` returns the stored comparison for a product. Omit `app` for all products. Reading this endpoint never triggers an Apple request.
