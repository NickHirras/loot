<script lang="ts">
  import { m } from '../paraglide/messages'
  import { getJSON } from './api'
  import { sourceName } from './labels'
  import { currentLocale } from './locale'
  import { scope } from './scope.svelte'
  import CampaignLinks from './CampaignLinks.svelte'

  type Provider = { product: string; source: string; status: string }
  type Money = Provider & {
    basis: string; currency: string; amount: number; from: string; to: string; missing_fx: number
  }
  type Report = Provider & {
    report: string; first?: string; last?: string; checked?: string
    delay: string; next?: string; rows: number; suppressed: number
  }
  type Observation = Provider & {
    report: string; day: string; metric: string; value: number; currency?: string
    unit?: string; dimensions?: Record<string, string>; note?: string
  }
  type Coverage = { money: Money[]; reports: Report[]; observations: Observation[]; more: boolean }

  const limit = 15
  const today = Date.now()
  const iso = (days: number) => new Date(today - days * 86400000).toISOString().slice(0, 10)
  const readable = (id: string) => id.replaceAll('_', ' ')
  const title = (id: string) => readable(id.replace(/^rc_/, '').replace(/^ltv_/, 'LTV_'))
  const available = (row: Provider) => ['reported', 'estimated', 'measured', 'provisional'].includes(row.status)
  const number = (n: number, money = false) => n.toLocaleString(currentLocale(), {
    minimumFractionDigits: money ? 2 : 0, maximumFractionDigits: money ? 6 : 8,
  })
  function reading(row: Observation) {
    if (!available(row)) return '—'
    if (row.unit === 'fraction') return number(row.value * 100) + '%'
    return [number(row.value), row.currency || (row.unit !== 'count' ? row.unit : '')].filter(Boolean).join(' ')
  }
  let data = $state<Coverage>()
  let from = $state(iso(89))
  let to = $state(iso(0))
  let report = $state('')
  let offset = $state(0)
  let busy = $state(false)
  let failed = $state(false)
  let refresh = $state(0)
  const invalid = $derived(!from || !to || from > to)
  const reports = $derived(data?.reports ?? [])
  const sources = $derived([...new Set(reports.map(r => r.source))])
  const choices = $derived([...new Set(reports.map(r => r.report))].sort())
  $effect(() => {
    if (invalid) return
    const params = new URLSearchParams({ app: scope.current, from, to, report, offset: String(offset), limit: String(limit) })
    void refresh
    let active = true
    busy = true
    failed = false
    void getJSON<Coverage>('/api/coverage?' + params)
      .then(result => { if (active) data = result })
      .catch(() => { if (active) failed = true })
      .finally(() => { if (active) busy = false })
    return () => { active = false }
  })
</script>

