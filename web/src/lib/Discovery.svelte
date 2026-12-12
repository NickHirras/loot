<script lang="ts">
  import { m } from '../paraglide/messages'
  import { risingCandidate, type Market, type Series } from './market'
  import { getJSON } from './api'
  import { dayLabel, integer } from './types'

  let { app, demo, onwatch }: {
    app: string
    demo: boolean
    onwatch: (url: string, app: string) => void
  } = $props()

  let markets = $state<Market[]>()
  let failed = $state(false)
  let retry = $state(0)
  let product = $state(0)
  let tab = $state(0)
  const market = $derived(markets?.[product])
  const series = $derived(market?.series[tab])

  $effect(() => {
    void retry
    let active = true
    failed = false
    markets = undefined
    product = tab = 0
    void getJSON<{ markets: Market[] }>('/api/radar/discovery?app=' + encodeURIComponent(app)).then((data) => {
      if (!active) return
      const lead = risingCandidate(data.markets)
      product = lead?.product ?? 0
      tab = lead?.tab ?? 0
      markets = data.markets
    }).catch(() => { if (active) failed = true })
    return () => { active = false }
  })

  const movement = (r: Series['watched'][number]) => r.rank && r.prior ? r.prior - r.rank : null
  function insight(s: Series) {
    if (s.failed || !s.prior_day) return ''
    const top = s.candidates[0]
    const own = movement(s.watched[0])
    if (!s.chart && top && (movement(top) ?? 0) >= 5) {
      return m.radar_discovery_rising({ name: top.name, positions: top.prior - top.rank, rank: top.rank })
    }
    if (!own || Math.abs(own) < 2) return ''
    if (own > 0) return m.radar_discovery_up({ positions: own })
    return s.chart ? m.radar_discovery_chart_drop({ positions: -own }) : m.radar_discovery_down({ positions: -own })
  }
</script>

{#snippet rank(n: number)}
  {#if n}<span>#{integer(n)}</span>{:else}<span title={m.radar_discovery_omitted()}>—</span>{/if}
{/snippet}

{#snippet rankings(s: Series, suggestions: boolean, related: string)}
  <section>
    <div class="grid legend">
      <h3>{suggestions
        ? (s.chart ? m.radar_discovery_neighbors() : m.radar_discovery_suggest())
        : m.radar_discovery_watched()}</h3>
      <span>{s.prior_day ? dayLabel(s.prior_day) : ''}</span>
      <span>{dayLabel(s.day)}</span>
      <span>{m.radar_discovery_change()}</span>
    </div>
    {#each (suggestions ? s.candidates : s.watched) as r, i}
      {@const delta = movement(r)}
      <div class="grid reading" class:own={!suggestions && !i}>
        <div class="listing">
          {#if r.url && !demo}
            <a href={r.url} target="_blank" rel="noopener noreferrer">{r.name} ↗</a>
            <button onclick={() => onwatch(r.url!, related)}>{m.radar_discovery_review()}</button>
          {:else}
            {r.name}
          {/if}
        </div>
        {#if s.prior_day}{@render rank(r.prior)}{:else}<span></span>{/if}
        <b>{@render rank(r.rank)}</b>
        <span class:rise={delta && delta > 0} class:fall={delta && delta < 0}>
          {delta == null ? '—' : delta > 0 ? '↑ ' + delta : delta < 0 ? '↓ ' + -delta : '0'}
        </span>
      </div>
    {/each}
  </section>
{/snippet}

<div class="discovery">
  <p>{m.radar_discovery_intro()}</p>
  {#if failed}
    <p role="alert">{m.radar_discovery_error()} <button onclick={() => retry++}>{m.radar_retry()}</button></p>
  {:else if !markets}
    <p role="status">{m.radar_wait()}</p>
  {:else if !market}
    <p class="note">{m.radar_discovery_empty()}</p>
  {:else}
    {#if markets.length > 1}
      <select aria-label={m.radar_discovery_product()} bind:value={product} onchange={() => tab = 0}>
        {#each markets as item, index}
          <option value={index}>{item.app} · {item.country}{item.app === item.name ? '' : ' · ' + item.name}</option>
        {/each}
      </select>
    {:else}
      <h2>{market.app} · {market.country}</h2>
    {/if}
    {#if market.series.length > 0}
      <div class="queries">
        {#each market.series as q, index}
          <button aria-pressed={index === tab} onclick={() => tab = index}>
            {q.chart ? m.radar_discovery_chart({ genre: q.label }) : m.radar_discovery_keyword({ term: q.label })}
          </button>
        {/each}
      </div>
    {/if}
    {#if series?.failed}
      <p class="warning" role="status">{m.radar_discovery_stale()}</p>
    {/if}
    {#if series?.day}
      {@const tip = insight(series)}
      {#if tip}<p class="note">{tip}</p>{/if}
      {#if !series.prior_day && !series.failed}<p>{m.radar_discovery_baseline()}</p>{/if}
      {@render rankings(series, false, market.app)}
      {#if series.candidates.length}
        {@render rankings(series, true, market.app)}
      {/if}
      <small>{m.radar_discovery_results({ day: dayLabel(series.day, true), count: series.count })}</small>
    {:else if !series?.failed}
      <p class="note">{m.radar_discovery_wait()}</p>
    {/if}
    <details>
      <summary>{m.radar_discovery_method()}</summary>
      <p>{m.radar_discovery_explain()}</p>
      <p>{m.radar_discovery_threshold()}</p>
    </details>
  {/if}
</div>

<style>
  .discovery {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0.9rem;
    margin-top: 1.1rem;
    font-size: 0.94rem;
    overflow-wrap: anywhere;
  }
  h2, h3, p { margin: 0; }
  h2 { font-size: 1.2rem; }
  h3 { font-size: 0.94rem; color: var(--text); }
  p, small, .legend, details { color: var(--text-dim); }
  .queries, .listing { display: flex; gap: 0.5rem; align-items: center; flex-wrap: wrap; }
  button, select { font-size: 0.87rem; }
  select {
    min-width: 0;
    max-width: 100%;
    justify-self: start;
    background: var(--panel);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    padding: 0.6rem;
  }
  button[aria-pressed="true"], .note {
    color: var(--text);
    background: color-mix(in oklab, var(--accent) 9%, var(--panel));
    border-color: color-mix(in oklab, var(--accent) 50%, var(--border));
  }
  .note { padding: 0.8rem 1rem; border-inline-start: 2px solid var(--accent); }
  section {
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--panel);
  }
  .grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) repeat(3, minmax(3.5rem, 14%));
    gap: 0.25rem;
    text-align: end;
    padding: 0.75rem 1rem;
    align-items: center;
    font-variant-numeric: tabular-nums;
  }
  h3, .listing { text-align: start; }
  .listing { justify-content: space-between; }
  .legend, details { font-size: 0.84rem; }
  .reading { border-top: 1px solid var(--border); }
  .own { background: color-mix(in oklab, var(--accent) 4%, transparent); font-weight: 600; }
  .rise, a { color: var(--accent); }
  .fall, .warning { color: var(--legendary); }
  summary { cursor: pointer; }
  details p { margin-top: 0.6rem; max-width: 78ch; }
  @media(max-width: 540px) {
    .grid { padding: 0.65rem; font-size: 0.8rem; grid-template-columns: minmax(0, 1fr) repeat(3, 17%); }
    .legend { font-size: 0.72rem; }
    h3 { font-size: 0.82rem; }
    .listing button { font-size: 0.8rem; padding: 0.35rem; }
  }
</style>
