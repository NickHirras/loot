# Inbox and notifications

Open **Inbox → Updates → Delivery settings**. Pick which updates you want, choose your time zone and save. This is one shared inbox across every app. Opening a report marks its update as read and takes you to the relevant app when available. Reading an update does not approve a proposal. The header badge combines unread updates and pending proposals.

Updates stay in Loot by default. They are generated from the same local reports you can inspect in the dashboard. No AI account is required. Loot stores each update for 90 days. The text reflects the information available at the time. Opening a report shows the latest data, which can include corrections.

## What arrives

| Update | Timing | What to expect |
| --- | --- | --- |
| Morning brief | Daily at 08:00 UTC by default | A summary of four weeks, the dates covered and a suggested next step when available |
| Weekly review | Monday at the same time by default | A headline and up to three priorities for the last completed Monday–Sunday UTC week, when data is available |
| Health alert | Up to one per local day | A concern from Overview, such as a decline in comparable revenue, lost ad tracking or a source error |
| Competitor movement | Up to one per local day | A watched competitor’s ratings accelerated over two consecutive seven-day periods |
| Market discovery | Up to one per local day | An unwatched app climbed at least five positions between two observations of the same Apple search or category chart in the past week |

The **Competitor movement** switch controls both Radar updates. Health and Radar checks run at startup and every 15 minutes using the latest local observations. The same issue has a seven-day cooldown. Open Radar or Overview for the full list.

Schedules use the time zone saved in Delivery settings. Report dates stay in UTC. Loot checks the schedule once per minute while the server is running. If Monday morning arrives locally before Sunday ends in UTC, the weekly update waits for that last day to close. A repeated clock hour produces one update. Starting after the scheduled time catches up that day only. For reliable delivery on serverless platforms, keep an instance running with CPU available between requests.

Demo mode creates sample updates immediately and never posts to a webhook.

## Optional HTTPS delivery

1. Create a [Slack incoming webhook](https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks/) for a private channel, or use a compatible endpoint that accepts JSON with a `text` field.
2. Inject its secret HTTPS URL into the server as `LOOT_INBOX_WEBHOOK_URL`. Keep the URL out of source control, client-side configuration and proxy logs. Restart Loot.
3. Open **Inbox → Delivery settings**, enable **Forward new messages** and save. Only updates created after that point are eligible. Existing messages and proposals stay local.

By default the destination receives only a notice such as “Loot · Morning brief available. Open Inbox to review.” To include actual titles and details, set `LOOT_INBOX_WEBHOOK_DETAILS=1`, restart and enable forwarding again. **Details can include revenue, app names, competitor names and other business metrics.** Choose an audience that may see them.

Changing the URL or disclosure level requires enabling forwarding again. Loot stores a fingerprint to bind consent and pending deliveries to that configuration. It never returns the URL to the dashboard. Turn forwarding off in Delivery settings to cancel queued posts. A request already in flight can still complete. Removing the URL and restarting also stops delivery.

### Delivery status

Loot attempts one queued post per minute. It accepts any 2xx response and refuses redirects. Network failures, rate limits and server errors get up to two retries, after five and thirty minutes, with longer numeric Retry-After delays respected. Undelivered posts expire after 24 hours.

The inbox shows queued, sent or failed status. For failures check the endpoint, permissions, rate limit and server connectivity. A timeout can happen after a receiver accepts the message. Custom receivers can deduplicate retries using the stable `X-Loot-Notification-ID` header within a single Loot database.
