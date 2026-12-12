<script lang="ts">
  import { m } from '../paraglide/messages'
  import { getJSON } from './api'
  import { withApp } from './route.svelte'
  import { dayLabel } from './types'

  let { app, demo }: { app: string; demo: boolean } = $props()

  type Ad = {
    id: string
    page: string
    started: string
    format: string
    headline: string
    body: string
    cta: string
  }
  type Sample = { day: string; ads: Ad[] | null }
  type Watch = {
    name: string
    app: string
    country: string
    kind: string
    phrase: string
    attempted: string
    failure: string
    latest: Sample
    prior: Sample
  }
  type Report = { limit: number; watches: Watch[] }

  let query = $state('')
  let retry = $state(0)
  let report = $state<Report>()
  let failed = $state(false)
  $effect(() => {
    void retry
    query = ''
    let active = true
    failed = false
    report = undefined
    void getJSON<Report>('/api/radar/ads?app=' + encodeURIComponent(app))
      .then((data) => {
        if (active) report = data
      })
      .catch(() => {
        if (active) failed = true
      })
    return () => { active = false }
  })

  function library(w: Watch) {
    const params = new URLSearchParams({
      country: w.country,
      q: w.phrase,
      search_type: 'keyword_exact_phrase',
      active_status: 'active',
      ad_type: 'all',
    })
    return 'https://www.facebook.com/ads/library/?' + params
  }

  function adURL(ad: Ad) {
    return 'https://www.facebook.com/ads/library/?id=' + encodeURIComponent(ad.id)
  }

  function experiment(w: Watch, ad: Ad) {
    const params = new URLSearchParams({
      experiment: m.radar_creative_experiment(),
      metric: 'revenue',
      note: [
        m.radar_creative_suggestion(),
        [w.country, m.radar_creative_as_of({ date: dayLabel(w.latest.day, true) }), ad.page].filter(Boolean).join(' · '),
        ad.headline && '“' + ad.headline + '”',
        !demo && adURL(ad),
      ].filter(Boolean).join('\n').slice(0, 2000),
    })
    return withApp('#/plan?' + params, w.app)
  }

  function matches(w: Watch) {
    const prior = new Map((w.prior.ads ?? []).map((a) => [a.id, a]))
    return (w.latest.ads ?? []).map((ad) => {
      const before = prior.get(ad.id)
      const changed = before && (before.headline !== ad.headline || before.body !== ad.body || before.cta !== ad.cta)
      const added = !!w.prior.day && !before
      return { ad, before: changed ? before : undefined, added, priority: changed ? 2 : added ? 1 : 0 }
    }).sort((a, b) => b.priority - a.priority)
  }
  const rows = $derived((report?.watches ?? [])
    .filter((w) => [w.name, w.phrase, w.app, w.country].join(' ').toLowerCase().includes(query.trim().toLowerCase()))
    .map((watch) => ({ watch, items: matches(watch) }))
    .sort((a, b) => (b.items[0]?.priority ?? 0) - (a.items[0]?.priority ?? 0)
      || b.watch.latest.day.localeCompare(a.watch.latest.day)
      || b.items.length - a.items.length || a.watch.name.localeCompare(b.watch.name)))
</script>

