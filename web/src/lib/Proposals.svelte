<script lang="ts">
  import { onMount } from 'svelte'
  import { m } from '../paraglide/messages'
  import { getJSON, postJSON } from './api'
  import { withApp } from './route.svelte'
  import { dayLabel } from './types'
  import type { Metric } from './planning'

  type Proposal = { id: number; app: string; title: string; note: string; created: string; metric: Metric }
  const metrics = { revenue: m.fb_revenue, active: m.decision_active, units: m.fb_units, refunds: m.fb_refunds }
  let items = $state<Proposal[]>([])
  let error = $state('')
  let busy = $state(false)
  let saved = $state<Proposal>()
  let expanded = $state(0)
  let sequence = 0

  async function load() {
    try {
      const request = ++sequence
      const data = await getJSON<{ items: Proposal[] }>('/api/proposals')
      if (request !== sequence) return
      items = data.items
      window.dispatchEvent(new CustomEvent('loot:inbox', { detail: { pending: items.length } }))
    } catch {
      error = m.fb_proposals_failed()
    }
  }

  onMount(() => {
    void load()
    const timer = setInterval(() => {
      if (!busy && !document.hidden) void load()
    }, 60000)
    return () => { ++sequence; clearInterval(timer) }
  })

  async function decide(item: Proposal, decision: 'approve' | 'dismiss') {
    if (busy) return
    busy = true
    ++sequence
    error = ''
    saved = undefined
    try {
      await postJSON('/api/proposals/' + item.id, { decision })
      if (decision === 'approve') saved = item
      expanded = 0
    } catch (e) {
      error = e instanceof Error ? e.message : m.fb_proposals_failed()
    } finally {
      await load()
      busy = false
    }
  }
</script>

{#if items.length || error || saved}
  <section>
    <h2>{m.fb_proposals()} · {items.length}</h2>
    {#if items.length}<p>{m.fb_proposals_info()}</p>{/if}
    {#if saved}
      <p role="status">{m.fb_proposals_saved()}
        <a href={withApp('#/plan', saved.app)}>{m.nav_plan()} →</a>
      </p>
    {/if}
    {#if error}<p role="alert">{error}</p>{/if}
    {#each items as item (item.id)}
      <article>
        <div>
          <small>{item.app || m.scope_all_apps()} · {metrics[item.metric]()} · {dayLabel(item.created, true)}</small>
          <h3><bdi>{item.title}</bdi></h3>
        </div>
        <button aria-expanded={expanded === item.id} disabled={busy}
          onclick={() => expanded = expanded === item.id ? 0 : item.id}>
          {expanded === item.id ? m.fb_cancel() : m.fb_proposals_review()}
        </button>
        {#if expanded === item.id}
          <div class="review">
            <p><bdi>{item.note}</bdi></p>
            <p>{m.fb_proposals_scope({ metric: metrics[item.metric]() })}</p>
            <button class="approve" disabled={busy} onclick={() => decide(item, 'approve')}>{m.fb_proposals_start()}</button>
            <button disabled={busy} onclick={() => decide(item, 'dismiss')}>{m.fb_proposals_dismiss()}</button>
          </div>
        {/if}
      </article>
    {/each}
  </section>
{/if}

<style>
  section {
    border: 1px solid var(--border);
    background: var(--panel);
    border-radius: var(--radius);
    padding: 1rem 1.2rem;
    margin-block: 1rem;
    overflow-wrap: anywhere;
  }
  h2, h3 { font-size: 1.05rem; margin: 0; }
  p, small { color: var(--text-dim); }
  p { margin: 0.4rem 0; font-size: .91rem; line-height: 1.5; }
  article {
    border-top: 1px solid var(--border);
    padding-top: .85rem;
    margin-top: .85rem;
    display: flex;
    gap: .6rem;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
  }
  .review { width: 100%; }
  bdi { white-space: pre-line; }
  button { font-size: .87rem; }
  .approve { background: var(--text); color: var(--bg); margin: .45rem .5rem .45rem 0; }
  a { color: var(--accent); }
  [role="alert"] { color: var(--cursed); }
</style>
