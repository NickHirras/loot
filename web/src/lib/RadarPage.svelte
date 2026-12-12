<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { countryPattern, storefrontGaps, storefrontHint, watchList } from './radarStorefronts'
  import Discovery from './Discovery.svelte'
  import MarketChanges from './MarketChanges.svelte'
  import MarketAds from './MarketAds.svelte'
  import MarketReviews from './MarketReviews.svelte'
  import RadarPulse from './RadarPulse.svelte'
  import { sameMarket, type Change } from './market'
  import { withApp } from './route.svelte'
  import { m } from '../paraglide/messages'
  import { fetchApps, getJSON, postJSON, request } from './api'
  import { scope } from './scope.svelte'
  import { dayLabel, integer } from './types'

  const metrics = {
    ratings: m.radar_ratings,
    followers: m.radar_followers,
    subscribers: m.radar_subscribers,
    views: m.radar_views,
    ads: m.radar_ads,
    reviews: m.radar_reviews,
  }
  const roles = { competitor: m.radar_peer, own: m.radar_own, inspiration: m.radar_inspiration }
  const signals = {
    pending: m.radar_pending,
    steady: m.radar_steady,
    accelerating: m.radar_accelerating,
    slowing: m.radar_slowing,
    reset: m.radar_reset,
  }

  type Reading = {
    day: string
    value: number | null
    rating: number | null
    version: string
    price: string
    note: string
  }
  type Target = {
    id: string
    name: string
    app: string
    kind: 'apple' | 'googleplay' | 'manual'
    country: string
    role: keyof typeof roles
    metric: keyof typeof metrics
    signal: keyof typeof signals
    url: string
    error: string
    as_of: string
    history: Reading[]
    changes?: Change[]
    listing?: { day: string; title: string; positioning: string; genre: string }
    weekly: number | null
    prior_weekly: number | null
  }
  type Board = { demo: boolean; targets: Target[] }

  const views = {
    watch: m.radar_tab_watch,
    discover: m.radar_tab_discover,
    changes: m.radar_tab_changes,
    reviews: m.radar_tab_reviews,
    ads: m.radar_tab_ads,
  }
  function currentView() {
    const value = new URLSearchParams(location.hash.split('?')[1]).get('view')
    return value && Object.hasOwn(views, value) ? value : 'watch'
  }
  let view = $state(currentView())

  function syncView() {
    const next = currentView()
    if (view === next) return
    openAction()
    view = next
    window.scrollTo(0, 0)
  }

  function watchlist() {
    if (view === 'watch') return
    location.hash = scope.link('#/radar')
    syncView()
  }

  async function inspect(id: string) {
    if (editID || removeID) return
    watchlist()
    clearFilters()
    expanded = id
    await tick()
    const row = document.getElementById('watch-' + id)
    row?.scrollIntoView({ block: 'center' })
    row?.focus({ preventScroll: true })
  }

  function candidate(url: string, app: string) {
    beginAdd()
    related = app
    editURL = url
  }

  let board = $state<Board>()
  let adding = $state(false)
  let busy = $state(false)
  let error = $state('')
  let removeID = $state('')
  let editID = $state('')
  let editURL = $state('')
  let editCountry = $state('')
  let editRole = $state<Target['role']>('competitor')
  let countryInput: HTMLInputElement
  let otherTargets = $state<Target[]>([])
  let destination = $state<string>()
  let related = $state('')
  let products = $state<string[]>([])

  // The header filters the board, never the list of possible assignments.
  onMount(() => {
    void fetchApps().then((data) => {
      products = data.products.map((p) => p.name)
    }).catch(() => {
      // Fall back to the names in the stats report.
    })
  })
  let search = $state('')
  let filter = $state('')
  let order = $state('name')
  let expanded = $state('')
  const gaps = $derived(storefrontGaps(board?.targets ?? []))
  const unmatched = $derived(new Set(gaps.flatMap((g) => g.missing.map((p) => p.id))))
  const visible = $derived(watchList(board?.targets ?? [], search, filter, order, unmatched))

  function clearFilters() {
    search = filter = ''
  }

  let sequence = 0

  const change = (n: number | null) => (n === null ? '—' : (n > 0 ? '+' : '') + integer(n))
  const message = (e: unknown) => (e instanceof Error ? e.message : m.radar_error())

  async function load(app: string) {
    const seq = ++sequence
    error = ''
    try {
      const data = await getJSON<Board>('/api/radar?app=' + encodeURIComponent(app))
      if (seq !== sequence) return
      board = data
    } catch (e) {
      if (seq === sequence) error = message(e)
    }
  }
  $effect(() => {
    adding = false
    editID = removeID = ''
    destination = undefined
    clearFilters()
    expanded = ''
    board = undefined
    void load(scope.current)
  })

  // A related product can be different from the header filter. Fetch its
  // watches only when selected and ignore late responses after switching.
  $effect(() => {
    otherTargets = []
    if (!(adding || editID) || !scope.current || !related || related === scope.current) return
    let active = true
    void getJSON<Board>('/api/radar?app=' + encodeURIComponent(related)).then((data) => {
      if (active) otherTargets = data.targets
    }).catch(() => { /* A hint is optional. Saving still validates the listing. */ })
    return () => { active = false }
  })

  const hint = $derived(storefrontHint(
    scope.current && related !== scope.current ? otherTargets : board?.targets ?? [],
    { id: editID, app: related, role: editRole, url: editURL, country: editCountry },
  ))

  function openAction(edit = '', remove = '') {
    adding = false
    editID = edit
    removeID = remove
    destination = undefined
    error = ''
  }

  function beginEdit(t: Target) {
    openAction(t.id)
    related = t.app
    editRole = t.role
    editURL = t.url
    editCountry = t.country
  }

  function beginAdd() {
    watchlist()
    clearFilters()
    openAction()
    related = scope.current
    editURL = editCountry = ''
    editRole = 'competitor'
    adding = true
  }

  async function review(t: Target, country: string, keepBoth = false) {
    beginEdit(t)
    clearFilters()
    if (keepBoth) {
      editID = ''
      adding = true
    }
    editCountry = country
    await tick()
    countryInput?.focus({ preventScroll: true })
    countryInput?.scrollIntoView({ block: 'center' })
  }

  async function mutate(path: string, payload?: Record<string, FormDataEntryValue>) {
    if (busy) return
    busy = true
    error = ''
    const current = scope.current
    try {
      if (payload) await postJSON('/api/radar' + path, payload)
      else {
        const res = await request('/api/radar' + path, { method: 'DELETE' })
        if (!res.ok) throw new Error((await res.json()).error || res.statusText)
      }
      if (scope.current !== current) return
      openAction()
      if (current && payload && typeof payload.app === 'string' && payload.app !== current) {
        destination = payload.app
      }
      await load(current)
    } catch (e) {
      if (scope.current === current) error = message(e)
    } finally {
      busy = false
    }
  }

  // Use real calendar spacing, including days when a lookup failed.
  function trend(points: Reading[]) {
    const dates = points.map((p) => Date.parse(p.day))
    const counts = points.map((p) => p.value!)
    const bottom = Math.min(...counts)
    const range = Math.max(...counts) - bottom
    const span = dates[dates.length - 1] - dates[0]
    return counts.map((v, i) => ({
      x: 4 + ((dates[i] - dates[0]) / span) * 212,
      y: range ? 51 - ((v - bottom) / range) * 44 : 29,
    }))
  }
