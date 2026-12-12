<script lang="ts">
  import { onMount } from 'svelte'
  import { m } from '../paraglide/messages'
  import { getJSON, postJSON } from './api'
  import { currentLocale } from './locale'

  const kinds = {
    daily: m.fb_inbox_daily,
    weekly: m.fb_inbox_weekly,
    health: m.fb_inbox_health,
    radar: m.fb_inbox_radar,
    discover: m.fb_inbox_discover,
  }
  const statuses = { sent: m.fb_inbox_sent, pending: m.fb_inbox_pending, failed: m.fb_inbox_failed }
  type Settings = {
    time: string
    weekday: number
    zone: string
    daily: boolean
    weekly: boolean
    health: boolean
    radar: boolean
    webhook: boolean
  }
  type Message = {
    id: number
    title: string
    body: string
    created: number
    read: boolean
    kind: keyof typeof kinds
    delivery: '' | keyof typeof statuses
    link: string
  }
  type Inbox = {
    settings: Settings
    messages: Message[]
    unread: number
    webhook: 'off' | 'invalid' | 'private' | 'details' | 'demo'
  }
  const options = [
    ['daily', m.fb_inbox_daily_hint],
    ['weekly', m.fb_inbox_weekly_hint],
    ['health', m.fb_inbox_health_hint],
    ['radar', m.fb_inbox_radar_hint],
  ] as const
  const weekdays = Array.from({ length: 7 }, (_, n) =>
    new Date(Date.UTC(2024, 0, 7 + n)).toLocaleDateString(currentLocale(), { weekday: 'long', timeZone: 'UTC' }))
  const local = Intl.DateTimeFormat().resolvedOptions().timeZone
  const zones = ['UTC', local, ...(Intl.supportedValuesOf?.('timeZone') ?? [])]

  let inbox = $state<Inbox>()
  let draft = $state<Settings>()
  let error = $state('')
  let busy = $state(false)
  let saved = $state(false)
  let editing = $state(false)
  let unread = $state(false)
  let limit = $state(15)
  const messages = $derived((inbox?.messages ?? []).filter((item) => !unread || !item.read))
  const date = $derived(new Intl.DateTimeFormat(currentLocale(), {
    timeZone: inbox?.settings.zone, dateStyle: 'medium', timeStyle: 'short',
  }))
  let sequence = 0
  async function load(reset = false) {
    const seq = ++sequence
    try {
      const data = await getJSON<Inbox>('/api/inbox')
      if (seq !== sequence) return
      inbox = data
      if (!editing || reset || !draft) draft = { ...data.settings }
      error = ''
      window.dispatchEvent(new CustomEvent('loot:inbox', { detail: { unread: data.unread } }))
    } catch {
      if (seq === sequence) error = m.fb_inbox_error()
    }
  }
  onMount(() => {
    void load()
    const timer = setInterval(() => {
      if (!busy && !document.hidden) void load()
    }, 60000)
    return () => clearInterval(timer)
  })

  async function save(path: 'settings' | 'read', body: unknown) {
    if (busy) return
    busy = true
    saved = false
    sequence++
    try {
      await postJSON('/api/inbox/' + path, body)
      if (path === 'settings') {
        saved = true
        editing = false
      }
      await load(saved)
    } catch {
      error = m.fb_inbox_error_save()
    } finally {
      busy = false
    }
  }
</script>

