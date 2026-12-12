<script lang="ts">
  import { m } from '../paraglide/messages'
  import { dayLabel } from './types'
  import { changesFor, type Change } from './market'
  import type { Watch } from './planning'

  let { targets, inspect }: { targets: Watch[]; inspect: (id: string) => void } = $props()
  const fields: Record<Change['field'], () => string> = {
    version: m.radar_move_version, price: m.radar_move_price, title: m.radar_move_title,
    positioning: m.radar_move_positioning, genre: m.radar_move_genre,
  }
  let field = $state('')
  let query = $state('')
  let limit = $state(15)
  const events = $derived(changesFor(targets, field, query))
</script>

<p>{m.radar_move_help()}</p>
<div class="filters">
  <input type="search" aria-label={m.radar_move_search()} placeholder={m.radar_move_search()} bind:value={query} />
  <select aria-label={m.radar_move_filter()} bind:value={field}>
    <option value="">{m.radar_move_all()}</option>
    {#each Object.entries(fields) as [key, label]}<option value={key}>{label()}</option>{/each}
  </select>
</div>
{#each events.slice(0, limit) as { target, change }}
  <article>
    <header>
      <div>
        <small>{target.app || m.radar_none()} · {target.kind === 'apple' ? 'Apple App Store' : 'Google Play'} · {target.country}</small>
        <h2>{target.name}</h2>
      </div>
      <button onclick={() => inspect(target.id)}>{m.radar_details()} →</button>
    </header>
    <div class="type">{fields[change.field]()}</div>
    <div class="diff">
      <div><small>{dayLabel(change.previous_day, true)}</small><bdi>{change.before}</bdi></div>
      <div><small>{dayLabel(change.day, true)}</small><bdi>{change.after}</bdi></div>
    </div>
  </article>
{:else}
  <p role="status">{field || query ? m.radar_no_results() : m.radar_move_empty()}</p>
{/each}
{#if events.length > limit}<button onclick={() => limit += 15}>{m.radar_move_more()}</button>{/if}

<style>
  p, small { color: var(--text-dim); }
  p { max-width: 75ch; font-size: 0.92rem; }
  .filters, .diff { display: grid; grid-template-columns: minmax(0, 1fr) 14rem; gap: 0.65rem; }
  input, select {
    background: var(--bg); color: var(--text); min-width: 0;
    padding: 0.65rem; border: 1px solid var(--border); border-radius: var(--radius-sm);
  }
  input, select, button { font-size: 0.88rem; }
  article {
    background: var(--panel); padding: 1rem; margin: 0.8rem 0;
    border: 1px solid var(--border); border-radius: var(--radius);
  }
  header { display: flex; gap: 0.6rem; align-items: center; flex-wrap: wrap; justify-content: space-between; }
  h2 { font-size: 1.05rem; margin: 0.15rem 0; }
  .type { margin: 0.75rem 0 0.35rem; font-weight: 600; font-size: 0.88rem; }
  .diff { grid-template-columns: repeat(2, minmax(0, 1fr)); font-size: 0.93rem; }
  .diff div { padding: 0.7rem; border-radius: var(--radius-sm); background: var(--bg); }
  .diff div + div { background: color-mix(in oklab, var(--accent) 7%, var(--panel)); }
  small { display: block; font-size: 0.8rem; margin-bottom: 0.15rem; }
  @media(max-width: 600px) { .filters, .diff { grid-template-columns: minmax(0, 1fr); } }
</style>
