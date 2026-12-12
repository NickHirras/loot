<script lang="ts">
  import { m } from '../paraglide/messages'
  import { getJSON } from './api'
  import { scope } from './scope.svelte'
  import { currency, dayLabel, integer } from './types'

  type Outcomes = {
    last_event: string
    trials_paid: number
    trials_expired: number
    opening: number
    churned: number
    unresolved: number
    paid_subscriptions: number
    per_subscription_usd: number | null
    billing: number
    cancelled: number
    exposed_usd: number | null
  }
  type Product = {
    app: string
    mrr: number | null
    arr: number | null
    mrr_delta: number | null
    as_of: string
    source: string
    overview_day: string
    trials: number | null
    subscriptions: number | null
    ambiguous: boolean
    currency_mismatch: boolean
    example: boolean
    outcomes: Outcomes | null
  }
  type Report = { from: string; to: string; currency: string; apps: Product[] }
  let report = $state<Report>()
  let failed = $state(false)

  $effect(() => {
    const app = scope.current
    let active = true
    failed = false
    report = undefined
    void getJSON<Report>('/api/subscription-health?app=' + encodeURIComponent(app))
      .then((data) => { if (active) report = data })
      .catch(() => { if (active) failed = true })
    return () => { active = false }
  })

  function money(n: number | null, code: string) {
    return n === null ? '—' : currency(n, code)
  }

  function rate(n: number, d: number) {
    return d ? (Math.round(n * 1000 / d) / 10) + '%' : '—'
  }

  function advice(a: Product) {
    const o = a.outcomes
    if (o?.billing) return m.subs_recover()
    if (o?.unresolved) return m.subs_check()
    if (o?.cancelled) return m.subs_cancel()
    if (a.mrr_delta !== null && a.mrr_delta < 0) return m.subs_drop()
    if (o && o.trials_expired > o.trials_paid && o.trials_expired >= 10) return m.subs_review()
    return ''
  }
</script>

{#snippet metric(name: string, value: string, note = '')}
  <div>
    <dt>{name}</dt>
    <dd>{value}</dd>
    {#if note}<dd class="caption">{note}</dd>{/if}
  </div>
{/snippet}

<section aria-label={m.subs_title()}>
  <header>
    <h3>{m.subs_title()}</h3>
    {#if report}
      <small>{m.subs_dates({ start: dayLabel(report.from), end: dayLabel(report.to, true) })}</small>
    {/if}
  </header>
  {#if failed}
    <p role="alert">{m.subs_error()}</p>
  {:else if !report}
    <p role="status">{m.vault_loading()}</p>
  {:else if !report.apps.length}
    <p>{m.subs_empty()}</p>
  {:else}
    {#each report.apps as a (a.app)}
      {@const o = a.outcomes}
      {@const tip = advice(a)}
      <article>
        <header>
          <h4>{a.app}</h4>
          {#if a.as_of}
            <small>{a.source === 'usage'
              ? m.subs_usage({ date: dayLabel(a.as_of, true) })
              : m.subs_overview({ date: dayLabel(a.as_of, true) })}</small>
          {/if}
        </header>
        {#if tip}<p class="next">{tip}</p>{/if}
        {#if a.ambiguous}<p>{m.subs_ambiguous()}</p>{/if}
        {#if a.mrr !== null}
          <dl>
            {@render metric(m.subs_mrr(), money(a.mrr, report.currency))}
            {@render metric(m.subs_arr(), money(a.arr, report.currency))}
            {@render metric(m.subs_delta(), (a.mrr_delta && a.mrr_delta > 0 ? '+' : '') + money(a.mrr_delta, report.currency))}
          </dl>
        {:else if !a.ambiguous}
          <p>{a.currency_mismatch ? m.subs_currency({ code: report.currency }) : m.subs_missing_mrr()}</p>
        {/if}
        {#if a.subscriptions !== null || a.trials !== null}
          <p>
            {m.subs_overview({ date: dayLabel(a.overview_day, true) })}
            {#if a.subscriptions !== null} · {m.subs_active()} {integer(a.subscriptions)}{/if}
            {#if a.trials !== null} · {m.subs_trials()} {integer(a.trials)}{/if}
          </p>
        {/if}
        {#if o}
          <small>{a.example ? m.subs_example() : m.subs_hook({ date: dayLabel(o.last_event, true) })}</small>
          <dl>
            {@render metric(m.subs_conversion(), rate(o.trials_paid, o.trials_paid + o.trials_expired),
              o.trials_paid + o.trials_expired ? m.subs_paid({ paid: integer(o.trials_paid), expired: integer(o.trials_expired) }) : m.subs_no_trials())}
            {@render metric(m.subs_churn(), o.unresolved ? '—' : rate(o.churned, o.opening),
              o.unresolved ? m.subs_unknown({ unresolved: integer(o.unresolved), opening: integer(o.opening) })
                : o.opening ? m.subs_churn_counts({ lost: integer(o.churned), opening: integer(o.opening) }) : m.subs_no_opening())}
            {@render metric(m.subs_value(), money(o.per_subscription_usd, 'USD'),
              o.paid_subscriptions ? m.subs_payers({ payers: integer(o.paid_subscriptions) }) : m.subs_no_payers())}
            {@render metric(m.subs_exposure(), money(o.exposed_usd, 'USD'),
              o.billing + o.cancelled ? m.subs_issues({ billing: integer(o.billing), cancelled: integer(o.cancelled) }) : m.subs_no_risk())}
          </dl>
        {:else}
          <p>{m.subs_missing_hook()}</p>
        {/if}
      </article>
    {/each}
    <details>
      <summary>{m.subs_metrics()}</summary>
      <p>{m.subs_method()}</p>
      <p>{m.subs_money()}</p>
    </details>
  {/if}
</section>

<style>
  section {
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: clamp(0.95rem, 2vw, 1.3rem);
    display: grid;
    gap: 1rem;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.4rem;
  }
  h3, h4, p, dl, dd {
    margin: 0;
  }
  h3 { font-size: 1.1rem; }
  article {
    display: grid;
    gap: 0.7rem;
    padding-top: 0.95rem;
    border-top: 1px solid var(--border);
  }
  dl {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr));
    gap: 0.85rem;
  }
  dd {
    margin-top: 0.25rem;
    font-size: 1.2rem;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .caption, dt, small, p, summary {
    color: var(--text-dim);
    font-size: 0.84rem;
    font-weight: 400;
  }
  .next {
    color: var(--text);
    background: var(--panel-2);
    border-left: 2px solid var(--accent);
    padding: 0.65rem 0.85rem;
  }
  summary { cursor: pointer; }
  details p { margin-top: 0.45rem; max-width: 90ch; }
</style>
