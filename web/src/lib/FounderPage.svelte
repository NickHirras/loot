<script lang="ts">
  import WeeklyReview from './WeeklyReview.svelte'
  import ProductHealth from './ProductHealth.svelte'
  import Coverage from './Coverage.svelte'
  import { onMount } from 'svelte'
  import { m } from '../paraglide/messages'
  import { getJSON } from './api'
  import { scope } from './scope.svelte'
  import { withApp } from './route.svelte'
  import { currencyCompact, delta, dayLabel, integer } from './types'
  import { tabLabel } from './labels'
  import type { Brief, Alert } from './brief'
  import { risingPeer } from './market'
  import type { Plan, Watch } from './planning'
  import Portfolio from './Portfolio.svelte'
  import PlanPage from './PlanPage.svelte'
  import './founder.css'

  let { page }: { page: 'overview' | 'apps' | 'plan' } = $props()
  const section = $derived(page === 'overview' ? m.fb_brief() : tabLabel(page))
  let brief = $state<Brief>()
  let plan = $state<Plan>()
  let radar = $state<Watch[]>([])
  let failed = $state(false)
  let radarError = $state(false)
  let busy = $state(false)
  let hidden = $state<string[]>([])
  let expanded = $state(0)
  let stopped = false
  const ready = $derived(plan?.items.filter((i) => i.kind === 'experiment' && !i.done && plan?.checks[i.id]) ?? [])
  const total = $derived(brief?.total)
  const watch = $derived(risingPeer(radar))
  const money = (v: number) => currencyCompact(v, brief?.display_currency ?? 'USD')
  const key = (a: Alert) => JSON.stringify([scope.current, brief?.to, a.title, a.evidence])
  const actions = $derived((brief?.alerts ?? []).filter((a) => !hidden.includes(key(a))))
  const comparison = $derived((brief?.apps ?? []).filter((a) => a.comparable && a.has_ledger))
  const maxMove = $derived(Math.max(1, ...comparison.map((a) => Math.abs(a.revenue - a.previous_revenue))))
  function hide(a: Alert) {
    hidden = [...hidden, key(a)]
    expanded = 0
  }
  async function refresh() {
    if (busy || stopped) return
    busy = true
    const query = '?app=' + encodeURIComponent(scope.current)
    const [report, notes, board] = await Promise.allSettled([
      getJSON<Brief>('/api/brief' + query),
      getJSON<Plan>('/api/plan' + query),
      getJSON<{ targets: Watch[] }>('/api/radar' + query + '&summary=1'),
    ])
    if (stopped) return
    failed = report.status === 'rejected' || notes.status === 'rejected'
    if (report.status === 'fulfilled') brief = report.value
    if (notes.status === 'fulfilled') plan = notes.value
    radarError = board.status === 'rejected'
    if (board.status === 'fulfilled') radar = board.value.targets
    busy = false
  }
  onMount(() => {
    void refresh()
    const timer = setInterval(() => {
      if (!document.hidden && page !== 'plan') void refresh()
    }, 300000)
    return () => {
      stopped = true
      clearInterval(timer)
    }
  })
</script>

