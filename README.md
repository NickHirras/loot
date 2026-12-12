<div align="center">

# ◆ Loot

**A self-hosted business brief for independent developers.**

[![CI](https://github.com/NickHirras/loot/actions/workflows/ci.yml/badge.svg)](https://github.com/NickHirras/loot/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/NickHirras/loot)](https://github.com/NickHirras/loot/releases/latest)
[![Container](https://img.shields.io/badge/ghcr.io-loot-a855f7)](https://github.com/NickHirras/loot/pkgs/container/loot)
[![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

</div>

Your revenue went up. Did every app grow, or did one strong app cover a decline somewhere else? Loot shows which products moved the total, flags the changes worth investigating and suggests a next step.

[![Loot's demo briefing shows the products behind revenue growth, priority checks and the 30-day outlook](docs/screenshots/overview.png)](docs/screenshots/overview.png)

Loot runs as a single Go binary with an embedded Svelte dashboard and a local SQLite database. The brief, forecasts and alerts work without a language model. There is no Loot account, subscription or telemetry.

[Try the demo](#try-the-demo) · [Set up your business](#set-up-your-business) · [Watch competitors](#watch-competitors-with-radar) · [Connect an agent](#ask-loot) · [Developer guide](#development)

## Try the demo

The screenshots show the current `main` branch. To try the latest changes before the next numbered release, run the development image on your own machine.

```bash
docker run --rm -p 127.0.0.1:8080:8080 -e LOOT_DEMO=1 ghcr.io/nickhirras/loot:edge
```

Alternatively, download a [release binary](https://github.com/NickHirras/loot/releases/latest) and run `loot serve --demo --listen 127.0.0.1:8080`. Open [localhost:8080](http://localhost:8080).

The demo generates four months of activity for three fictional apps and a creator. All screenshots here use that data. The demo uses a separate `demo.db`, registers no live sources and disables external model calls and store lookups.

1. In **Overview**, open **Can I trust these numbers?** to check reporting coverage. Expand a recommendation. Follow its evidence or choose **Plan a test**.
2. In **Apps**, compare Lumen Notes with Orbit Weather. Choose **Usage and retention** to see how many people reached a milestone, used a feature and returned.
3. In **Marketing**, compare the cost of a first-time payer with the cost of an ad platform result. In **Audience**, find the account gaining the most followers.
4. In **Radar**, compare the public ratings of Sunbeam Journal and Lumen Notes.
5. In **Plan**, change the projection to 90 days. Move the slider, then check the results of a past experiment.
6. In **Ask Loot**, choose a question and preview the evidence you could give an agent.

## Read the brief

Loot compares two four-week periods, each with the same mix of weekdays. It excludes today and allows for reporting delays. **Reporting notes** explains gaps and date changes. Missing data stays unknown. The pace calculator extends the last four weeks of receipts. With eight complete weeks and enough variation, **Plan** also shows a likely range for 30, 90 or 365 days. The range assumes the pattern continues. If sales are occasional, **Plan** lets you test what the pace would be if blank days meant zero sales.

<table>
<tr>
<td width="50%"><a href="docs/screenshots/apps.png"><img src="docs/screenshots/apps.png" alt="App revenue, units, subscriptions and day-seven retention"></a><br><b>Apps</b> · See which products gained ground and whether new users returned.</td>
<td width="50%"><a href="docs/screenshots/plan.png"><img src="docs/screenshots/plan.png" alt="Revenue scenario, recorded costs and business timeline"></a><br><b>Plan</b> · Explore scenarios and see how revenue changed after a release or experiment.</td>
</tr>
<tr>
<td><a href="docs/screenshots/brand.png"><img src="docs/screenshots/brand.png" alt="Audience growth across social accounts"></a><br><b>Audience</b> · Check net follows, reach, watch time, monetization and standout posts.</td>
<td><a href="docs/screenshots/road.png"><img src="docs/screenshots/road.png" alt="Cost per result across tracked ads"></a><br><b>Marketing</b> · Compare ad costs and check tracking before changing your budget.</td>
</tr>
</table>

### Connect the evidence

| Question | What Loot can show | What to connect |
| --- | --- | --- |
| Do new users stick around? | Matched activity changes, activation, day-seven retention, feature use and inactivity | [Product analytics](docs/product-health.md) from existing sources, optional GA4 feature events and daily app aggregates |
| How much recurring revenue might I lose? | MRR, ARR, observed trial outcomes, paid subscription churn and upcoming renewals at risk | [Subscription health](docs/subscription-health.md) from RevenueCat overview and lifecycle events |
| Which ads and posts brought paying customers? | First payments and cost per payer when spend and outcomes match | [First-payment exports](docs/acquisition.md) from a backend that can link a payment to its source |
| Did a change help? | Before and after results for revenue, units, refunds or daily active users, with warnings for missing days and overlapping changes | [Plan](docs/brief.md#plan-and-the-business-timeline) uses reported data and can import GitHub releases |

[![Money shows monthly recurring revenue and upcoming renewals at risk on synthetic data](docs/screenshots/vault.png)](docs/screenshots/vault.png)

Connect each feed once. Loot never treats a store button tap as a purchase, infers retention from download totals or assumes that a missing report means zero. See [how the brief works](docs/brief.md) and [how the marketing funnel works](docs/funnel.md).

## Watch competitors with Radar

[![Radar compares weekly gains in public ratings and marks a new release](docs/screenshots/radar.png)](docs/screenshots/radar.png)

Choose **Radar → Add to Radar** and paste an Apple App Store or Google Play link. Loot detects the store and checks the listing daily. Add your own listing in the same store and country for a direct comparison. Radar flags country mismatches as soon as you paste a link and on existing watches. Review the proposed change or keep both countries. Changing a storefront requires confirmation and starts a fresh history.

Watches start in alphabetical order. Search by name, product or country. Filter to unassigned watches, storefront mismatches or lookup failures. Use **By product** to put your own listing first in each group, or sort by weekly gains or total ratings. **Details** opens the trend and its evidence.

Loot tracks public rating counts, stars and download price where available. Apple listings also include version changes. Once it has observations on three weekly boundaries it can flag acceleration. A jump in ratings tells you where to look. Competitor sales, installs and profit remain unknown.

Google Play tracking relies on public listing metadata, which can change. **Market changes** opens Ask Loot with a question about the latest ratings trends. See [Radar setup and limitations](docs/radar.md).

## Ask Loot

[![Ask Loot shows optional evidence controls and a preview step](docs/screenshots/ask.png)](docs/screenshots/ask.png)

Choose the workflow that fits your setup.

- **Copy a prompt.** Pick a question, choose the evidence, preview it and copy it to a trusted agent. No model configuration required.
- **Connect an agent.** Run `loot mcp` through a compatible client. Start with `loot_brief`, then use `loot_plan`, `loot_radar` or `loot_social` for more detail. The server defaults to read-only tools. [MCP configuration](docs/api.md#3-ai-agents-via-mcp-loot-mcp)
- **Get answers in the app.** Configure a running Ollama or OpenAI-compatible model server, including a compatible llama.cpp server. Review the prompt before sending. Remote endpoints require HTTPS and explicit opt-in. [Provider setup and privacy controls](docs/ai.md)

The prompt can include business notes and review excerpts. Inspect it before sharing. Model answers are suggestions. Loot gives the model no tools to publish posts, modify campaigns or change your business.

## Set up your business

Start with one reporting source. Add billing, audience and ad integrations as you need them. The dashboard and API are open by default. **Keep Loot private until you configure [login and API access](docs/api.md#1-authentication-website-login--scoped-api-tokens).** Protect public deployments with TLS and keep development mode off.

### Binary or source

[Release archives](https://github.com/NickHirras/loot/releases/latest) include the dashboard, executables for Linux and macOS on Intel and ARM, Windows x64, and checksums. To build from source, install the Go version in [go.mod](go.mod), Node.js 26, npm and Make.

```bash
git clone https://github.com/NickHirras/loot.git
cd loot
make build
cp configs/loot.example.yaml loot.yaml
# Edit loot.yaml and configure your sources before the next two commands.
./bin/loot check --config loot.yaml
./bin/loot serve --config loot.yaml --listen 127.0.0.1:8080
```

Use the [example configuration](configs/loot.example.yaml) as your reference. Store credentials in protected files outside version control. Group the different store and billing names for the same product using [app mappings](docs/apps.md).

### Docker with persistent storage

Save your configuration as `loot.yaml` in a private configuration directory. Place credential files there and use their container paths under `/etc/loot`. The container runs as a non-root user that needs read access to those files and write access to the data volume.

```bash
docker volume create loot-data
docker run -d --name loot --restart unless-stopped \
  -p 127.0.0.1:8080:8080 \
  -v loot-data:/data \
  -v "$HOME/.config/loot:/etc/loot:ro" \
  ghcr.io/nickhirras/loot:0.8.5 serve --config /etc/loot/loot.yaml
```

The image supports Linux amd64 and arm64. Pin a version for predictable upgrades. Back up the SQLite database with its online backup API or stop Loot before copying the data directory. Keep configuration and credentials in a separate private backup. Reuse the data volume when replacing the container. Check `/api/healthz` and source status after restarting.

### Connect sources

| What you want to understand | Setup guides |
| --- | --- |
| Purchases, subscriptions and installs | [App Store Connect, Google Play, RevenueCat and Flathub](docs/stores.md), [Microsoft Store](docs/sources/microsoftstore.md), [Snapcraft](docs/sources/snapcraft.md) |
| Social growth and content | [YouTube](docs/sources/youtube.md), [Instagram](docs/sources/instagram.md), [Facebook](docs/sources/facebook.md), [X](docs/sources/x.md), [Threads](docs/sources/threads.md), [TikTok](docs/sources/tiktok.md) |
| Ads and traffic | [Meta Ads](docs/sources/metaads.md), [Cloudflare Analytics](docs/sources/cloudflareanalytics.md), [Funnel](docs/funnel.md) |
| Product activity | [Usage and MRR](docs/brief.md#sending-aggregate-product-usage-and-mrr), [GitHub](docs/sources/github.md), [Crash reporting](docs/sources/crashes.md), [Custom webhooks](docs/sources/webhook.md) |

## Keep the fun parts

**More** opens the live Feed, Hearth, Reviews, Quests and Codex. Open the daily chest for a recap of store activity. Use [Quests and Mysteries](docs/quests.md) to investigate unusual days, [Boss fights](docs/bosses.md) to track crash spikes and the [Codex](docs/codex.md) to revisit milestones.

[![Hearth in ambient mode on fictional data](docs/screenshots/ambient.png)](docs/screenshots/ambient.png)

Open `/#/ambient` on a second monitor for the live globe. Press Escape to return. The live event stream has its own URL at `/#/feed`. See the [feature reference](docs/features.md) for currencies, languages, settlement rules and customizable rarities.

## Development

```bash
make dev    # Go backend and Vite frontend
make ci     # vet, translation validation, type checks, tests and build
make help
```

The [CLI and API reference](docs/api.md) covers reporting, automation, authentication and MCP. The [screenshot script](docs/screenshots/capture.mjs) checks for demo mode before capturing. Use `--brief` for the briefing pages only.

See [Contributing](CONTRIBUTING.md) and [Security](SECURITY.md). Loot is free and open source under the [MIT license](LICENSE).