</script>

{#snippet productPicker(existing: string)}
  <label>
    {m.radar_app()}
    <select name="app" bind:value={related}>
      <option value="">{m.radar_none()}</option>
      {#each [...new Set([existing, scope.current, ...products, ...scope.products])].filter(Boolean) as product (product)}
        <option value={product}>{product}</option>
      {/each}
    </select>
  </label>
{/snippet}

{#snippet storefrontField(create: boolean)}
  <label class="wide">
    {m.radar_country()}
    <input
      name={create ? 'country' : undefined}
      maxlength="2"
      pattern={countryPattern}
      placeholder={m.radar_country_auto()}
      bind:this={countryInput}
      bind:value={editCountry}
    />
  </label>
  {#if hint}
    <div class="wide mismatch" role="status">
      <p>{editRole === 'own'
        ? m.radar_hint_own({ country: hint.country })
        : m.radar_hint_peer({ country: hint.country, app: related })}</p>
      <div class="actions">
        {#each hint.options as market}
          <button type="button" disabled={busy} onclick={() => { editCountry = market.country; countryInput.focus() }}>
            {m.radar_use_country({ country: market.country })}
            {#if editRole === 'own'} · {market.count}{/if}
          </button>
        {/each}
      </div>
    </div>
  {/if}
{/snippet}

<svelte:window onhashchange={syncView} />

<main>
  <header>
    <h1>{m.radar_title()}</h1>
    {#if board && !board.demo}
      <button
        class="primary"
        disabled={busy}
        onclick={() => adding ? openAction() : beginAdd()}
      >
        {adding ? m.radar_cancel() : '+ ' + m.radar_add()}
      </button>
    {/if}
  </header>
  {#if adding || view === 'watch' && !board?.targets.length}
    <p class="intro">{m.radar_intro()}</p>
  {/if}
  {#if !adding}
    <nav aria-label={m.radar_title()}>
      {#each Object.entries(views) as [key, label]}
        <a href={scope.link(key === 'watch' ? '#/radar' : '#/radar?view=' + key)}
          aria-current={view === key ? 'page' : undefined}>{label()}</a>
      {/each}
    </nav>
  {/if}
  {#if destination !== undefined}
    <p role="status" class="comparison">
      {m.radar_moved()}
      <a href={withApp('#/radar', destination)}>{destination || m.scope_all_apps()} →</a>
    </p>
  {/if}
  {#if error && !editID && !removeID}
    <p class="error" role="alert">
      {error}
      {#if !board}<button onclick={() => load(scope.current)}>{m.radar_retry()}</button>{/if}
    </p>
  {/if}
  {#if !board}
    {#if !error}<p role="status">{m.radar_wait()}</p>{/if}
  {:else}
    {#if board.demo}<p class="demo">{m.radar_demo()}</p>{/if}
    {#if view === 'discover'}
      <Discovery app={scope.current} demo={board.demo} onwatch={candidate} />
    {:else if view === 'reviews'}
      <MarketReviews app={scope.current} demo={board.demo} />
    {:else if view === 'ads'}
      <MarketAds app={scope.current} demo={board.demo} />
    {:else if view === 'changes'}
      <MarketChanges targets={board.targets} {inspect} />
    {:else}
    {#if board.targets.length && !adding}
      {#key board}<RadarPulse editing={!!editID || !!removeID} targets={board.targets} app={scope.current} {inspect} />{/key}
      <div class="tools">
        <input type="search" aria-label={m.radar_search()} placeholder={m.radar_search()} bind:value={search} disabled={!!editID || !!removeID} />
        <select aria-label={m.radar_filter()} bind:value={filter} disabled={!!editID || !!removeID}>
          <option value="">{m.radar_all()}</option>
          <option value="own">{m.radar_own()}</option>
          <option value="competitor">{m.radar_peer()}</option>
          <option value="inspiration">{m.radar_inspiration()}</option>
          <option value="unassigned">{m.radar_none()}</option>
          <option value="mismatch">{m.radar_mismatch()}</option>
          <option value="accelerating">{m.radar_accelerating()}</option>
          <option value="failed">{m.radar_failed()}</option>
          <option value="apple">Apple App Store</option>
          <option value="googleplay">Google Play</option>
        </select>
        <select aria-label={m.radar_sort()} bind:value={order} disabled={!!editID || !!removeID}>
          <option value="name">{m.radar_az()}</option>
          <option value="product">{m.radar_grouped()}</option>
          <option value="weekly">{m.radar_growth()}</option>
          <option value="ratings">{m.radar_popular()}</option>
        </select>
      </div>
      <div class="actions results">
        <small role="status">{m.radar_count({ shown: visible.length, total: board.targets.length })}</small>
        {#if search || filter}<button disabled={!!editID || !!removeID} onclick={clearFilters}>{m.radar_clear()}</button>{/if}
      </div>
    {/if}
    {#if !board.demo && !adding && !editID && !removeID && !search && (!filter || filter === 'mismatch')}
      {#each gaps as gap}
        {@const own = gap.own[0]}
        {@const suggested = gap.suggest}
        <section class="mismatch">
          <div class="meta">{own.app} · {own.kind === 'apple' ? m.radar_auto() : m.radar_play()}</div>
          <h2>{m.radar_mismatch()}</h2>
          <p>{m.radar_gap({ countries: gap.covered.join(', ') })}</p>
          <div class="markets">
            {#each gap.markets as market}
              <span>{market.count === 1
                ? m.radar_one_peer({ country: market.country })
                : m.radar_many_peers({ count: market.count, country: market.country })}</span>
            {/each}
          </div>
          {#if suggested}
            <div class="actions">
              <button disabled={busy} onclick={() => review(own, suggested.country)}>
                {m.radar_review_own({ from: own.country, to: suggested.country })}
              </button>
              <button disabled={busy} onclick={() => review(own, suggested.country, true)}>
                {m.radar_keep_both({ from: own.country, to: suggested.country })}
              </button>
            </div>
          {/if}
          <details open={!suggested && gap.missing.length <= 3}>
            <summary>{m.radar_review_peers()} · {gap.missing.length}</summary>
            {#each gap.missing as peer}
              <div class="row">
                <span>{peer.name} · {peer.country}</span>
                <div class="actions">
                  {#each gap.covered as country}
                    <button disabled={busy} onclick={() => review(peer, country)}>
                      {m.radar_review_peer({ country })}
                    </button>
                  {/each}
                </div>
              </div>
            {/each}
          </details>
        </section>
      {/each}
    {/if}
    {#if adding}
      <form
        class="add"
        onsubmit={(e) => {
          e.preventDefault()
          void mutate('', Object.fromEntries(new FormData(e.currentTarget)))
        }}
      >
        <label class="wide">
          {m.radar_store_url()}
          <input
            required
            name="url"
            bind:value={editURL}
            oninput={() => { editCountry = '' }}
            type="url"
            maxlength="2048"
            placeholder={m.radar_url_example()}
          />
        </label>
        <label>
          {m.radar_role()}
          <select name="role" bind:value={editRole}>
            {#each Object.entries(roles) as [key, text]}<option value={key}>{text()}</option>{/each}
          </select>
        </label>
        {@render productPicker(related)}
        {@render storefrontField(true)}
        <p class="wide">{m.radar_store_hint()}</p>
        <div class="wide end">
          <button class="primary" disabled={busy}>{busy ? m.radar_wait() : m.radar_add()}</button>
        </div>
      </form>
    {/if}
    {#if board.targets.length}
      <div class="actions research">
        <a href={scope.link('#/ask?preset=radar')}>{m.ask_market()} ↗</a>
        <details class="method">
          <summary>{m.radar_explain()}</summary>
          <p>{m.radar_method()}</p>
        </details>
      </div>
    {:else if board.demo && scope.active}
      <div class="empty"><a href="#/radar">{m.scope_all_apps()} →</a></div>
    {:else if !adding && !board.demo}
      <div class="empty">
        <p>{m.radar_empty()}</p>
        <button onclick={beginAdd}>{m.radar_add()}</button>
      </div>
    {/if}
    {#if board.targets.length && !visible.length && !adding}
      <div class="empty">{m.radar_no_results()}</div>
    {/if}
    {#each visible as t, index (t.id)}
      {#if order === 'product' && visible[index - 1]?.app !== t.app}
        <h2 class="group">{t.app || m.radar_none()}</h2>
      {/if}
      {@const series = t.history.filter((p) => p.value !== null)}
      {@const last = series.at(-1)}
      {@const listing = t.history.filter((p) => p.version || p.price || p.rating !== null).at(-1)}
      {@const revision = t.changes?.at(-1)}
      <article id={'watch-' + t.id} tabindex="-1" class:own={t.role === 'own'}>
        <div class="summary">
          <div>
            <h2>{t.name}</h2>
            <div class="meta">
              {roles[t.role]()} · {t.app || m.radar_none()} · {t.kind === 'manual'
                ? m.radar_imported()
                : (t.kind === 'googleplay' ? 'Google Play' : 'Apple App Store') + ' · ' + t.country}
            </div>
            {#if unmatched.has(t.id)}<small class="warning">{m.radar_mismatch()}</small>{/if}
            {#if expanded !== t.id && t.signal !== 'pending' && t.signal !== 'steady'}
              <small class:active={t.signal === 'accelerating'}>{signals[t.signal]()}</small>
            {/if}
          </div>
          <div><small>{metrics[t.metric]()}</small><strong>{last?.value != null ? integer(last.value) : '—'}</strong></div>
          <div><small>{m.radar_week()}</small><strong>{change(t.weekly)}</strong></div>
          <div class="actions">
            <button aria-expanded={expanded === t.id} onclick={() => expanded = expanded === t.id ? '' : t.id}>
              {m.radar_details()} {expanded === t.id ? '▴' : '▾'}
            </button>
            {#if editID !== t.id && removeID !== t.id}
              <button disabled={busy} onclick={() => beginEdit(t)}>{m.fb_edit()}</button>
              <button class="error" disabled={busy} onclick={() => openAction('', t.id)}>{m.radar_remove()}</button>
            {/if}
          </div>
        </div>
        {#if t.error}<p class="error" role="alert">{t.error}</p>{/if}
        {#if expanded === t.id}
          <div class="data">
            <span class="signal">{signals[t.signal]()}</span>
            <div><small>{m.radar_previous()}</small><strong>{change(t.prior_weekly)}</strong></div>
            {#if series.length > 1}
              {@const points = trend(series)}
              <svg
                viewBox="0 0 220 58"
                width="220"
                height="58"
                role="img"
                aria-label={metrics[t.metric]() + ' · ' + series[0].day + ' – ' + t.as_of}
              >
                <polyline
                  points={points.map((p) => p.x + ',' + p.y).join(' ')}
                  fill="none"
                  stroke="currentColor"
                  stroke-width="2"
                />
                {#each points as p, i}<circle cx={p.x} cy={p.y} r="2.5" fill="currentColor">
                    <title>{series[i].day} · {integer(series[i].value!)}</title>
                  </circle>{/each}
              </svg>
            {/if}
          </div>
          <p class="meta">
            {t.as_of ? m.radar_as_of({ date: dayLabel(t.as_of, true) }) : m.radar_no_count()}
            {#if listing?.rating != null}
              · {listing.rating.toFixed(2)} ★{/if}
            {#if listing?.version}
              · {m.radar_version({ version: listing.version })}{/if}
            {#if listing?.price}
              · {listing.price}{/if}
          </p>
          {#if t.kind === 'googleplay'}<small>{m.radar_play_note()}</small>{/if}
          {#if !board.demo}
            <a href={t.url} rel="noopener noreferrer" target="_blank">{m.radar_source()} ↗</a>
          {/if}
          {#if t.listing}
            <div class="copy">
              <small>{m.radar_move_listing()} · {dayLabel(t.listing.day, true)} {t.listing.genre}</small>
              <bdi>{t.listing.title}</bdi>
              {#if t.listing.positioning}<p><bdi>{t.listing.positioning}</bdi></p>{/if}
            </div>
          {/if}
          {#if revision}
            <a href={withApp('#/radar?view=changes', t.app)}>
              {m.radar_move_recent({ date: dayLabel(revision.day, true) })} →
            </a>
          {/if}
          {#each sameMarket(t, board.targets) as own}
            <p class="comparison">{m.radar_compare({ name: own.name, change: change(own.weekly) })}</p>
          {/each}
          {#if t.signal === 'accelerating' && t.metric === 'ratings'}<p>{m.radar_tip()}</p>{/if}
          <details>
            <summary>{m.radar_history()} · {t.history.length}</summary>
            {#if t.history.length === 90}<small>{m.radar_recent()}</small>{/if}
            <div class="log">
              {#each [...t.history].reverse() as point}
                <div class="row">
                  <time>{point.day}</time>
                  {#if point.value !== null}<b>{integer(point.value)}</b>{/if}
                  {#if point.rating !== null}<span>{point.rating.toFixed(2)} ★</span>{/if}
                  {#if point.version}<span>{m.radar_version({ version: point.version })}</span>{/if}
                  {#if point.price}<span>{point.price}</span>{/if}
                  {#if point.note}<p class="wide note">{point.note}</p>{/if}
                </div>
              {:else}<p>{m.radar_empty_history()}</p>{/each}
            </div>
          </details>
        {/if}
        {#if editID === t.id}
          <form
            class="edit"
            onsubmit={(e) => {
              e.preventDefault()
              void mutate('/' + t.id, Object.fromEntries(new FormData(e.currentTarget)))
            }}
          >
            <label class="wide">
              {m.radar_name()}
              <input name="name" required maxlength="512" value={t.name} />
            </label>
            <label>
              {m.radar_role()}
              <select name="role" bind:value={editRole}>
                {#each Object.entries(roles) as [key, text]}<option value={key}>{text()}</option>{/each}
              </select>
            </label>
            {@render productPicker(t.app)}
            {#if !board.demo && t.kind !== 'manual'}
              <label class="wide">
                {m.radar_store_url()}
                <input type="url" required maxlength="2048" bind:value={editURL}
                  oninput={(e) => { editCountry = e.currentTarget.value === t.url ? t.country : '' }} />
              </label>
              {@render storefrontField(false)}
              {#if editURL.trim() !== t.url || (editCountry && editCountry.toUpperCase() !== t.country)}
                <input type="hidden" name="url" value={editURL} />
                <input type="hidden" name="country" value={editCountry} />
                {#key [editURL, editCountry].join('|')}
                  <label class="wide confirm">
                    <input type="checkbox" required name="replace_url" value={t.url} />
                    {m.radar_identity({ country: t.country })}
                  </label>
                {/key}
              {/if}
            {/if}
            {#if error}<p class="wide error" role="alert">{error}</p>{/if}
            <div class="actions wide">
              <button type="submit" class="primary" disabled={busy}>{m.fb_save()}</button>
              <button type="button" disabled={busy} onclick={() => openAction()}>{m.radar_cancel()}</button>
            </div>
          </form>
        {:else if removeID === t.id}
          <div class="actions">
            <p class="wide" role="alert">{m.radar_confirm({ name: t.name })}</p>
            {#if error}<p class="error" role="alert">{error}</p>{/if}
            <button disabled={busy} onclick={() => openAction()}>{m.radar_cancel()}</button>
            <button class="error" disabled={busy} onclick={() => mutate('/' + t.id)}>
              {m.radar_delete()}
            </button>
          </div>
        {/if}
      </article>
    {/each}
    {/if}
  {/if}
</main>

<style>
  main {
    max-width: 1040px;
    margin: auto;
    padding: 2rem 1.1rem 4rem;
    overflow-wrap: anywhere;
  }
  header,
  .actions,
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.8rem;
  }
  header {
    justify-content: space-between;
  }
  h1,
  h2,
  p {
    margin: 0;
  }
  h1 {
    font-size: 2rem;
    letter-spacing: -0.04em;
  }
  h2 {
    font-size: 1.35rem;
    letter-spacing: -0.025em;
  }
  p,
  small,
  .meta,
  label {
    color: var(--text-dim);
  }
  .intro {
    margin: 0.45rem 0 1rem;
    max-width: 72ch;
  }
  nav {
    display: flex;
    flex-wrap: wrap;
    gap: 0.2rem 0.75rem;
    border-bottom: 1px solid var(--border);
    margin: 0.75rem 0;
  }
  nav a {
    display: block;
    color: var(--text-dim);
    padding: 0.55rem 0.2rem;
    font-size: 0.93rem;
    text-decoration: none;
    border-bottom: 2px solid transparent;
  }
  nav a[aria-current], nav a:hover {
    color: var(--accent);
    border-color: currentColor;
  }
  .copy { display: grid; gap: 0.2rem; font-size: 0.9rem; }
  .demo { font-size: 0.81rem; color: var(--text-dim); }
  .comparison {
    padding: 0.7rem 0.9rem;
    border-left: 2px solid var(--epic);
    background: var(--panel-2);
    font-size: 0.88rem;
  }
  .mismatch {
    display: grid;
    gap: 0.65rem;
    padding: 1rem;
    border: 1px solid color-mix(in oklab, var(--legendary) 35%, var(--border));
    border-radius: var(--radius);
    background: color-mix(in oklab, var(--legendary) 4%, var(--panel));
    font-size: 0.92rem;
  }
  section.mismatch {
    margin-top: 1rem;
  }
  .mismatch h2 {
    color: var(--legendary);
    font-size: 1.05rem;
  }
  .markets {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem 1.2rem;
    font-weight: 600;
  }
  .mismatch .row {
    justify-content: space-between;
    border-top: 0;
    padding-bottom: 0;
  }
  .research {
    margin-top: 0.9rem;
  }
  .method p {
    margin-top: 0.6rem;
    font-size: 0.85rem;
  }
  .empty,
  article,
  .add {
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: clamp(1rem, 3vw, 1.5rem);
    background: var(--panel);
    margin-top: 1rem;
  }
  .empty {
    text-align: center;
    padding-block: 3rem;
  }
  .empty button {
    margin-top: 1rem;
  }
  .tools, .summary {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 12rem) minmax(0, 12rem);
    align-items: center;
    gap: 0.7rem;
  }
  .tools { font-size: 0.88rem; margin-top: 1rem; }
  .results { margin: 0.55rem 0; justify-content: space-between; }
  .group { margin-top: 1.4rem; font-size: 1.08rem; }
  .summary { grid-template-columns: minmax(0, 1fr) 6rem 6rem auto; }
  .summary h2 { font-size: 1rem; margin-bottom: 0.25rem; }
  .summary strong { font-size: 1.08rem; }
  .summary .actions { gap: 0.35rem; }
  .summary small + small { margin-inline-start: 0.6rem; }
  .warning { color: var(--legendary); }
  .own { border-inline-start: 3px solid var(--accent); }
  article {
    margin-top: 0.55rem;
    padding: 0.95rem 1rem;
    display: grid;
    gap: 0.85rem;
    grid-template-columns: minmax(0, 1fr);
  }
  .signal {
    justify-self: start;
    background: var(--panel-2);
    color: var(--text-dim);
    padding: 0.35rem 0.7rem;
    border-radius: 2rem;
    font-size: 0.8rem;
  }
  .active {
    color: var(--accent);
    background: color-mix(in oklab, var(--accent) 9%, transparent);
  }
  .meta,
  small {
    font-size: 0.8rem;
  }
  .data {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 7rem auto;
    gap: 0.7rem;
  }
  strong {
    font-size: clamp(1.08rem, 3vw, 1.6rem);
    display: block;
    font-variant-numeric: tabular-nums;
    font-weight: 600;
  }
  svg {
    color: var(--accent);
    max-width: 100%;
  }
  .actions {
    font-size: 0.84rem;
  }
  .edit {
    border-top: 1px solid var(--border);
    padding-top: 0.8rem;
  }
  .actions button {
    min-height: 36px;
  }
  summary {
    cursor: pointer;
    font-size: 0.88rem;
    color: var(--text-dim);
  }
  .log {
    max-height: 20rem;
    overflow: auto;
    font-size: 0.83rem;
    margin-top: 0.4rem;
  }
  .row {
    padding: 0.45rem 0;
    border-top: 1px solid var(--border);
    gap: 0.3rem 1rem;
  }
  .note {
    width: 100%;
    white-space: pre-wrap;
  }
  time {
    color: var(--text-dim);
    font-family: var(--mono);
  }
  form {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.8rem;
    font-size: 0.9rem;
  }
  .wide {
    grid-column: 1/-1;
  }
  .end {
    text-align: right;
  }
  label {
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 0.3rem;
  }
  input,
  select {
    font: inherit;
    width: 100%;
    min-width: 0;
    padding: 0.6rem;
    border-radius: var(--radius-sm);
    background: var(--bg);
    border: 1px solid var(--border);
    color: var(--text);
  }
  a {
    color: var(--accent);
  }
  .confirm {
    flex-direction: row;
    align-items: flex-start;
    justify-content: flex-start;
    gap: 0.6rem;
  }
  .confirm input {
    width: auto;
    flex-shrink: 0;
  }
  button.primary {
    background: var(--text);
    color: var(--bg);
    font-weight: 600;
  }
  button:disabled {
    opacity: 0.55;
    cursor: wait;
  }
  .error {
    color: var(--cursed);
  }
  @media (max-width: 810px) {
    .tools, .summary, .data {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .tools input, .summary > :first-child, .summary .actions, svg { grid-column: 1/-1; }
    svg {
      grid-column: 1/-1;
      width: 100%;
    }
    form {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
