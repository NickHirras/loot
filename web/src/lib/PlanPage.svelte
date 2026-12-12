<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { m } from '../paraglide/messages'
  import { scope } from './scope.svelte'
  import { postJSON, request } from './api'
  import { currencyCompact, dayLabel } from './types'
  import type { Brief } from './brief'
  import { newEntry, projection, type Entry, type Kind, type Plan } from './planning'
  let { plan, brief, refresh }: { plan: Plan; brief: Brief; refresh: () => Promise<void> } = $props()
  let assumeZero = $state(false)
  let shift = $state(0)
  let days = $state(30)
  let adjustment = $state(0)
  let busy = $state(false)
  let error = $state('')
  let editing = $state<Entry>()
  let confirm = $state(0)
  const params = new URLSearchParams(location.hash.split('?')[1] ?? '')
  if (params.get('experiment')) {
    const metric = params.get('metric')
    editing = {
      ...newEntry('experiment', scope.current),
      title: params.get('experiment')!.slice(0, 150),
      metric: metric === 'units' || metric === 'refunds' || (metric === 'active' && scope.current) ? metric : 'revenue',
      note: params.get('note') ?? '',
    }
    history.replaceState(null, '', scope.link('#/plan'))
    onMount(() => document.querySelector('.founder .log')?.scrollIntoView({ block: 'center' }))
  }
  const kinds: Record<Kind, () => string> = {
    experiment: m.fb_test,
    goal: m.fb_goal,
    expense: m.fb_expense,
    release: m.fb_release,
    context: m.fb_context,
    note: m.fb_note,
  }
  const code = $derived(brief.display_currency)
  const money = (v: number) => currencyCompact(v, code)
  const base = $derived(brief.total)
  const forecast = $derived(base.forecast?.find((v) => v.days === days))
  const metrics = { revenue: m.fb_revenue, units: m.fb_paid_units, refunds: m.fb_refunds, active: m.decision_active }
  const target = $derived(projection(base, days, shift, assumeZero))
  const expenses = $derived(
    plan.items.filter((i) => i.kind === 'expense' && i.day >= brief.from && i.day <= brief.to),
  )
  const cost = $derived(expenses.filter((i) => i.currency === code).reduce((n, i) => n + i.amount, 0))
  const spend = $derived(brief.ads?.spend)
  const missing = $derived(expenses.some((i) => i.currency !== code) || (brief.ads != null && spend == null))
  const strategy = $derived(plan.items.filter((i) => !i.done && (i.kind === 'goal' || i.kind === 'context')))
  async function begin(kind: Kind, item?: Entry) {
    editing = item ? { ...item } : newEntry(kind, scope.current)
    confirm = 0
    error = ''
    await tick()
    document.querySelector<HTMLInputElement>('.log input[name="title"]')?.focus()
    document.querySelector('.log')?.scrollIntoView({ block: 'center' })
  }
  function close() {
    editing = undefined
    confirm = 0
    error = ''
  }
  async function save(item: Entry, remove = false) {
    if (busy) return
    busy = true
    error = ''
    try {
      if (remove) {
        const res = await request('/api/plan/' + item.id, { method: 'DELETE' })
        if (!res.ok) throw new Error(m.fb_failed())
      } else await postJSON('/api/plan', item)
      close()
      await refresh()
    } catch (e) {
      error = e instanceof Error ? e.message : m.fb_failed()
    } finally {
      busy = false
    }
  }
</script>