<section>
  <div class="row">
    <div>
      <h2>{m.fb_inbox_updates()}</h2>
      <small>{m.fb_inbox_about()}</small>
    </div>
    {#if inbox && draft}
      <button aria-expanded={editing} onclick={() => {
        editing = !editing
        saved = false
        if (inbox) draft = { ...inbox.settings }
      }}>{m.fb_inbox_settings()}</button>
    {/if}
  </div>
  {#if error}
    <p role="alert">{error} <button disabled={busy} onclick={() => load()}>{m.radar_retry()}</button></p>
  {/if}
  {#if saved}<p role="status">{m.fb_inbox_saved()}</p>{/if}
  {#if inbox && draft}
    {#if editing}
      <form onsubmit={(e) => { e.preventDefault(); void save('settings', draft) }}>
        <div class="grid">
          {#each options as [key, hint]}
            <label class="choice">
              <input type="checkbox" bind:checked={draft[key]} />
              <span>{kinds[key]()}<small>{hint()}</small></span>
            </label>
          {/each}
        </div>
        <div class="grid timing">
          <label>{m.fb_inbox_schedule()}<input required type="time" bind:value={draft.time} /></label>
          <label>{m.fb_inbox_zone()}
            <select bind:value={draft.zone}>
              {#each Array.from(new Set([...zones, draft.zone])) as zone}<option value={zone}>{zone}</option>{/each}
            </select>
          </label>
          <label>{m.fb_inbox_day()}
            <select bind:value={draft.weekday} disabled={!draft.weekly}>
              {#each weekdays as day, index}<option value={index}>{day}</option>{/each}
            </select>
          </label>
        </div>
        <small>{m.fb_inbox_timing()}</small>
        {#if inbox.webhook === 'demo'}
          <p>{m.fb_inbox_demo()}</p>
        {:else}
          {#if inbox.webhook === 'off' || inbox.webhook === 'invalid'}
            <p>{inbox.webhook === 'off' ? m.fb_inbox_off() : m.fb_inbox_invalid()}</p>
          {:else}
            <label class="choice">
              <input type="checkbox" bind:checked={draft.webhook} />
              <span>{m.fb_inbox_send()}<small>{inbox.webhook === 'details' ? m.fb_inbox_details() : m.fb_inbox_private()}</small></span>
            </label>
          {/if}
          <a href="https://github.com/nickhirras/loot/blob/main/docs/notifications.md" target="_blank" rel="noopener noreferrer">{m.fb_inbox_setup()} ↗</a>
        {/if}
        <div class="row">
          <button type="button" disabled={busy} onclick={() => { editing = false }}>{m.fb_cancel()}</button>
          <button class="primary" type="submit" disabled={busy}>{m.fb_inbox_save()}</button>
        </div>
      </form>
    {/if}
    <div class="row">
      <div class="filters">
        <button aria-pressed={!unread} onclick={() => { unread = false; limit = 15 }}>{m.fb_inbox_all()}</button>
        <button aria-pressed={unread} onclick={() => { unread = true; limit = 15 }}>{m.fb_inbox_unread({ count: inbox.unread })}</button>
      </div>
      {#if inbox.unread}
        <button disabled={busy} onclick={() => save('read', { through: inbox?.messages[0].id, read: true })}>{m.fb_inbox_done()}</button>
      {/if}
    </div>
    {#each messages.slice(0, limit) as item (item.id)}
      <article class:unread={!item.read}>
        <div class="row meta">
          <b class:attention={item.kind === 'health'}>{kinds[item.kind]()}</b>
          <small>{date.format(item.created * 1000)} · {inbox.settings.zone}</small>
        </div>
        <h3>{item.title}</h3>
        <p>{item.body}</p>
        <div class="row bottom">
          <a href={item.link} onclick={() => { if (!item.read) void save('read', { id: item.id, read: true }) }}>{m.fb_inbox_open()} →</a>
          {#if item.delivery}<small class:attention={item.delivery === 'failed'}>{statuses[item.delivery]()}</small>{/if}
          <button disabled={busy} onclick={() => save('read', { id: item.id, read: !item.read })}>
            {item.read ? m.fb_inbox_unread_action() : m.fb_inbox_read()}
          </button>
        </div>
      </article>
    {:else}
      <p>{unread ? m.fb_inbox_caught() : m.fb_inbox_empty()}</p>
    {/each}
    {#if limit < messages.length}<button onclick={() => limit += 15}>{m.fb_inbox_more()}</button>{/if}
  {:else if !error}
    <p role="status">{m.radar_wait()}</p>
  {/if}
</section>

<style>
  section, article, form { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.85rem; overflow-wrap: anywhere; }
  section { margin-top: 1.5rem; }
  .row, .filters { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
  .row { justify-content: space-between; }
  article, form {
    padding: clamp(1rem, 2.5vw, 1.3rem);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--panel);
  }
  article { gap: 0.45rem; }
  article.unread { border-inline-start: 3px solid var(--accent); }
  .unread b::before { content: '● '; }
  h2, h3, p { margin: 0; }
  h2 { font-size: 1.28rem; }
  h3 { font-size: 1.12rem; line-height: 1.3; }
  small, p { color: var(--text-dim); }
  p { white-space: pre-line; line-height: 1.55; font-size: 0.92rem; max-width: 82ch; }
  small { font-size: 0.8rem; display: block; }
  .meta b { font-size: 0.81rem; color: var(--accent); }
  .meta b.attention, .attention { color: var(--legendary); }
  .bottom { margin-top: 0.28rem; }
  button, a { font-size: 0.85rem; }
  a, button[aria-pressed=true], button[aria-expanded=true], [role=status] { color: var(--accent); }
  button[aria-pressed=true], button[aria-expanded=true] { border-color: var(--accent); }
  button.primary { background: var(--text); color: var(--bg); font-weight: 600; }
  [role=alert] { color: var(--cursed); }
  .grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0.8rem; }
  .timing { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  label { display: grid; gap: 0.35rem; font-size: 0.91rem; }
  .choice { display: flex; align-items: flex-start; gap: 0.55rem; }
  .choice small { margin-top: 0.2rem; }
  input[type=checkbox] { flex-shrink: 0; width: 1.1rem; height: 1.1rem; accent-color: var(--accent); }
  input[type=time], select {
    min-width: 0; width: 100%; font: inherit; color: var(--text); background: var(--bg);
    padding: 0.55rem; border-radius: var(--radius-sm); border: 1px solid var(--border);
  }
  @media(max-width: 630px) {
    .grid { grid-template-columns: minmax(0, 1fr); }
  }
</style>