<main class="founder">
  {#if failed}
    <p role="alert">{m.fb_failed()} <button onclick={refresh}>{m.fb_retry()}</button></p>
  {/if}
  {#if brief && total && plan}
    <div class="mast">
      {#if scope.active}
        <nav class="kicker" aria-label={m.scope_menu_label()}>
          <a href={page === 'overview' ? '#/' : '#/' + page} title={m.scope_all_apps()}>{section}</a>
          <span aria-hidden="true">/</span>
          <bdi aria-current="page">{scope.label}</bdi>
        </nav>
      {:else}
        <div class="kicker">{section} <span aria-hidden="true">/</span> {scope.label}</div>
      {/if}
      <div class="dates">{dayLabel(brief.from)} – {dayLabel(brief.to, true)} <span>·</span> {m.fb_utc()}</div>
    </div>
    {#if page === 'plan'}
      <PlanPage {plan} {brief} {refresh} />
    {:else if page === 'apps'}
      <div class:focused-app={scope.active}>
        <section class="portfolio"><Portfolio {brief} /></section>
        <ProductHealth />
      </div>
      {#key scope.current}<Coverage />{/key}
    {:else}
      <section class="hero">
        <div>
          <h2>{brief.headline}</h2>
          <p>{brief.summary}</p>
          <div class="links">
            <a class="main-link" href={scope.link('#/apps')}>{m.fb_compare()} →</a>
            <a href={scope.link('#/ask?question=' + encodeURIComponent(m.fb_question()))}>
              ✧ {m.fb_explain()}
            </a>
          </div>
        </div>
        {#if !total.comparable && total.has_ledger}
          <div class="drivers recorded">
            <div class="kicker">{m.fb_recorded()}</div>
            {#each brief.apps.filter((a) => a.has_ledger) as a}
              <a href={withApp('#/apps', a.app)}>
                <span>{a.app || m.fb_other()}</span>
                <small>{a.recorded_days}/28 {m.fb_days()}</small>
                <b>{a.recorded_days ? money(a.revenue) : '—'}</b>
              </a>
            {/each}
          </div>
        {:else if comparison.length > 1 && !scope.active}
          <div class="drivers">
            <div class="kicker">{m.fb_drivers()}</div>
            {#each comparison as row}
              {@const change = row.revenue - row.previous_revenue}
              <a href={withApp('#/apps', row.app)}>
                <span>{row.app}</span>
                <div class="rail">
                  <i class:loss={change < 0} style:width={(Math.abs(change) / maxMove) * 49 + '%'}></i>
                </div>
                <b class:down={change < 0}>{change > 0 ? '+' : ''}{money(change)}</b>
              </a>
            {/each}
          </div>
        {:else if total.comparable && total.has_ledger}
          {@const scale = Math.max(1, ...total.weeks.map(Math.abs))}
          <div class="drivers">
            <div class="kicker">{m.fb_weeks()}</div>
            <div class="weekly">
              {#each total.weeks as value, i}
                <div
                  class:recent={i > 3}
                  class:negative={value < 0}
                  style:height={(Math.abs(value) / scale) * 100 + '%'}
                >
                  <small>{money(value)}</small>
                </div>
              {/each}
            </div>
          </div>
        {/if}
      </section>
      <details class="method">
        <summary>
          {m.fb_period({
            previous: dayLabel(brief.previous_from) + ' – ' + dayLabel(brief.previous_to),
          })}{brief.warnings.length ? ' · ' + m.fb_notes({ count: brief.warnings.length }) : ''}
        </summary>
        <p>{m.fb_method()}</p>
        {#each brief.warnings as warning}<p>{warning}</p>{/each}
      </details>
      <WeeklyReview app={scope.current} />
      <details class="quality">
        <summary>
          <b>{m.quality_title()}</b>
          {#if brief.diagnostics.length}<span>{m.quality_open({ count: brief.diagnostics.length })}</span>{/if}
        </summary>
        {#each brief.diagnostics as check}
          <div class="finding">
            <strong>{check.app ? check.app + ' · ' : ''}{check.title}</strong>
            <p>{check.evidence} {check.action}</p>
            {#if check.tab}<a href={withApp('#/' + check.tab, check.app)}>{tabLabel(check.tab)} →</a>{/if}
          </div>
        {:else}
          <p>{m.quality_ok()}</p>
        {/each}
      </details>
      {#if ready.length}
        <div class="sheet">
          <h3>{m.decision_recent()} · {ready.length}</h3>
          <p>{ready[0].title}</p>
          <a href={scope.link('#/plan')}>{m.decision_link()} →</a>
        </div>
      {/if}
      <div class="columns">
        <section class="sheet">
          <div class="split">
            <h3>{m.fb_focus()}</h3>
            {#if hidden.length}<button class="plain" onclick={() => (hidden = [])}>
                {m.fb_restore()}
              </button>{/if}
          </div>
          {#each actions as a, index (a.title + a.app + index)}
            <article class="focus">
              <button
                class="disclose"
                aria-expanded={index === expanded}
                onclick={() => (expanded = expanded === index ? -1 : index)}
              >
                <span class="num" class:warn={a.kind === 'attention'}>{index + 1}</span>
                <strong>{a.title}</strong>
                <span>{index === expanded ? '−' : '+'}</span>
              </button>
              {#if expanded === index}
                <div class="body">
                  <p>{a.evidence}</p>
                  <p class="next">{a.action}</p>
                  <div class="links">
                    <a href={withApp('#/' + a.tab, a.app || scope.current)}>{tabLabel(a.tab)} ↗</a>
                    <a
                      href={withApp(
                        '#/plan?experiment=' +
                          encodeURIComponent(a.title) +
                          '&note=' +
                          encodeURIComponent(a.action),
                        a.app || scope.current,
                      )}
                    >
                      {m.fb_experiment()}
                    </a>
                    <button class="plain" onclick={() => hide(a)}>{m.fb_hide()}</button>
                  </div>
                </div>
              {/if}
            </article>
          {:else}
            <p>{hidden.length ? m.fb_clear() : m.fb_quiet()}</p>
          {/each}
          {#if watch}
            <a class="signal" href={withApp('#/radar', watch.app || scope.current)}>
              <span class="kicker">{m.fb_watch()}</span>
              <strong>{watch.name} ↗</strong>
              <small>
                {m.fb_watch_detail({
                  metric: watch.metric,
                  now: watch.weekly ?? '—',
                  before: watch.prior_weekly ?? '—',
                  date: watch.as_of,
                })}
              </small>
            </a>
          {:else if radarError}
            <p>{m.fb_radar_error()}</p>
          {:else}
            <a class="signal" href={scope.link('#/radar')}>{m.fb_radar()} →</a>
          {/if}
        </section>
        <aside class="sheet">
          <h3>{m.fb_business()}</h3>
          {#if total.pace_30 !== null}
            <a class="signal pace" href={scope.link('#/plan')}>
              <span class="kicker">{m.fb_pace()} ↗</span>
              <strong>{money(total.pace_30)}</strong>
              <small>{m.fb_assumption()}</small>
              {#if total.forecast?.[0]}
                {@const range = total.forecast[0]}
                <small>{m.forecast_link()} · {money(range.low)} – {money(range.high)}</small>
              {/if}
            </a>
          {:else if total.recorded_days > 0}
            <a class="signal" href={scope.link('#/plan')}>
              <strong>{m.fb_modelpace()} ↗</strong>
              <small>{m.fb_incomplete()}</small>
            </a>
          {/if}
          {#if total.mrr != null}
            <a class="stat" href={scope.link('#/apps')}>
              <span>{m.fb_mrr()}<small>{total.mrr_as_of}</small></span>
              <b>{money(total.mrr)}</b>
            </a>
          {/if}
          {#if total.active != null}
            <a class="stat" href={scope.link('#/apps')}>
              <span>{m.fb_subs()}<small>{total.active_as_of}</small></span>
              <b>
                {integer(total.active)}{#if total.previous_active != null}<small>
                    {delta(total.active, total.previous_active).label}
                  </small>{/if}
              </b>
            </a>
          {/if}
          {#if brief.social}
            {@const social = brief.social}
            <a class="stat" href={scope.link('#/brand')}>
              <span>
                {m.fb_follows()}<small>
                  {social.comparable
                    ? m.fb_vs({ value: integer(social.previous_net_followers) })
                    : social.as_of}
                </small>
              </span>
              <b>{social.net_followers > 0 ? '+' : ''}{integer(social.net_followers)} ↗</b>
            </a>
          {/if}
          {#if brief.ads && brief.ads.spend != null}
            {@const ads = brief.ads}
            <a class="stat" href={scope.link('#/road')}>
              <span>
                {m.fb_spend()}<small>
                  {ads.conversions == null
                    ? m.fb_unknown()
                    : (ads.conversion_label || m.fb_results()) + ' · ' + integer(ads.conversions)}
                </small>
              </span>
              <b>{money(brief.ads.spend)} ↗</b>
            </a>
          {/if}
          <div class="links">
            <a href={scope.link('#/vault')}>{m.fb_ledger()} →</a><a href={scope.link('#/feed')}>
              {m.fb_live()} →
            </a>
          </div>
        </aside>
      </div>
    {/if}
  {:else if !failed}
    <p role="status">{m.fb_loading()}</p>
  {/if}
</main>
