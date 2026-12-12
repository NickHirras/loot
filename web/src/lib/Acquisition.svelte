<script lang="ts">
  import { m } from '../paraglide/messages'
  import { getJSON } from './api'
  import { road } from './road.svelte'
  import { scope } from './scope.svelte'
  import { currency, dayLabel, integer } from './types'

  type Row = {
    app: string
    title: string
    channel: 'ad' | 'post'
    source: string
    asset_id: string
    payers: number | null
    spend: number | null
    cost_per_payer: number | null
    reported_days: number
    last_report: string
    spend_days: number
    matched_days: number
    untracked: boolean
  }
  type MetaReport = {
    app: string
    as_of: string
    currency: string
    rows: {
      ad_id: string
      first_session: string
      new_users: number
      first_time_purchasers: number
      gross_purchase_revenue: number
    }[]
  }
  type Report = { rows: Row[]; from: string; to: string; currency: string; ga4_meta?: MetaReport[] }
  let report = $state<Report>()
  let error = $state(false)
  let retry = $state(0)

  $effect(() => {
    void retry
    let active = true
    const path = '/api/acquisition?days=' + road.range + '&app=' + encodeURIComponent(scope.current)
    report = undefined
    error = false
    async function refresh() {
      try {
        const result = await getJSON<Report>(path)
        if (active) {
          error = false
          report = result
        }
      } catch {
        if (active) error = true
      }
    }
    void refresh()
    const timer = setInterval(refresh, 300_000)
    return () => {
      active = false
      clearInterval(timer)
    }
  })

  // Ad names need not be unique. Include the product and, when necessary,
  // the platform ID so the suggested check points to one specific ad.
  function label(row: Row) {
    const duplicate = report?.rows.some((other) => other !== row && other.title === row.title && other.app === row.app)
    return [row.title, !scope.current && row.app, duplicate && row.source, duplicate && row.asset_id]
      .filter(Boolean).join(' · ')
  }

  const lead = $derived(report?.rows[0])
  const untracked = $derived(report?.rows.find((r) => r.untracked))
  const gap = $derived(report?.rows.find((r) => r.matched_days < r.spend_days))
</script>

{#if error}
  <p role="alert">{m.acq_error()} <button onclick={() => retry++}>{m.acq_retry()}</button></p>
{:else if report}
  {@const code = report.currency}
  <section class="acquisition">
    <h3>{m.acq_heading()}</h3>
    {#if lead?.payers == null}
      <p>{m.acq_missing()}</p>
    {:else}
      <p>
        {#if lead.payers > 0}
          <strong>{m.acq_lead({ name: label(lead), count: integer(lead.payers) })}</strong>
        {:else}
          {m.acq_zero()}
        {/if}
        {m.acq_coverage()}
      </p>
    {/if}
    {#if untracked}
      <p class="check">{m.acq_untracked({ name: label(untracked) })}</p>
    {:else if gap && lead?.payers != null}
      <p class="check">{m.acq_unmatched({ name: label(gap), days: integer(gap.spend_days - gap.matched_days) })}</p>
    {/if}
    {#if report.rows.length}
      <details open={lead?.payers != null && report.rows.length <= 4}>
        <summary>{m.acq_details()} · {report.rows.length}</summary>
        <div class="list">
          {#each report.rows as row}
            <div class="entry">
              <div class="identity">
                <strong>{row.title}</strong>
                <small>
                  {row.app} · {row.channel === 'ad' ? m.acq_ad() : m.acq_post()} · {row.source}
                  {#if row.title !== row.asset_id} · {row.asset_id}{/if}
                </small>
                {#if row.untracked}<small class="check">{m.acq_gap()}</small>{/if}
                {#if row.spend_days && row.spend === null}<small class="check">{m.acq_fx()}</small>{/if}
              </div>
              <div>
                <small>{m.acq_payers()}</small>
                <strong>{row.payers == null ? '—' : integer(row.payers)}</strong>
              </div>
              <div>
                {#if row.spend_days}
                  <small>{m.acq_days()}</small>
                  <strong>{row.matched_days} / {row.spend_days}</strong>
                {:else}
                  <small>{m.acq_reported()}</small>
                  <strong>{row.reported_days}</strong>
                {/if}
                {#if row.last_report}<small>{m.radar_as_of({ date: dayLabel(row.last_report, true) })}</small>{/if}
              </div>
              {#if row.channel === 'ad'}
                <div>
                  <small>{m.acq_spend()}</small>
                  <strong>{row.spend === null ? '—' : currency(row.spend, code)}</strong>
                </div>
                <div>
                  <small>{m.acq_cost()}</small>
                  <strong>{row.cost_per_payer === null ? '—' : currency(row.cost_per_payer, code)}</strong>
                </div>
              {/if}
            </div>
          {/each}
        </div>
      </details>
    {/if}
    {#each report.ga4_meta ?? [] as snapshot}
      <details>
        <summary>{m.acq_ga4({ app: snapshot.app, date: dayLabel(snapshot.as_of, true) })}</summary>
        <p>{m.acq_ga4_note()}</p>
        {#each snapshot.rows as cohort}
          {@const ad = report.rows.find((row) => row.app === snapshot.app && row.source === 'metaads' && row.channel === 'ad' && row.asset_id === cohort.ad_id)}
          <p>
            <strong>{dayLabel(cohort.first_session, true)} · {ad ? label(ad) : cohort.ad_id}</strong>
            {m.acq_ga4_data({
              users: integer(cohort.new_users),
              purchasers: integer(cohort.first_time_purchasers),
              gross: currency(cohort.gross_purchase_revenue, snapshot.currency),
            })}
          </p>
        {:else}
          <p>{m.acq_ga4_empty()}</p>
        {/each}
      </details>
    {/each}
    <details>
      <summary>{m.acq_guide()}</summary>
      <p>{m.acq_method()}</p>
      <a href="https://github.com/NickHirras/loot/blob/main/docs/acquisition.md" target="_blank" rel="noopener noreferrer">
        {m.acq_docs()} ↗
      </a>
    </details>
  </section>
{/if}

<style>
  .acquisition {
    display: grid;
    gap: 0.65rem;
    grid-template-columns: minmax(0, 1fr);
    background: var(--panel);
    padding: clamp(1rem, 2vw, 1.45rem);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow-wrap: anywhere;
    line-height: 1.5;
    font-size: 0.92rem;
    margin-block: 1rem;
  }
  h3, p {
    margin: 0;
  }
  small, p {
    color: var(--text-dim);
  }
  strong, small {
    display: block;
  }
  strong {
    color: var(--text);
  }
  .check {
    color: var(--legendary);
  }
  summary, a {
    color: var(--accent);
    cursor: pointer;
  }
  details p, .list {
    margin-top: 0.55rem;
  }
  .entry {
    display: grid;
    grid-template-columns: 2fr repeat(4, 1fr);
    gap: 0.7rem;
    font-variant-numeric: tabular-nums;
    border-top: 1px solid var(--border);
    padding-block: 0.7rem;
  }
  @media (max-width: 740px) {
    .entry {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .identity {
      grid-column: 1/-1;
    }
  }
</style>
