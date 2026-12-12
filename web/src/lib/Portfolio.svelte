<script lang="ts">
  import { audienceBasisLabel, sourceName } from './labels'
  import { m } from '../paraglide/messages'
  import type { Brief } from './brief'
  import { currencyCompact, delta, integer } from './types'
  import { scope } from './scope.svelte'
  import { withApp } from './route.svelte'

  let { brief }: { brief: Brief } = $props()
  const money = (v: number) => currencyCompact(v, brief.display_currency)
  const count = (v: number | null) => (v == null ? '—' : integer(v))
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
        {#if a.mrr != null}<div>{m.fb_mrr()}<b>{money(a.mrr)}</b><small>{a.mrr_source ? sourceName(a.mrr_source) + ' · ' : ''}{a.mrr_as_of}</small></div>{/if}
        {#if a.rating != null}<div>
            {m.fb_rating()}<b>{a.rating.toFixed(1)} ★</b><small>{integer(a.ratings)} {m.fb_ratings()}</small>
          </div>{/if}
      </div>
      {#if a.activity?.length}
        <div class="usage">
          <div class="kicker">{m.fb_activity()}</div>
          {#each a.activity as reading}
            <div class="stat">
              <span>
                {sourceName(reading.source)}
                <small>
                  {reading.basis === 'active_users'
                    ? reading.window_days ? m.fb_window({ days: reading.window_days }) : m.fb_daily()
                    : audienceBasisLabel(reading.basis)} · {reading.as_of}
                </small>
              </span>
              <b>{integer(reading.count)}</b>
            </div>
          {/each}
          {#if a.activity.length > 1}<small>{m.fb_overlap()}</small>{/if}
        </div>
      {/if}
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
