<script lang="ts">
  import { m } from '../paraglide/messages'
  import { getJSON } from './api'
  import { dayLabel } from './types'
  import { experimentLink, reviewGoal, reviewIdea, reviewTheme, type ReviewOpportunity } from './marketReviews'

  let { app, demo }: { app: string; demo: boolean } = $props()
  type Listing = {
    id: string
    name: string
    url: string
    role: 'own' | 'competitor'
    app: string
    country: string
    day: string
    attempted: string
    total: number
    low: number
    themes: Record<string, number>
  }
  type Report = { day: string; opportunities: ReviewOpportunity[]; listings: Listing[] }
  let report = $state<Report>()
  let retry = $state(0)
  let failed = $state(false)
  const oldest = $derived(report ? Date.parse(report.day) - 86400000 : 0)
  const current = (l: Listing) => l.day === l.attempted && Date.parse(l.day) >= oldest

  $effect(() => {
    void retry
    failed = false
    report = undefined
    let active = true
    void getJSON<Report>('/api/radar/reviews?app=' + encodeURIComponent(app)).then((data) => {
      if (active) report = data
    }).catch(() => {
      if (active) failed = true
    })
    return () => { active = false }
  })
</script>

{#snippet idea(o: ReviewOpportunity)}
  <article>
    <div class="row">
      <small>{o.app} · {o.country}</small>
      <span class:shared={!!o.own}>{o.own ? m.radar_themes_shared() : m.radar_themes_peer()}</span>
    </div>
    <h3>{reviewTheme(o.theme)}</h3>
    <div class="samples">
      {#each o.own ? [o.peer, o.own] : [o.peer] as r}
        <div>
          <strong>{m.radar_themes_evidence({ count: r.count, total: r.total })}</strong>
          {r.name}
          <small>{dayLabel(r.day, true)}</small>
        </div>
      {/each}
    </div>
    <small>{m.radar_themes_evidence_hint()}</small>
    <div class="experiment">
      <b>{m.radar_themes_try()}</b>
      <p>{reviewIdea(o.theme)} {reviewGoal(o.theme)}</p>
      <a href={experimentLink(o)}>{m.radar_themes_experiment()} →</a>
    </div>
  </article>
{/snippet}

<section>
  <h2>{m.radar_themes_heading()}</h2>
  <p>{m.radar_themes_explain()}</p>
  <details>
    <summary>{m.radar_themes_method()}</summary>
    <p>{m.radar_themes_rules()}</p>
    <p>{m.radar_themes_limits()}</p>
  </details>
  {#if failed}
    <p role="alert">{m.radar_error()} <button onclick={() => retry++}>{m.radar_retry()}</button></p>
  {:else if !report}
    <p role="status">{m.radar_wait()}</p>
  {:else}
    {@const opportunities = report.opportunities}
    {#if !report.listings.some((l) => l.role === 'competitor')}
      <article>{m.radar_themes_setup()}</article>
    {:else if !opportunities.length}
      <article>{report.listings.some((l) => l.role === 'competitor' && current(l))
        ? m.radar_themes_quiet() : m.radar_themes_waiting()}</article>
    {:else}
      {#each opportunities.slice(0, 3) as o}
        {@render idea(o)}
      {/each}
      {#if opportunities.length > 3}
        <details>
          <summary>{m.radar_themes_more({ count: opportunities.length - 3 })}</summary>
          {#each opportunities.slice(3) as o}
            {@render idea(o)}
          {/each}
        </details>
      {/if}
    {/if}
    <h3>{m.radar_themes_coverage()} · {report.listings.length}</h3>
    <small>{m.radar_themes_platforms()}</small>
    {#each report.listings as l}
      <div class="listing">
        <div>
          <b>{l.name}</b>
          <small>{l.app} · {l.country} · {l.role === 'own' ? m.radar_own() : m.radar_peer()}</small>
          {#if !demo}
            <a href={l.url + '?see-all=reviews'} rel="noopener noreferrer" target="_blank">{m.radar_source()} ↗</a>
          {/if}
        </div>
        <div>
          {#if !l.attempted}
            <small>{m.radar_themes_pending()}</small>
          {:else if l.attempted !== l.day}
            <small class="warn">{m.radar_themes_failed()}</small>
          {:else if !current(l)}
            <small class="warn">{m.radar_themes_stale()}</small>
          {/if}
          {#if l.day}
            <small>{dayLabel(l.day, true)} · {l.total
              ? m.radar_themes_sample({ low: l.low, total: l.total })
              : m.radar_themes_no_reviews()}</small>
            <div class="topics">
              {#each Object.entries(l.themes).sort((a,b) => b[1] - a[1]) as [theme, n]}
                <span>{reviewTheme(theme)} · {n}</span>
              {/each}
            </div>
          {/if}
        </div>
      </div>
    {/each}
  {/if}
</section>

<style>
  section { margin-block: 1.4rem; }
  h2, h3, p { margin: 0; }
  h2, h3 { letter-spacing: -0.02em; }
  h2 { font-size: 1.25rem; }
  h3 { font-size: 1.1rem; margin-top: 1.5rem; }
  p, small, summary { color: var(--text-dim); line-height: 1.5; }
  p { max-width: 74ch; font-size: 0.92rem; margin: 0.45rem 0; }
  summary { cursor: pointer; font-size: 0.88rem; }
  small { display: block; }
  a { color: var(--accent); font-size: 0.88rem; }
  article {
    padding: 1.1rem;
    margin-block: 0.9rem;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }
  article h3 { font-size: 1.3rem; margin-top: 0.5rem; }
  .row, .samples, .topics { display: flex; align-items: center; flex-wrap: wrap; gap: 0.4rem; }
  .row { justify-content: space-between; }
  .samples { gap: 0.75rem 2rem; margin-block: 0.7rem 0.25rem; font-size: 0.92rem; }
  .samples strong { font-size: 1.08rem; margin-inline-end: 0.35rem; }
  .experiment { border-top: 1px solid var(--border); padding-top: 0.8rem; margin-top: 0.8rem; font-size: 0.9rem; }
  span { font-size: 0.8rem; background: var(--panel-2); padding: 0.28rem 0.6rem; border-radius: 1rem; }
  .shared { color: var(--accent); }
  .warn { color: var(--legendary); }
  .listing {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
    gap: 0.6rem;
    border-top: 1px solid var(--border);
    padding: 0.8rem 0;
    font-size: 0.95rem;
  }
  .listing:first-of-type { margin-top: 0.8rem; }
  .topics:not(:empty) { margin-top: 0.35rem; }
  @media (max-width: 630px) {
    .listing { grid-template-columns: minmax(0, 1fr); }
  }
</style>
