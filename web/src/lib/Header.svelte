<script lang="ts">
  import { onMount } from 'svelte'
  import { getJSON } from './api'
  import ChestIcon from './ChestIcon.svelte'
  import { TABS, router } from './route.svelte'
  import ScopeSelect from './ScopeSelect.svelte'
  import { scope } from './scope.svelte'
  import { loot } from './state.svelte'
  import { road } from './road.svelte'
  import { brand } from './brand.svelte'
  import { RARITIES, integer } from './types'
  import { rarityLabel, tabLabel } from './labels'
  import { m } from '../paraglide/messages'

  let unread = $state(0)
  let pending = $state(0)
  onMount(() => {
    let reads = 0, proposals = 0
    function refresh() {
      if (document.hidden) return
      const request = ++reads, queued = ++proposals
      void getJSON<{ unread: number }>('/api/inbox?summary=1')
        .then((data) => { if (reads === request) unread = data.unread }).catch(() => {})
      void getJSON<{ pending: number }>('/api/proposals?summary=1')
        .then((data) => { if (proposals === queued) pending = data.pending }).catch(() => {})
    }
    function changed(e: Event) {
      // Don't let a slower summary overwrite a newer local decision.
      const v = (e as CustomEvent).detail
      if (typeof v.unread === 'number') { ++reads; unread = v.unread }
      if (typeof v.pending === 'number') { ++proposals; pending = v.pending }
    }
    refresh()
    const timer = setInterval(refresh, 60000)
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('loot:inbox', changed)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', refresh)
      window.removeEventListener('loot:inbox', changed)
    }
  })
  const xp = $derived(loot.stats?.total_xp ?? 0)
  const totalDrops = $derived(loot.stats?.total_drops ?? 0)
  const countries = $derived(loot.stats?.countries_count ?? 0)

  /** A soft level curve: every level costs a bit more than the last. */
  const level = $derived(Math.max(1, Math.floor(Math.sqrt(xp / 100)) + 1))
  const levelFloor = $derived((level - 1) ** 2 * 100)
  const levelCeil = $derived(level ** 2 * 100)
  const progress = $derived(
    levelCeil > levelFloor ? Math.min(100, ((xp - levelFloor) / (levelCeil - levelFloor)) * 100) : 0,
  )

  function statusLabel(source: { last_error: string; token_warning?: string; last_poll_at: string | null; mode: string }): string {
    if (source.last_error) return m.header_status_error()
    if (source.token_warning) return m.header_status_warning()
    if (source.mode === 'webhook') return m.header_status_listening()
    return source.last_poll_at ? m.header_status_ok() : m.header_status_waiting()
  }

  /**
   * Sources fold behind a single status pill so the sticky header stays compact
   * even with a dozen integrations; clicking opens a popover (inline on phones).
   */
  let sourcesOpen = $state(false)
  let sourcesEl = $state<HTMLDivElement | null>(null)

  /**
   * The Road only exists once an ads source has reported something. Until the
   * first answer it stays hidden, so a Loot without ads never sees the tab
   * appear and vanish; one that does have ads sees it arrive once. Being on
   * the page keeps it, so its own tab never disappears from under you.
   */
  const tabs = $derived(
    TABS.filter(
      (t) =>
        (t.id !== 'road' || road.enabled === true || router.tab === 'road') &&
        (t.id !== 'brand' || brand.enabled === true || router.tab === 'brand'),
    ),
  )
  const primary = ['overview', 'apps', 'brand', 'road', 'vault', 'radar', 'plan', 'ask']
  let more = $state(false)
  const brokenSources = $derived(loot.sources.filter((s) => !!s.last_error).length)
  const warningSources = $derived(loot.sources.filter((s) => !s.last_error && !!s.token_warning).length)
</script>

<svelte:window
  onhashchange={() => { more = false; sourcesOpen = false }}
  onclick={(e) => {
    if (!(e.target instanceof Element && e.target.closest('.more-button'))) more = false
    if (sourcesOpen && sourcesEl && e.target instanceof Node && !sourcesEl.contains(e.target)) {
      sourcesOpen = false
    }
  }}
  onkeydown={(e) => {
    if (e.key === 'Escape') { sourcesOpen = false; more = false }
  }}
/>