{#snippet copy(ad: Ad)}
  {#if ad.headline}<strong>{ad.headline}</strong>{/if}
  {#if ad.body}<p>{ad.body}</p>{/if}
  {#if !ad.headline && !ad.body}<p>{m.radar_creative_no_copy()}</p>{/if}
  {#if ad.cta}<span class="cta">{ad.cta}</span>{/if}
{/snippet}

{#snippet creative(item: ReturnType<typeof matches>[number])}
  {@const ad = item.ad}
  <div class="creative">
    <div class="line">
      {#if item.before}<b>{m.radar_creative_diff()}</b>
      {:else if item.added}<b>{m.radar_creative_new()}</b>{/if}
      <small>
        {ad.page || m.radar_creative_page()}
        {#if ad.format} · {ad.format}{/if}
        {#if ad.started} · {m.radar_creative_started({ date: dayLabel(ad.started, true) })}{/if}
      </small>
    </div>
    {@render copy(ad)}
    {#if item.before}
      <details>
        <summary>{m.radar_creative_before()}</summary>
        <div class="before">{@render copy(item.before)}</div>
      </details>
    {/if}
    {#if !demo}
      <a href={adURL(ad)}
        target="_blank" rel="noopener noreferrer">{m.radar_creative_source()} ↗</a>
    {/if}
  </div>
{/snippet}

<section>
  {#if failed}
    <p role="alert">{m.radar_error()} <button onclick={() => retry++}>{m.radar_retry()}</button></p>
  {:else if !report}
    <p role="status">{m.radar_wait()}</p>
  {:else}
    {#if !demo && !report.limit}
      <div class="card">
        <h2>{m.radar_creative_off()}</h2>
        <p>{m.radar_creative_setup()}</p>
        <dl>
          <dt>LOOT_RADAR_SERPAPI_KEY</dt><dd>{m.radar_creative_key()}</dd>
          <dt>LOOT_RADAR_ADS_DAILY_LIMIT</dt><dd>{m.radar_creative_limit()}</dd>
        </dl>
        <a href="https://github.com/nickhirras/loot/blob/main/docs/market-ads.md"
          target="_blank" rel="noopener noreferrer">{m.radar_creative_more()} ↗</a>
      </div>
    {:else}
      <h2>{m.radar_creative_title()}</h2>
      <p>{m.radar_creative_guide()}</p>
      <small>
        {#if !demo}{m.radar_creative_enabled({ limit: report.limit })}{/if}
        {m.radar_creative_scope()}
      </small>
    {/if}

    {#if report.watches.length > 5}
      <input type="search" aria-label={m.radar_search()} placeholder={m.radar_search()} bind:value={query} />
    {/if}
    {#each rows as { watch: w, items }, index}
      <article class="card">
        <div class="line">
          <h3>{w.name}</h3>
          <small>{w.app || m.radar_none()} · {w.kind === 'apple' ? 'Apple App Store' : 'Google Play'} · {w.country}</small>
          {#if w.phrase && !demo}
            <a class="library" href={library(w)} target="_blank" rel="noopener noreferrer">
              {m.radar_creative_library()} ↗
            </a>
          {/if}
        </div>
        {#if w.phrase}
          <small>
            {m.radar_creative_phrase({ phrase: w.phrase })}
            {#if w.latest.day} · {m.radar_creative_as_of({ date: dayLabel(w.latest.day, true) })}{/if}
            {#if w.prior.day} · {m.radar_creative_prior({ date: dayLabel(w.prior.day, true) })}{/if}
          </small>
        {:else}
          <p>{m.radar_creative_missing()}</p>
        {/if}
        {#if w.failure && report.limit}
          <p class="warning">{w.failure === 'account'
            ? m.radar_creative_account({ date: dayLabel(w.attempted, true) })
            : m.radar_creative_failed({ date: dayLabel(w.attempted, true) })}</p>
        {:else if w.phrase && !w.latest.day && report.limit}
          <p>{m.radar_creative_pending()}</p>
        {/if}
        {#if items.length}
          {@render creative(items[0])}
          {#if items.length > 1}
            <details>
              <summary>{m.radar_creative_others({ count: items.length - 1 })}</summary>
              {#each items.slice(1) as item}{@render creative(item)}{/each}
            </details>
          {/if}
          {#if index === 0 && items[0].priority && !w.failure && (demo || report.limit)}
            <div class="suggestion">
              <span>{m.radar_creative_suggestion()}</span>
              <a href={experiment(w, items[0].ad)}>
                {m.radar_creative_plan()} →
              </a>
            </div>
          {/if}
        {:else if w.latest.day}
          <p>{m.radar_creative_inactive()}</p>
        {/if}
      </article>
    {:else}
      <p class="card">{query ? m.radar_no_results() : m.radar_creative_empty()}</p>
    {/each}
  {/if}
</section>

<style>
  section, .card, .creative, .before {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0.6rem;
    overflow-wrap: anywhere;
  }
  section { margin-top: 1rem; }
  .card {
    padding: clamp(0.9rem, 3vw, 1.3rem);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }
  h2, h3, p, dl, dd { margin: 0; }
  h2 { font-size: 1.2rem; }
  h3 { font-size: 1rem; }
  p, dd, small, summary { color: var(--text-dim); }
  p, dd { font-size: 0.91rem; }
  a, summary, dt, .cta, b, .suggestion { font-size: 0.85rem; }
  a, b { color: var(--accent); }
  a { justify-self: start; }
  .line { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem 0.8rem; }
  .library { margin-inline-start: auto; }
  .creative { border-top: 1px solid var(--border); padding-top: 0.8rem; margin-top: 0.3rem; }
  .creative p, .before { max-width: 70ch; }
  .before { padding-inline-start: 1rem; border-inline-start: 2px solid var(--border); margin-top: 0.5rem; }
  .cta { background: var(--panel-2); border-radius: var(--radius-sm); padding: 0.2rem 0.55rem; justify-self: start; }
  summary { cursor: pointer; }
  input {
    background: var(--bg);
    border: 1px solid var(--border);
    color: var(--text);
    border-radius: var(--radius-sm);
    font: inherit;
    padding: 0.6rem;
    min-width: 0;
  }
  dt { font-family: var(--mono); margin-top: 0.35rem; }
  .warning { color: var(--legendary); }
  .suggestion { padding: 0.65rem 0.8rem; background: var(--panel-2); border-inline-start: 2px solid var(--accent); }
  .suggestion a { margin-inline-start: 0.5rem; }
  @media (max-width: 580px) {
    .library { margin-inline-start: 0; flex-basis: 100%; }
  }
</style>