<h2>{m.fb_outlook()}</h2>
<section class="sheet priorities">
  <div class="split">
    <h3>{m.fb_strategy_title()}</h3>
    {#if !editing}
      <div class="links">
        <button class="plain" onclick={() => begin('context')}>+ {m.fb_strategy_add()}</button>
        <button class="plain" onclick={() => begin('goal')}>+ {m.fb_strategy_goal()}</button>
      </div>
    {/if}
  </div>
  {#if strategy.length}
    <details>
      <summary>{m.fb_strategy_show({ count: strategy.length })}</summary>
      {#each strategy as entry}
        <div class="entry">
          <div class="split">
            <small>{entry.app || m.scope_all_apps()} · {kinds[entry.kind]()}</small>
            {#if !editing}<button class="plain" onclick={() => begin(entry.kind, entry)}>{m.fb_edit()}</button>{/if}
          </div>
          <b>{entry.title}</b>
          {#if entry.kind === 'goal'} · {currencyCompact(entry.amount, entry.currency)} · {dayLabel(entry.day, true)}{/if}
          {#if entry.note}<p>{entry.note}</p>{/if}
        </div>
      {/each}
    </details>
  {:else}
    <p>{m.fb_strategy_hint()}</p>
  {/if}
</section>
<section class="sheet outlook">
  <div class="split">
    <h3>{m.forecast_title()}</h3>
    <select aria-label={m.fb_horizon()} bind:value={days}>
      {#each [30, 90, 365] as d}<option value={d}>{d} {m.fb_days()}</option>{/each}
    </select>
  </div>
  {#if forecast}
    <div class="estimates">
      {#each [[m.forecast_low(), money(forecast.low)], [m.forecast_mid(), money(forecast.expected)], [m.forecast_high(), money(forecast.high)]] as pair}
        <div><small>{pair[0]}</small><b>{pair[1]}</b></div>
      {/each}
    </div>
    <small>{m.forecast_caption({ days })}</small>
    {#if days === 365}<p>{m.forecast_too_long()}</p>{/if}
    <details class="method">
      <summary>{m.forecast_basis()}</summary>
      <p>{m.forecast_method()}</p>
      <p>{m.forecast_backtest({ prior: money(base.previous_revenue), actual: money(base.revenue) })}</p>
    </details>
  {:else}
    <p>{base.comparable ? m.forecast_sparse() : m.forecast_missing({ n: base.reported_days })}</p>
  {/if}
</section>
<div class="columns planning">
  <section class="sheet">
    <h3>{m.fb_scenario()} · {days} {m.fb_days()}</h3>
    <small>{m.forecast_pace()}</small>
    {#if base.pace_30 == null && base.recorded_days > 0}
      <div class="usage">
        <p>{m.fb_gaps({ n: base.recorded_days })}</p>
        <label><input type="checkbox" bind:checked={assumeZero} /> {m.fb_assume()}</label>
      </div>
    {/if}
    {#if target !== null}
      <div class="figure">{money(target)}</div>
      <small>
        {base.pace_30 == null
          ? m.fb_conditional()
          : m.fb_baseline({ value: money(projection(base, days, 0, assumeZero) ?? 0) })}
      </small>
      <label class="slider">
        {m.fb_shift()} <b>{shift > 0 ? '+' : ''}{shift}%</b>
        <input type="range" min="-100" max="200" step="5" bind:value={shift} />
      </label>
      <p>{m.fb_formula({ daily: money(base.revenue / 28), days })}</p>
      <div class="links">
        <button class="plain" onclick={() => (shift = 0)}>{m.fb_reset()}</button><a
          href={scope.link('#/quests')}
        >
          {m.tab_quests()} →
        </a>
      </div>
    {:else if !base.recorded_days}
      <p>{m.fb_nopace()}</p>
    {/if}
    {#if base.active != null}
      <details class="method">
        <summary>{m.fb_modelsubs()}</summary>
        <label>
          {m.fb_netsubs()}<input type="number" min={-base.active} max="1000000" bind:value={adjustment} />
        </label>
        <p>
          {m.fb_subprojection({
            n: Math.max(0, Math.round(base.active + ((adjustment || 0) * days) / 30)),
            days,
          })}
        </p>
      </details>
    {/if}
  </section>
  <section class="sheet">
    <div class="split">
      <h3>{m.fb_balance()}</h3>
      {#if !editing}<button class="plain" onclick={() => begin('expense')}>+ {m.fb_expense()}</button>{/if}
    </div>
    <div class="stat">{m.fb_revenue()}<b>{base.recorded_days ? money(base.revenue) : '—'}</b></div>
    <div class="stat">{m.fb_spend()}<b>{spend == null ? '—' : money(spend)}</b></div>
    {#if expenses.length}<div class="stat">{m.fb_cost()}<b>{money(cost)}</b></div>
    {:else}<small>{m.fb_missing_expenses()}</small>{/if}
    {#if base.recorded_days && !missing && (expenses.length || spend != null)}
      <div class="stat">{m.fb_left()}<b>{money(base.revenue - cost - (spend ?? 0))}</b></div>
    {/if}
    <small>{missing ? m.fb_currency() : m.fb_exclusions()}</small>
  </section>
</div>
<section class="sheet log">
  <div class="split">
    <h3>{m.fb_journal()}</h3>
    {#if !editing}<button class="main-link" onclick={() => (editing = newEntry('experiment', scope.current))}>
        + {m.fb_add()}
      </button>{/if}
  </div>
  {#if error}<p role="alert">{error}</p>{/if}
  {#if editing}
    {@const entry = editing}
    <form
      onsubmit={(e) => {
        e.preventDefault()
        void save(entry.kind === 'experiment' ? entry : { ...entry, metric: undefined })
      }}
    >
      <label>
        {m.fb_kind()}
        <select bind:value={entry.kind} disabled={!!entry.id}>
          {#each Object.entries(kinds).filter(([key]) => key !== 'release' || entry.kind === key) as [value, label]}<option {value}>{label()}</option>{/each}
        </select>
      </label>
      <label>
        {entry.kind === 'goal' ? m.fb_due() : m.fb_day()}<input type="date" required bind:value={entry.day} />
      </label>
      {#if entry.kind === 'context'}
        <small class="full">{entry.app ? m.fb_strategy_scoped({ app: entry.app }) : m.fb_strategy_global()} {m.fb_strategy_privacy()}</small>
      {/if}
      <label class="full">{m.fb_title()}<input name="title" required maxlength="150" bind:value={entry.title} /></label>
      {#if entry.kind === 'experiment'}
        <label class="full">
          {m.decision_metric()}
          <select value={entry.metric || 'revenue'} onchange={(e) => { entry.metric = e.currentTarget.value as keyof typeof metrics }}>
            {#each Object.entries(metrics) as [key, label]}
              {#if entry.app || key !== 'active'}<option value={key}>{label()}</option>{/if}
            {/each}
          </select>
          {#if entry.metric === 'active'}<small>{m.decision_active_hint()}</small>{/if}
        </label>
      {/if}
      {#if entry.kind === 'goal' || entry.kind === 'expense'}
        <label class="full">
          {entry.kind === 'goal' ? m.fb_target() : m.fb_expense()} ({code})<input
            type="number"
            min="0.01"
            max="1000000000000"
            step=".01"
            required
            bind:value={entry.amount}
          />
        </label>
      {/if}
      <label class="full">
        {entry.kind === 'context' ? m.fb_strategy_note() : entry.kind === 'experiment' ? m.fb_hypothesis() : m.fb_note()}<textarea
          maxlength="2000"
          rows="2"
          placeholder={entry.kind === 'context' ? m.fb_strategy_example() : undefined}
          bind:value={entry.note}></textarea>
      </label>
      {#if entry.kind === 'experiment' || entry.kind === 'release' || entry.kind === 'goal'}
        <label class="full">
          {m.fb_outcome()}<textarea maxlength="2000" rows="2" bind:value={entry.outcome}></textarea>
        </label>
        <label><input type="checkbox" bind:checked={entry.done} /> {m.fb_done()}</label>
      {/if}
      <div class="links full">
        <button class="main-link" disabled={busy}>{m.fb_save()}</button>
        <button type="button" disabled={busy} onclick={close}>{m.fb_cancel()}</button>
        {#if entry.id}
          <button
            type="button"
            disabled={busy}
            onclick={() => (confirm === entry.id ? save(entry, true) : (confirm = entry.id))}
          >
            {confirm === entry.id ? m.fb_sure() : m.fb_delete()}
          </button>
        {/if}
        <small>{entry.app || m.scope_all_apps()}</small>
      </div>
    </form>
  {:else}
    <p>{m.fb_memory()}</p>
    {#each plan.items as item (item.id)}
      {@const business = item.app ? brief.apps.find((a) => a.app === item.app) : base}
      <div class="entry">
        <div class="split">
          <small>
            {dayLabel(item.day, true)} · {kinds[item.kind]()} · {item.app || m.scope_all_apps()}
            {item.done ? '✓' : ''}
          </small>
          {#if item.id < 0}
            <small>GitHub</small>
          {:else}
            <button class="plain" onclick={() => (editing = { ...item })}>{m.fb_edit()}</button>
          {/if}
        </div>
        <strong>{item.title} {item.amount ? currencyCompact(item.amount, item.currency) : ''}</strong>
        {#if item.kind === 'goal' && business?.pace_30 != null && item.currency === code && !item.done}
          <p>{m.fb_progress({ rate: Math.round((100 * business.pace_30) / item.amount) })}</p>
          <progress value={Math.max(0, business.pace_30)} max={item.amount}></progress>
        {/if}
        {#if item.note}<p>{item.note}</p>{/if}
        {#if plan.reviews[item.id]}
          {@const review = plan.reviews[item.id]}
          {@const check = plan.checks[item.id]}
          <div class="decision">
            <small>{metrics[item.metric || 'revenue']()}</small>
            {#if check}
              {@const fmt = check.metric === 'revenue' ? money : (v: number) => v.toLocaleString()}
              <b class:down={review.status === 'declined'} class:up={review.status === 'improved'}>
                {review.status === 'improved' ? m.decision_better() : review.status === 'declined' ? m.decision_worse() : m.decision_flat()}
                · {fmt(check.before)} → {fmt(check.after)}
              </b>
              <small>{m.decision_scope()}</small>
              {#if review.overlap}<p>{m.decision_overlap()}</p>
              {:else if !item.done}
                <p>{review.status === 'improved' ? m.decision_keep() : review.status === 'declined' ? m.decision_rethink() : m.decision_neutral()}</p>
              {/if}
            {:else if review.status === 'pending'}
              <small>{m.decision_pending({ date: dayLabel(review.available, true) })}</small>
            {:else}
              <small>{m.decision_incomplete({ count: review.covered })} {m.decision_wait()}</small>
            {/if}
          </div>
        {/if}
        {#if item.outcome}<p class="up">{m.fb_outcome()} · {item.outcome}</p>{/if}
      </div>
    {/each}
  {/if}
</section>

<style>
  .priorities { margin-bottom: 1rem; }
  .priorities .split { flex-wrap: wrap; }
  .priorities .split .links { margin-top: 0; }
  .priorities details, .priorities p { margin-top: 0.55rem; }
  .priorities summary { cursor: pointer; color: var(--text-dim); font-size: .9rem; }
</style>