<header>
  <div class="bar">
    <div class="brand">
      <span class="gem" aria-hidden="true">◆</span>
      <h1>Loot</h1>
      <!-- When scoped, the app being looked at is said once, quietly, beside
           the name: enough that a screenshot is unambiguous, not so much that
           the header becomes about it. -->
      {#if scope.active}
        <span class="scoped-to" title={m.header_scoped_to_title({ app: scope.current })}>{scope.current}</span>
      {/if}
      <span
        class="conn"
        class:live={loot.connected}
        title={loot.connected ? m.header_live_title() : m.header_reconnecting_title()}
      >
        <span class="dot"></span>
        <span class="conn-label">{loot.connected ? m.header_live() : m.header_offline()}</span>
      </span>
      {#if loot.demo}
        <span class="demo" title={m.header_demo_title()}>{m.header_demo()}</span>
      {/if}
    </div>

    <!-- A slot of its own so the narrow layout can order and shrink the
         selector; the component itself stays unaware of where it sits. -->
    <div class="scope-slot"><ScopeSelect /></div>

    <nav class="tabs" aria-label={m.header_nav_label()}>
      {#each primary as id}
        {@const entry = tabs.find(t => t.id === id)}
        {#if entry}
          <a class="tab" class:current={router.tab === id} class:ask={id === 'ask'} href={scope.link(entry.hash)} aria-current={router.tab === id ? 'page' : undefined}>{id === 'ask' ? '✧ ' : ''}{tabLabel(id)}</a>
        {/if}
      {/each}
      <button class="more-button tab" class:current={!primary.includes(router.tab)} aria-expanded={more} onclick={() => more = !more}>{primary.includes(router.tab) ? m.nav_more() : tabLabel(router.tab)} ▾</button>
    </nav>

    <div class="right">
      {#if loot.chestCount > 0}
        <button
          class="chest-badge"
          onclick={() => loot.showChest()}
          title={m.header_chest_title({ drops: loot.chestCount, chests: loot.chests.length || 1 })}
          aria-label={m.header_chest_aria({ count: loot.chestCount })}
        >
          <ChestIcon size={20} idle glow />
          <span class="chest-count">{loot.chestCount}</span>
        </button>
      {/if}
      <button
        class="mute"
        onclick={() => loot.toggleMute()}
        aria-pressed={loot.muted}
        title={loot.muted ? m.header_unmute() : m.header_mute()}
      >
        {loot.muted ? '🔇' : '🔊'}
        <span class="mute-label">{loot.muted ? m.header_muted() : m.header_sound()}</span>
      </button>
      {#if loot.stats?.auth}
        <form class="logout-form" method="post" action="/logout">
          <button class="logout" type="submit" title="Sign out" aria-label="Sign out">⎋</button>
        </form>
      {/if}
    </div>
  </div>

  {#if more}
    <nav class="extras" aria-label={m.nav_more()}>
      {#each tabs.filter(t => !primary.includes(t.id)) as tab (tab.id)}
        <a
          class="tab"
          class:current={router.tab === tab.id}
          href={scope.link(tab.hash)}
          aria-current={router.tab === tab.id ? 'page' : undefined}
        >
          {tabLabel(tab.id)}
          <!-- The one badge in the header that is not about money: how many
               days are still unexplained. It is a count, never a warning. -->
          {#if tab.id === 'quests' && loot.openMysteries > 0}
            <span class="tab-badge" title={m.header_open_mysteries_title({ count: loot.openMysteries })}>
              {loot.openMysteries}
            </span>
          {/if}
          <!-- And the one badge in Loot that is allowed to be red. A boss is a
               crash you are in the middle of fixing: the only thing here where
               looking twice a day genuinely helps. -->
          {#if tab.id === 'quests' && loot.aliveBosses > 0}
            <span class="tab-badge danger" title={m.header_boss_fights_title({ count: loot.aliveBosses })}>
              {loot.aliveBosses}
            </span>
          {/if}
        </a>
      {/each}
    </nav>
  {/if}
  <div class="stats" class:quiet={router.tab !== 'feed' && router.tab !== 'codex' && router.tab !== 'quests' && router.tab !== 'hearth'}>
    {#if router.tab === 'feed' || router.tab === 'codex' || router.tab === 'quests' || router.tab === 'hearth'}
    <div class="xp-block">
      <div class="xp-top">
        <span class="level">{m.header_level({ level })}</span>
        <span class="xp-total">{m.header_xp_total({ xp: integer(xp) })}</span>
      </div>
      <div class="xp-bar" role="progressbar" aria-valuenow={Math.round(progress)} aria-valuemin="0" aria-valuemax="100">
        <div class="xp-fill" style="width: {progress}%"></div>
      </div>
      <div class="xp-sub">
        <span>{m.header_xp_sub({ drops: integer(totalDrops), countries })}</span>
        {#if loot.version}
          <span class="version mono" title={loot.version}>{loot.version}</span>
        {/if}
      </div>
    </div>

    <ul class="rarities">
      {#each RARITIES as rarity (rarity)}
        <li
          class="rarity rarity-{rarity}"
          title={m.header_rarity_title({ count: loot.byRarity[rarity] ?? 0, rarity: rarityLabel(rarity) })}
        >
          <span class="count">{loot.byRarity[rarity] ?? 0}</span>
          <span class="name">{rarityLabel(rarity)}</span>
        </li>
      {/each}
    </ul>

    {:else}
      <a class="inbox" href={scope.link('#/inbox')} aria-current={router.tab === 'inbox' ? 'page' : undefined}>
        <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
          <path d="M3 17h18l-2.5-4V9a6.5 6.5 0 1 0-13 0v4zM9 20a4 4 0 0 0 6 0" />
        </svg>
        {m.nav_inbox()}
        {#if unread + pending > 0}<b>{integer(unread + pending)}</b>{/if}
      </a>
    {/if}
    <div class="sources-box" bind:this={sourcesEl}>
      <button
        class="sources-toggle"
        class:open={sourcesOpen}
        class:has-err={brokenSources > 0}
        class:has-warn={brokenSources === 0 && warningSources > 0}
        onclick={(e) => {
          e.stopPropagation()
          sourcesOpen = !sourcesOpen
        }}
        aria-haspopup="true"
        aria-expanded={sourcesOpen}
        aria-controls="header-sources"
      >
        <span class="s-dot" class:err={brokenSources > 0} class:warn={brokenSources === 0 && warningSources > 0}></span>
        {#if loot.sources.length === 0}
          {m.header_no_sources()}
        {:else}
          <span>{m.header_sources_count({ count: loot.sources.length })}</span>
          {#if brokenSources > 0}
            <span class="s-broken">· {m.header_sources_in_error({ count: brokenSources })}</span>
          {:else if warningSources > 0}
            <span class="s-warn">· {m.header_sources_expiring({ count: warningSources })}</span>
          {/if}
        {/if}
        <span class="chev" class:up={sourcesOpen} aria-hidden="true">▾</span>
      </button>

      {#if sourcesOpen}
        <ul class="sources" id="header-sources">
          {#each loot.sources as source (source.name)}
            <li
              class="source"
              class:err={!!source.last_error}
              class:warn={!source.last_error && !!source.token_warning}
              title={source.last_error || source.token_warning || statusLabel(source)}
            >
              <div class="source-row">
                <span class="s-dot"></span>
                <span class="s-name mono">{source.name}</span>
                <span class="s-meta mono">{source.mode === 'poll' ? source.poll_interval : m.header_source_webhook()}</span>
                <span class="s-events mono">{integer(source.events)}</span>
              </div>
              {#if source.last_error}
                <div class="s-err-msg">{source.last_error}</div>
              {:else if source.token_warning}
                <div class="s-warn-msg">{source.token_warning}</div>
              {/if}
            </li>
          {:else}
            <li class="source empty">{m.header_no_sources_configured()}</li>
          {/each}
        </ul>
      {/if}
    </div>
  </div>
</header>

<style>
  header {
    position: sticky;
    top: 0;
    z-index: 10;
    backdrop-filter: blur(14px);
    background: color-mix(in oklab, var(--bg) 82%, transparent);
    border-bottom: 1px solid var(--border-soft);
    /* Installed on a phone, the top of the window is under the notch. */
    padding-top: env(safe-area-inset-top, 0px);
  }

  .bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.7rem 1.1rem 0.4rem;
    padding-left: max(1.1rem, env(safe-area-inset-left, 0px));
    padding-right: max(1.1rem, env(safe-area-inset-right, 0px));
  }

  .brand {
    display: flex;
    align-items: baseline;
    gap: 0.55rem;
    min-width: 0;
  }

  .gem {
    color: var(--legendary);
    font-size: 1.1rem;
    text-shadow: 0 0 14px color-mix(in oklab, var(--legendary) 60%, transparent);
  }

  h1 {
    margin: 0;
    font-size: 1.15rem;
    letter-spacing: 0.02em;
    font-weight: 700;
    background: linear-gradient(92deg, var(--legendary), var(--epic) 60%, var(--rare));
    -webkit-background-clip: text;
    background-clip: text;
    color: transparent;
  }

  .conn {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.68rem;
    text-transform: uppercase;
    letter-spacing: 0.07em;
    color: var(--text-faint);
  }

  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--cursed);
  }

  .conn.live .dot {
    background: var(--uncommon);
    box-shadow: 0 0 8px var(--uncommon);
    animation: pulse 2.4s ease-in-out infinite;
  }

  @keyframes pulse {
    50% {
      opacity: 0.45;
    }
  }

  .scoped-to {
    font-size: 0.72rem;
    font-weight: 600;
    color: var(--text-dim);
    letter-spacing: 0.01em;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .scoped-to::before {
    content: '/ ';
    color: var(--text-faint);
  }

  .demo {
    font-size: 0.62rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.09em;
    padding: 0.1rem 0.4rem;
    border-radius: 999px;
    color: var(--epic);
    border: 1px solid color-mix(in oklab, var(--epic) 45%, transparent);
    background: color-mix(in oklab, var(--epic) 12%, transparent);
    cursor: help;
    white-space: nowrap;
  }

  .tabs {
    display: flex;
    gap: 0.2rem;
    margin-left: auto;
    margin-right: auto;
  }

  .tab {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.25rem 0.7rem;
    border-radius: 999px;
    font-size: 0.82rem;
    font-weight: 550;
    text-decoration: none;
    color: var(--text-dim);
    border: 1px solid transparent;
    white-space: nowrap;
  }

  .tab:hover {
    color: var(--text);
    background: var(--panel-2);
  }

  .tab.current {
    color: var(--text);
    background: color-mix(in oklab, var(--accent) 12%, var(--panel-2));
    border-color: color-mix(in oklab, var(--accent) 35%, transparent);
  }

  .tab-badge.danger {
    color: var(--cursed);
    background: color-mix(in oklab, var(--cursed) 16%, #0d111a);
    border-color: color-mix(in oklab, var(--cursed) 45%, transparent);
  }

  .tab-badge {
    font-size: 0.62rem;
    font-weight: 700;
    line-height: 1;
    padding: 0.15rem 0.32rem;
    border-radius: 999px;
    color: var(--accent);
    background: color-mix(in oklab, var(--accent) 16%, #0d111a);
    border: 1px solid color-mix(in oklab, var(--accent) 40%, transparent);
  }

  .right {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    flex: none;
  }

  .chest-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.25rem 0.55rem;
    border-color: color-mix(in oklab, var(--legendary) 40%, transparent);
    background: color-mix(in oklab, var(--legendary) 10%, #0d111a);
  }

  .chest-badge:hover {
    border-color: var(--legendary);
    background: color-mix(in oklab, var(--legendary) 18%, #0d111a);
  }

  .chest-count {
    font-size: 0.78rem;
    font-weight: 700;
    color: var(--legendary);
  }

  .mute {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.78rem;
  }

  .logout-form {
    display: inline-flex;
    margin: 0;
  }

  .logout {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 0.85rem;
    padding: 0.32rem 0.5rem;
  }

  .stats {
    display: grid;
    grid-template-columns: minmax(200px, 1fr) auto auto;
    gap: 1rem 1.4rem;
    align-items: center;
    padding: 0.2rem 1.1rem 0.8rem;
    padding-left: max(1.1rem, env(safe-area-inset-left, 0px));
    padding-right: max(1.1rem, env(safe-area-inset-right, 0px));
  }

  .xp-top {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
  }

  .level {
    font-weight: 700;
    font-size: 0.8rem;
    color: var(--legendary);
    letter-spacing: 0.05em;
  }

  .xp-total {
    font-size: 0.8rem;
    color: var(--text-dim);
  }

  .xp-bar {
    height: 6px;
    margin-top: 0.3rem;
    border-radius: 999px;
    background: #0d111a;
    border: 1px solid var(--border-soft);
    overflow: hidden;
  }

  .xp-fill {
    height: 100%;
    background: linear-gradient(90deg, var(--rare), var(--epic), var(--legendary));
    transition: width 0.6s cubic-bezier(0.22, 1, 0.36, 1);
  }

  .xp-sub {
    margin-top: 0.28rem;
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.2rem 0.5rem;
    font-size: 0.72rem;
    color: var(--text-faint);
  }

  .version {
    font-size: 0.66rem;
    opacity: 0.75;
    white-space: nowrap;
  }

  .rarities {
    display: flex;
    gap: 0.4rem;
    list-style: none;
    margin: 0;
    padding: 0;
    flex-wrap: wrap;
  }

  .rarity {
    min-width: 62px;
    text-align: center;
    padding: 0.25rem 0.45rem;
    border-radius: var(--radius-sm);
    background: color-mix(in oklab, var(--r) 8%, #0d111a);
    border: 1px solid color-mix(in oklab, var(--r) 26%, transparent);
  }

  .rarity .count {
    display: block;
    font-weight: 700;
    font-size: 0.95rem;
    color: var(--r);
    line-height: 1.15;
  }

  .rarity .name {
    display: block;
    font-size: 0.6rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-faint);
  }

  .sources-box {
    position: relative;
    min-width: 0;
  }

  .sources-toggle {
    display: inline-flex;
    align-items: center;
    gap: 0.42rem;
    padding: 0.36rem 0.65rem;
    font-size: 0.76rem;
    color: var(--text-dim);
    white-space: nowrap;
  }

  .sources-toggle.open {
    color: var(--text);
    border-color: color-mix(in oklab, var(--accent) 40%, transparent);
    background: color-mix(in oklab, var(--accent) 10%, #0d111a);
  }

  .sources-toggle.has-err {
    border-color: color-mix(in oklab, var(--cursed) 45%, transparent);
    background: color-mix(in oklab, var(--cursed) 10%, #0d111a);
  }

  .sources-toggle.has-warn {
    border-color: color-mix(in oklab, var(--legendary) 45%, transparent);
    background: color-mix(in oklab, var(--legendary) 10%, #0d111a);
  }

  .chev {
    font-size: 0.6rem;
    opacity: 0.7;
    transition: transform 0.15s ease;
  }

  .chev.up {
    transform: rotate(180deg);
  }

  .s-broken {
    color: var(--cursed);
    font-weight: 600;
  }

  .s-warn {
    color: var(--legendary);
    font-weight: 600;
  }

  .sources {
    position: absolute;
    top: calc(100% + 0.4rem);
    right: 0;
    z-index: 20;
    min-width: 19rem;
    max-width: min(26rem, calc(100vw - 1.6rem));
    max-height: min(65vh, 420px);
    overflow-y: auto;
    list-style: none;
    margin: 0;
    padding: 0.35rem;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--panel);
    box-shadow: 0 12px 30px rgb(0 0 0 / 45%);
    display: flex;
    flex-direction: column;
    gap: 0.12rem;
    font-size: 0.74rem;
  }

  .source {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.3rem 0.45rem;
    border-radius: 6px;
    color: var(--text-dim);
  }

  .source:hover {
    background: var(--panel-2);
  }

  .source-row {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    min-width: 0;
  }

  .s-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--uncommon);
    flex: none;
  }

  .s-dot.err,
  .source.err .s-dot {
    background: var(--cursed);
  }

  .s-dot.warn,
  .source.warn .s-dot {
    background: var(--legendary);
  }

  .s-name {
    color: var(--text);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .source.err .s-name {
    color: var(--cursed);
  }

  .source.warn .s-name {
    color: var(--legendary);
  }

  .s-meta {
    color: var(--text-faint);
    font-size: 0.68rem;
    margin-left: auto;
    white-space: nowrap;
  }

  .s-events {
    color: var(--text-dim);
    font-size: 0.7rem;
    min-width: 3.4rem;
    text-align: right;
    white-space: nowrap;
  }

  .s-err-msg {
    font-size: 0.68rem;
    color: var(--cursed);
    padding-left: 0.85rem;
    line-height: 1.35;
    word-break: break-word;
  }

  .s-warn-msg {
    font-size: 0.68rem;
    color: var(--legendary);
    padding-left: 0.85rem;
    line-height: 1.35;
    word-break: break-word;
  }

  .source.empty {
    color: var(--text-faint);
    font-style: italic;
  }

  /*
   * Narrow screens: the one row becomes three. Row one is the name and the
   * two things you might tap without reading anything first — the chest and
   * the sound — pinned to the right where a thumb is. Row two is the tabs,
   * which scroll *themselves* rather than taking the page with them. Row
   * three is the XP bar, full width, then the counters, then the sources
   * folded away.
   *
   * 900px matches the Hearth and the globe, which stack at the same width.
   */
  @media (max-width: 1200px) {
    /*
     * Stacked, this header is three rows plus the counters — 336px measured on
     * a 375×812 phone, and every pixel of it was pinned. Two fifths of the
     * screen permanently spent on chrome is worse than scrolling back up for
     * a tab, and in landscape it left barely a card's worth of feed. So on a
     * narrow screen the header scrolls away with everything else.
     */
    header {
      position: static;
    }

    .bar {
      flex-wrap: wrap;
      gap: 0.5rem;
      padding-bottom: 0.2rem;
    }

    .brand {
      order: 1;
      flex: 1 1 auto;
      min-width: 0;
    }

    .scope-slot {
      order: 2;
      min-width: 0;
      flex: 0 1 auto;
    }

    .right {
      order: 3;
    }

    /* The tabs get the whole of the next line and scroll inside it. */
    .tabs {
      order: 4;
      flex: 1 0 100%;
      margin: 0.15rem 0 0;
      overflow-x: auto;
      overscroll-behavior-x: contain;
      -webkit-overflow-scrolling: touch;
      scrollbar-width: none;
      padding-bottom: 0.15rem;
      /* A hint that there is more either side, without a scrollbar. */
      -webkit-mask-image: linear-gradient(90deg, transparent 0, #000 14px, #000 calc(100% - 14px), transparent 100%);
      mask-image: linear-gradient(90deg, transparent 0, #000 14px, #000 calc(100% - 14px), transparent 100%);
    }

    .tabs::-webkit-scrollbar {
      display: none;
    }

    .tab {
      flex: none;
      min-height: 44px;
      padding: 0.4rem 0.8rem;
    }


    .chest-badge,
    .mute {
      min-height: 44px;
      min-width: 44px;
      justify-content: center;
    }

    /*
     * Both words are redundant next to their icon when space is this tight —
     * to a pair of eyes. Taken out of the flow rather than switched off, so a
     * screen reader still reads "live" and "Muted" out loud.
     */
    .conn-label,
    .mute-label {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }

    .stats {
      grid-template-columns: 1fr;
      gap: 0.7rem;
    }

    /* Six counters, two tidy rows of three, rather than four-then-two with a
       ragged edge — a wrapping flex row cannot promise that, a grid can. */
    .rarities {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }

    .rarity {
      min-width: 0;
    }

    .sources {
      position: static;
      min-width: 0;
      max-width: none;
      max-height: 50vh;
      margin-top: 0.4rem;
      box-shadow: none;
    }
  }

  /*
   * A 360px Android is the narrowest screen this has to look composed on, and
   * the first row misses fitting by about 16px. Buying it back out of the
   * gutters and the gaps keeps the name, the scope, the chest and the sound on
   * one line there instead of leaving the selector stranded on a row of its own.
   */
  @media (max-width: 420px) {
    .bar,
    .stats {
      padding-left: max(0.8rem, env(safe-area-inset-left, 0px));
      padding-right: max(0.8rem, env(safe-area-inset-right, 0px));
    }

    .bar {
      gap: 0.4rem;
    }

    .brand {
      gap: 0.42rem;
    }

    .right {
      gap: 0.35rem;
    }
  }
  .tab.ask { color:#c4b5fd }
  .more-button { background:transparent }
  .extras { display:flex; flex-wrap:wrap; gap:.5rem; justify-content:center; padding:.6rem 1rem; border-top:1px solid var(--border-soft) }
  .inbox { display: inline-flex; gap: .35rem; align-items: center; color: var(--text-dim); font-size: .82rem; padding-block: .25rem; text-decoration: none; }
  .inbox:hover, .inbox[aria-current] { color: var(--text); }
  .inbox b { color: var(--accent); background: color-mix(in oklab, var(--accent) 10%, transparent); font-size: .75rem; padding: .08rem .36rem; border-radius: 1rem; }
  .stats.quiet {display:flex; justify-content:flex-end; padding:0 1.2rem .2rem}
  .quiet .sources-toggle { padding:0 .2rem; min-height:22px; background:none; border:none; font-size:.72rem }
  .quiet .sources-box { max-width:100% }
  .scoped-to { display:none }
  @media(min-width:1201px) {
    .bar {gap:.4rem; padding-top:1rem}
    .tab {padding:.4rem .55rem}
    .brand,.scope-slot {flex-shrink:0}
  }
  @media(max-width:1200px) {
    .tabs {mask-image:none; -webkit-mask-image:none}
    .extras .tab {min-height:44px}
  }
  @media (max-width: 600px) {
    .bar {
      display: grid;
      grid-template-columns: auto minmax(0, 1fr) auto;
    }
    .scope-slot { justify-self: end; max-width: 100%; }
    .tabs { grid-column: 1 / -1; min-width: 0; }
    .brand:has(.demo) .gem { display: none; }
  }
</style>
