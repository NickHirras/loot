<script lang="ts">
  import { untrack } from 'svelte'
  import { sourceName } from './labels'
  import { m } from '../paraglide/messages'
  import type { Brief } from './brief'
  import { currencyCompact, delta, integer } from './types'
  import { scope } from './scope.svelte'
  import { withApp } from './route.svelte'
  import { postJSON } from './api'
  import type { Plan } from './planning'

  let { brief, plan, refresh }: { brief: Brief; plan: Plan; refresh: () => Promise<void> } = $props()
  const money = (v: number) => currencyCompact(v, brief.display_currency)
  const count = (v: number | null) => (v == null ? '—' : integer(v))
  const yesterday = new Date(Date.now() - 86400000).toISOString().slice(0, 10)
  let day = $state(untrack(() => brief.to))
  let product = $state(scope.current)
  let saved = $state('')
  let busy = $state(false)
  const prior = $derived(plan.usage.find((d) => d.day === day && d.app === product))
  async function save(form: HTMLFormElement) {
    if (busy) return
    const data = new FormData(form)
    busy = true
    try {
      await postJSON('/api/usage', {
        app: product,
        day,
        active: Number(data.get('active')),
        activated: Number(data.get('activated')),
        cohort: Number(data.get('cohort')),
        retained: Number(data.get('retained')),
        mrr: data.get('mrr') ? Number(data.get('mrr')) : null,
      })
      await refresh()
      saved = day > brief.to ? m.fb_later() : m.fb_saved()
    } catch (e) {
      saved = e instanceof Error ? e.message : m.fb_failed()
    } finally {
      busy = false
    }
  }
</script>

<h2>{m.fb_portfolio()}</h2>
<p>{m.fb_portfolionote()}</p>
<div class="products">
  {#each brief.apps as a}
    <article class="sheet">
      <div class="split">
        <h3>
          {#if a.app && !scope.active}
            <a href={withApp('#/apps', a.app)}>{a.app}</a>
          {:else}
            {a.app || m.fb_other()}
          {/if}
        </h3>
        {#if a.comparable && a.has_ledger}
          <strong class:down={a.revenue < a.previous_revenue} class:up={a.revenue > a.previous_revenue}>
            {delta(a.revenue, a.previous_revenue).label}
          </strong>
        {/if}
      </div>
      {#if a.recorded_days > 0}
        <div class="figure">{money(a.revenue)}</div>
        <small>
          {a.comparable
            ? m.fb_vs({ value: money(a.previous_revenue) })
            : m.fb_partial({ n: a.recorded_days })}
        </small>
      {:else}
        <p>{m.fb_norevenue()}</p>
      {/if}
      <div class="facts">
        {#if a.downloads != null}<div>{m.fb_downloads()}<b>{count(a.downloads)}</b></div>{/if}
        {#if a.recorded_days > 0 && (a.units || a.refunds || a.downloads != null)}
          <div>{m.fb_units()}<b>{integer(a.units)}</b></div>
          <div>{m.fb_refunds()}<b>{integer(a.refunds)}</b></div>
        {/if}
        {#if a.active != null}<div>
            {m.fb_subs()}<b>{count(a.active)}</b><small>{a.active_as_of}</small>
          </div>{/if}
        {#if a.mrr != null}<div>{m.fb_mrr()}<b>{money(a.mrr)}</b><small>{a.mrr_as_of}</small></div>{/if}
        {#if a.rating != null}<div>
            {m.fb_rating()}<b>{a.rating.toFixed(1)} ★</b><small>{integer(a.ratings)} {m.fb_ratings()}</small>
          </div>{/if}
      </div>
      {#if a.usage}
        {@const u = a.usage}
        <div class="usage">
          <div class="kicker">{m.fb_usage()} · {u.days}/28 {m.fb_days()}</div>
          <p>{m.fb_engaged({ active: integer(u.active), date: u.as_of, activated: integer(u.activated) })}</p>
          {#if u.previous_retention != null}<small>
              {m.fb_prior_return({ rate: u.previous_retention.toFixed(1) })}
            </small>{/if}
          {#if u.retention != null}<p>
              {m.fb_returned({
                rate: u.retention.toFixed(1),
                n: integer(u.retained),
                total: integer(u.cohort),
              })}
            </p>{/if}
        </div>
      {/if}
      <details class="method">
        <summary>{m.fb_breakdown()}</summary>
        {#each a.sources as s}
          <div class="stat">
            <span>{sourceName(s.source)}</span><b>
              {money(s.revenue)}{#if a.comparable}<small>
                  {m.fb_vs({ value: money(s.previous_revenue) })}
                </small>{/if}
            </b>
          </div>
        {/each}
        {#if a.new_purchases != null || a.renewals != null || a.cancellations != null || a.expirations != null}
          <p>{m.fb_lifecycle()}</p>
          <div class="facts">
            <div>{m.fb_new()}<b>{count(a.new_purchases)}</b></div>
            <div>{m.fb_renewals()}<b>{count(a.renewals)}</b></div>
            <div>{m.fb_cancelled()}<b>{count(a.cancellations)}</b></div>
            <div>{m.fb_expired()}<b>{count(a.expirations)}</b></div>
          </div>
        {/if}
        {#if a.previous_mrr != null}<p>{m.fb_previous_mrr({ value: money(a.previous_mrr) })}</p>{/if}
        {#if a.low_reviews > 0}<p>{m.fb_low({ count: a.low_reviews })}</p>{/if}
        <div class="links">
          <a href={withApp('#/reviews', a.app)}>{m.tab_reviews()} ↗</a><a href={withApp('#/vault', a.app)}>
            {m.nav_money()} ↗
          </a><a href={withApp('#/radar', a.app)}>{m.nav_radar()} ↗</a>
        </div>
      </details>
      <div class="links">
        <a href={withApp('#/', a.app)}>{m.fb_brief()} →</a><a href={withApp('#/plan', a.app)}>
          {m.fb_scenario()} →
        </a>
      </div>
    </article>
  {:else}
    <p>{m.fb_noapps()}</p>
  {/each}
</div>
<details class="sheet input-panel">
  <summary>{m.fb_addusage()}</summary>
  <p>{m.fb_usagenote()}</p>
  <form
    onsubmit={(e) => {
      e.preventDefault()
      void save(e.currentTarget)
    }}
    onchange={() => (saved = '')}
  >
    <label>{m.fb_app()}<input required list="product-list" bind:value={product} maxlength="120" /></label>
    <datalist id="product-list">
      {#each scope.products as name}<option value={name}></option>{/each}
    </datalist>
    <label>{m.fb_day()}<input type="date" required bind:value={day} max={yesterday} /></label>
    {#key day + product}
      <label>
        {m.fb_daily()}<input type="number" name="active" min="0" required value={prior?.active} />
      </label>
      <label>
        {m.fb_activated()}<input type="number" name="activated" min="0" required value={prior?.activated} />
      </label>
      <label>
        {m.fb_cohort()}<input type="number" name="cohort" min="0" required value={prior?.cohort} />
      </label>
      <label>
        {m.fb_retained()}<input type="number" name="retained" min="0" required value={prior?.retained} />
      </label>
      <label>
        {m.fb_mrr()} ({brief.display_currency})<input
          type="number"
          name="mrr"
          min="0"
          step=".01"
          value={prior?.currency === brief.display_currency ? (prior.mrr ?? undefined) : undefined}
        />
      </label>
    {/key}
    <button class="main-link" disabled={busy}>{prior ? m.fb_replace() : m.fb_save()}</button>
    <span role="status">{saved}</span>
  </form>
</details>
