<script lang="ts">
  import { m } from '../paraglide/messages'
  import { getJSON } from './api'
  import { audienceBasisLabel, sourceName } from './labels'
  import { withApp } from './route.svelte'
  import { scope } from './scope.svelte'
  import { integer } from './types'

  const actions = {
    activation: m.ph_down_activation, retention: m.ph_down_retention, activity: m.ph_down_activity,
    measure: m.ph_measure, return: m.ph_winback, experiment: m.ph_experiment,
  }
  type Rate = { count: number; base: number; days: number; as_of: string; previous: number | null }
  type Reading = { source: string; day: string; count: number; previous: number | null; window: number; basis: string }
  type Feature = { source: string; day: string; name: string; users: number; active: number }
  type Health = {
    app: string
    activity: Reading[]
    activation: Rate
    retention: Rate
    retention_1: Rate
    retention_30: Rate
    paywall: Rate
    first_payers: number | null
    payer_days: number
    inactivity?: Rate
    features: Feature[]
    next: keyof typeof actions
  }
  const missingMetrics = (p: Health) => [
    !p.retention_1.days && m.ph_return_day({ day: 1 }),
    !p.retention.days && m.ph_return(),
    !p.retention_30.days && m.ph_return_day({ day: 30 }),
    !p.paywall.days && m.ph_paywall(),
    !p.payer_days && m.ph_payers(),
  ].filter(Boolean).join(', ')
  type Report = { from: string; to: string; products: Health[] }
  const guide = 'https://github.com/NickHirras/loot/blob/main/docs/product-health.md'
  const pct = (a: number, b: number) => (100 * a / b).toFixed(1) + '%'
  const name = (source: string) => source === 'usage' ? m.ph_api() : sourceName(source)
  const change = (d: number) => (d > 0 ? '+' : '') + integer(d)
  let data = $state<Report>()
  let error = $state(false)
  $effect(() => {
    const app = scope.current
    let active = true
    data = undefined
    error = false
    void getJSON<Report>('/api/product-health?app=' + encodeURIComponent(app))
      .then((report) => { if (active) data = report })
      .catch(() => { if (active) error = true })
    return () => { active = false }
  })
</script>

{#snippet metric(label: string, r: Rate, snapshot = false)}
  {#if r.base > 0}
    <div>
      {label}
      <b>{pct(r.count, r.base)}</b>
      <small>{snapshot
        ? m.ph_inactive_note({ count: integer(r.count), total: integer(r.base), date: r.as_of })
        : m.ph_coverage({ count: integer(r.count), total: integer(r.base), days: r.days })}</small>
      {#if r.previous != null}<small>{m.ph_was({ rate: r.previous.toFixed(1) })}</small>{/if}
    </div>
  {:else if r.days}
    <div>{label}<b>—</b><small>{m.ph_no_base()}</small></div>
  {/if}
{/snippet}

{#if error}
  <p role="alert">{m.ph_unavailable()}</p>
{:else if data}
  <section class="engagement">
    <h2>{m.ph_title()}</h2>
    {#if data.products.length}
      <p>{m.ph_window({ from: data.from, to: data.to })}</p>
      <div class="products">
        {#each data.products as p}
          {@const missing = missingMetrics(p)}
          <article class="sheet" id={'activity-' + p.app} tabindex="-1">
            <h3>{p.app}</h3>
            <p>{actions[p.next]()}</p>
            {#each p.activity as r}
              <div class="stat">
                <span>{name(r.source)}
                  <small>{r.basis === 'active_users' && r.window
                    ? m.fb_window({ days: r.window })
                    : audienceBasisLabel(r.basis)} · {r.day}</small>
                </span>
                <div class="value">
                  <b>{integer(r.count)}</b>
                  {#if r.previous != null}
                    <small class:down={r.count < r.previous} class:up={r.count > r.previous}>
                      {m.ph_delta({ change: change(r.count - r.previous), previous: integer(r.previous) })}
                    </small>
                  {:else}
                    <small>{m.ph_missing()}</small>
                  {/if}
                </div>
              </div>
            {/each}
            {#if p.activation.days || p.retention.days || p.retention_1.days || p.retention_30.days || p.inactivity?.days || p.paywall.days || p.first_payers != null}
              <div class="facts">
                {@render metric(m.ph_activation(), p.activation)}
                {@render metric(m.ph_return_day({ day: 1 }), p.retention_1)}
                {@render metric(m.ph_return(), p.retention)}
                {@render metric(m.ph_return_day({ day: 30 }), p.retention_30)}
                {@render metric(m.ph_paywall(), p.paywall)}
                {#if p.first_payers != null}
                  <div>{m.ph_payers()}<b>{integer(p.first_payers)}</b>
                    <small>{m.ph_payer_days({ days: p.payer_days })}</small>
                  </div>
                {/if}
                {#if p.inactivity}{@render metric(m.ph_away(), p.inactivity, true)}{/if}
              </div>
            {/if}
            {#if missing}
              <p><small>{m.ph_unmeasured({ metrics: missing })}</small></p>
            {/if}
            {#if p.features.length}
              <div class="usage">
                <div class="kicker">{m.ph_feature()}</div>
                {#each p.features as f}
                  <div class="stat">
                    <span>{f.name}
                      <small>{m.ph_feature_note({ users: integer(f.users), active: integer(f.active), source: name(f.source), date: f.day })}</small>
                    </span>
                    <b>{pct(f.users, f.active)}</b>
                  </div>
                {/each}
              </div>
            {/if}
            <div class="links">
              {#if missing || p.next === 'measure'}
                <a href={guide} target="_blank" rel="noreferrer">{m.ph_setup()} ↗</a>
              {/if}
              {#if p.next !== 'measure'}
                <a href={withApp('#/plan', p.app)}>{m.ph_plan()} →</a>
              {/if}
            </div>
          </article>
        {/each}
      </div>
      <details class="method">
        <summary>{m.ph_basis()}</summary>
        <p>{m.ph_notes()}</p>
        <a href={guide} target="_blank" rel="noreferrer">{m.ph_setup()} ↗</a>
      </details>
    {:else}
      <p>{m.ph_nodata()} <a href={guide} target="_blank" rel="noreferrer">{m.ph_setup()} ↗</a></p>
    {/if}
  </section>
{/if}

<style>
  .engagement { margin-top: 2rem; }
  article { scroll-margin-top: 8rem; }
  .value { text-align: end; }
  .engagement .products { align-items: start; }
  .engagement .stat { margin-top: 0.8rem; }
</style>