<section class="coverage">
  <h2>{m.fb_coverage_title()}</h2>
  <CampaignLinks />
  <p>{m.fb_coverage_scope()}</p>
  <div class="controls">
    <label>{m.fb_coverage_from()}<input type="date" bind:value={from} onchange={() => offset = 0} /></label>
    <label>{m.fb_coverage_to()}<input type="date" bind:value={to} onchange={() => offset = 0} /></label>
    <button class="plain" onclick={() => refresh++} disabled={busy || invalid}>{m.fb_coverage_refresh()} ↻</button>
  </div>
  {#if invalid}
    <p role="alert">{m.fb_coverage_invalid()}</p>
  {:else if failed}
    <p role="alert">{m.fb_coverage_failed()} <button class="plain" onclick={() => refresh++}>{m.fb_retry()}</button></p>
  {:else if !data}
    <p>{m.fb_loading()}</p>
  {:else}
    <div class="sheet" aria-busy={busy}>
      <h3>{m.fb_coverage_money()}</h3>
      <p>{m.fb_coverage_basis()}</p>
      {#if busy}<p>{m.fb_loading()}</p>
      {:else}
        {#each data.money as row}
          <div class="line">
            <strong>{row.product || m.scope_all_apps()}<small>{sourceName(row.source)}</small></strong>
            <span>{row.basis === 'customer_gross' ? m.fb_coverage_gross() : m.fb_coverage_proceeds()}
              <small>{row.from} – {row.to}</small>
              {#if row.missing_fx}<small class="down">{m.fb_coverage_fx({ count: row.missing_fx })}</small>{/if}
            </span>
            <span class="value"><bdi>{number(row.amount, true)} {row.currency || '—'}</bdi><small>{readable(row.status)}</small></span>
          </div>
        {:else}<p>{m.fb_coverage_no_money()}</p>{/each}
      {/if}
    </div>

    <div class="sheet">
      <h3>{m.fb_coverage_availability()}</h3>
      <p>{m.fb_coverage_gaps()}</p>
      {#each sources as source}
        {@const group = reports.filter(row => row.source === source)}
        <details>
          <summary>{sourceName(source)} · {m.fb_coverage_count({ ready: group.filter(available).length, total: group.length })}</summary>
          {#each group as r}
            <div class="line">
              <strong>{title(r.report)}<small>{r.product || m.scope_all_apps()}</small></strong>
              <span>{r.first ? r.first + ' – ' + r.last : '—'}
                <small>{r.delay}</small>
                {#if r.checked}<small>{m.fb_coverage_checked({ when: new Date(r.checked).toLocaleString(currentLocale()) })}</small>{/if}
                {#if r.next}<small>{r.next}</small>{/if}
              </span>
              <span class="value" class:down={!available(r)}>{readable(r.status)}
                <small>{m.fb_coverage_rows({ count: r.rows, suppressed: r.suppressed })}</small>
              </span>
            </div>
          {/each}
        </details>
      {/each}
    </div>

    <div class="sheet" aria-busy={busy}>
      <div class="controls">
        <h3>{m.fb_coverage_readings()}</h3>
        <select aria-label={m.fb_coverage_filter()} bind:value={report} onchange={() => offset = 0}>
          <option value="">{m.fb_coverage_all()}</option>
          {#each choices as id}<option value={id}>{title(id)}</option>{/each}
        </select>
      </div>
      {#if busy}<p>{m.fb_loading()}</p>
      {:else}
        {#each data.observations as row}
          <div class="line">
            <span>{row.day}<small>{row.product} · {sourceName(row.source)}</small></span>
            <span><strong>{readable(row.metric)}</strong>
              {#if row.dimensions}
                <small>{Object.entries(row.dimensions).map(([key, value]) => readable(key) + ' = ' + value).join(' · ')}</small>
              {/if}
              {#if row.note}<small>{row.note}</small>{/if}
            </span>
            <span class="value">{reading(row)}<small>{readable(row.status)}</small></span>
          </div>
        {:else}<p>{m.fb_coverage_empty()}</p>{/each}
      {/if}
      {#if offset || data.more}
        <div class="links">
          <button class="plain" disabled={busy || offset === 0} onclick={() => offset -= limit}>← {m.fb_coverage_prev()}</button>
          <span>{m.fb_coverage_page({ page: 1 + offset / limit })}</span>
          <button class="plain" disabled={busy || !data.more} onclick={() => offset += limit}>{m.fb_coverage_next()} →</button>
        </div>
      {/if}
    </div>
  {/if}
</section>

<style>
  .coverage { margin-top: 2rem; }
  .sheet { margin-top: 1rem; }
  .controls { margin-top: .75rem; display: flex; gap: 1rem; align-items: end; flex-wrap: wrap; font-size: .875rem; }
  .sheet .controls { margin-top: 0; justify-content: space-between; align-items: center; }
  .controls label { min-width: 0; max-width: 100%; }
  .controls button { padding-block: .75rem; }
  :global(.founder) .controls select { width: auto; max-width: 100%; }
  .line, details { border-top: 1px solid var(--border); margin-top: .75rem; }
  summary { color: var(--violet); font-weight: 550; padding-top: .75rem; }
  .line { display: grid; grid-template-columns: 1fr 2fr minmax(8rem, 1fr); gap: 1rem; padding-top: .75rem; font-size: .925rem; }
  .line strong::first-letter { text-transform: uppercase; }
  .line small { margin-top: .25rem; line-height: 1.45; }
  .value { text-align: end; font-weight: 620; }
  button:disabled { opacity: .5; cursor: default; }
  @media (max-width: 650px) {
    .line { grid-template-columns: 1fr 1fr; gap: .5rem; }
    .line > :nth-child(2) { grid-row: 2; grid-column: 1 / -1; }
  }
</style>
