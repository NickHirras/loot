<script lang="ts">
  import { onMount } from 'svelte'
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
    weekly: number | null
    prior_weekly: number | null
  }
  type Board = { demo: boolean; targets: Target[] }

  let board = $state<Board>()
  let adding = $state(false)
  let busy = $state(false)
  let error = $state('')
  let removeID = $state('')
  let editID = $state('')
  let editURL = $state('')
  let editCountry = $state('')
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
    board = undefined
    void load(scope.current)
  })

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
    editURL = t.url
    editCountry = t.country
  }

  function beginAdd() {
    openAction()
    related = scope.current
    adding = true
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

  // Compare the same public rating counts in the same storefront and week.
  function comparisons(t: Target, targets: Target[]) {
    if (!t.app || t.role === 'own' || t.kind === 'manual' || t.weekly === null) return []
    return targets.filter(
      (o) =>
        o.kind === t.kind &&
        o.role === 'own' &&
        o.app === t.app &&
        o.country === t.country &&
        o.as_of === t.as_of &&
        o.weekly !== null,
    )
  }

  // A change happened somewhere between two observations. Report the
  // date it was seen, which may differ from the actual release date.
  function listingChange(points: Reading[]) {
    const snapshots = points.filter((p) => p.version || p.price)
    for (let i = snapshots.length - 1; i > 0; i--) {
      const a = snapshots[i - 1],
        b = snapshots[i]
      if (a.price && b.price && a.price !== b.price) return { day: b.day, text: a.price + ' → ' + b.price }
      if (a.version && b.version && a.version !== b.version) {
        return { day: b.day, text: m.radar_version({ version: a.version + ' → ' + b.version }) }
      }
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
  <p class="intro">{m.radar_intro()}</p>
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
            type="url"
            maxlength="2048"
            placeholder={m.radar_url_example()}
          />
        </label>
        <label>
          {m.radar_role()}
          <select name="role">
            {#each Object.entries(roles) as [key, text]}<option value={key}>{text()}</option>{/each}
          </select>
        </label>
        {@render productPicker('')}
        <label class="wide">
          {m.radar_country()}
          <input name="country" maxlength="2" pattern="[a-zA-Z]{2}" placeholder={m.radar_country_auto()} />
        </label>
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
    {#each [...board.targets].sort((a, b) => Number(b.signal === 'accelerating') - Number(a.signal === 'accelerating')) as t (t.id)}
      {@const series = t.history.filter((p) => p.value !== null)}
      {@const last = series.at(-1)}
      {@const listing = t.history.filter((p) => p.version || p.price || p.rating !== null).at(-1)}
      {@const revision = listingChange(t.history)}
      <article>
        <div class="title">
          <div>
            <div class="meta">
              {roles[t.role]()}
              {t.app ? '· ' + t.app : ''} · {t.kind === 'manual'
                ? m.radar_imported()
                : (t.kind === 'googleplay' ? m.radar_play() : m.radar_auto()) + ' · ' + t.country}
            </div>
            <h2>{t.name}</h2>
          </div>
          <span class="signal" class:active={t.signal === 'accelerating'}>{signals[t.signal]()}</span>
        </div>
        {#if t.error}<p class="error" role="alert">{t.error}</p>{/if}
        {#if t.kind === 'googleplay'}<small>{m.radar_play_note()}</small>{/if}
        <div class="data">
          <div>
            <small>{metrics[t.metric]()}</small><strong>
              {last?.value != null ? integer(last.value) : '—'}
            </strong>
          </div>
          <div><small>{m.radar_week()}</small><strong>{change(t.weekly)}</strong></div>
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
        {#if revision}<p class="meta">
            {m.radar_as_of({ date: dayLabel(revision.day, true) })} · {revision.text}
          </p>{/if}
        {#each comparisons(t, board.targets) as own}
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
              <select name="role" value={t.role}>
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
              <label class="wide">
                {m.radar_country()}
                <input maxlength="2" pattern="[a-zA-Z]{2}" placeholder={m.radar_country_auto()} bind:value={editCountry} />
              </label>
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
        {:else}
          <div class="actions manage">
            {#if !board.demo}
              <a href={t.url} rel="noopener noreferrer" target="_blank">{m.radar_source()} ↗</a>
            {/if}
            <button disabled={busy} onclick={() => beginEdit(t)}>{m.fb_edit()}</button>
            <button class="error" disabled={busy} onclick={() => openAction('', t.id)}>{m.radar_remove()}</button>
          </div>
        {/if}
      </article>
    {/each}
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
  .title,
  .actions,
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.8rem;
  }
  header,
  .title {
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
  .demo,
  .comparison {
    padding: 0.7rem 0.9rem;
    border-left: 2px solid var(--epic);
    background: var(--panel-2);
    font-size: 0.88rem;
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
  article {
    display: grid;
    gap: 0.85rem;
    grid-template-columns: minmax(0, 1fr);
  }
  .signal {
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
    grid-template-columns: repeat(3, minmax(0, 1fr)) auto;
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
  .manage,
  .edit {
    border-top: 1px solid var(--border);
    padding-top: 0.8rem;
  }
  .manage a {
    margin-inline-end: auto;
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
  @media (max-width: 710px) {
    .data {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
    svg {
      grid-column: 1/-1;
      width: 100%;
    }
    form {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
