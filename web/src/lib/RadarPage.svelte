<script lang="ts">
  import { m } from '../paraglide/messages'
  import { getJSON, postJSON, request } from './api'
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
    kind: 'apple' | 'manual'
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
  let kind = $state('apple')
  let busy = $state(false)
  let error = $state('')
  let removeID = $state('')
  let editID = $state('')
  let sequence = 0

  const today = () => new Date().toISOString().slice(0, 10)
  const change = (n: number | null) => (n === null ? '—' : (n > 0 ? '+' : '') + integer(n))
  const fields = (form: HTMLFormElement) => Object.fromEntries(new FormData(form))
  const message = (e: unknown) => (e instanceof Error ? e.message : m.radar_error())

  async function load(app: string) {
    const seq = ++sequence
    error = ''
    try {
      const data = await getJSON<Board>('/api/radar?app=' + encodeURIComponent(app))
      if (seq !== sequence) return
      board = data
      if (data.demo) kind = 'manual'
    } catch (e) {
      if (seq === sequence) error = message(e)
    }
  }
  $effect(() => {
    adding = false
    removeID = editID = ''
    board = undefined
    void load(scope.current)
  })

  async function mutate(path: string, payload?: object) {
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
      adding = false
      removeID = editID = ''
      await load(current)
    } catch (e) {
      if (scope.current === current) error = message(e)
    } finally {
      busy = false
    }
  }

  // Compare the same public rating counts in the same storefront and week.
  function comparisons(t: Target, targets: Target[]) {
    if (!t.app || t.role === 'own' || t.kind !== 'apple' || t.weekly === null) return []
    return targets.filter(
      (o) =>
        o.kind === 'apple' &&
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

  // Use real calendar spacing, including gaps in manually entered data.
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

<main>
  <header>
    <h1>{m.radar_title()}</h1>
    {#if board}
      <button
        class="primary"
        disabled={busy}
        onclick={() => {
          adding = !adding
          error = ''
        }}
      >
        {adding ? m.radar_cancel() : '+ ' + m.radar_add()}
      </button>
    {/if}
  </header>
  <p class="intro">{m.radar_intro()}</p>
  {#if error}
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
          void mutate('', fields(e.currentTarget))
        }}
      >
        <label>
          {m.radar_track()}
          <select name="kind" bind:value={kind}>
            <option value="apple" disabled={board.demo}>{m.radar_auto()}</option>
            <option value="manual">{m.radar_manual()}</option>
          </select>
        </label>
        <label>
          {m.radar_role()}
          <select name="role">
            {#each Object.entries(roles) as [key, text]}<option value={key}>{text()}</option>{/each}
          </select>
        </label>
        <label class="wide">
          {m.radar_url()}
          <input
            required
            name="url"
            type="url"
            maxlength="2048"
            placeholder={kind === 'apple' ? 'https://apps.apple.com/us/app/…' : 'https://…'}
          />
        </label>
        <label>
          {m.radar_app()}
          <select name="app" value={scope.current}>
            {#if !scope.current}<option value="">{m.radar_none()}</option>{/if}
            {#each scope.current ? [scope.current] : scope.products as product}<option value={product}>
                {product}
              </option>{/each}
          </select>
        </label>
        {#if kind === 'apple'}
          <label>
            {m.radar_country()}<input
              name="country"
              maxlength="2"
              pattern="[a-zA-Z][a-zA-Z]"
              placeholder="US"
            />
          </label>
        {:else}
          <label>
            {m.radar_metric()}
            <select name="metric">
              {#each Object.entries(metrics) as [key, text]}<option value={key}>{text()}</option>{/each}
            </select>
          </label>
          <label class="wide">{m.radar_label()}<input name="name" maxlength="200" /></label>
        {/if}
        <p class="wide">{kind === 'apple' ? m.radar_apple_hint() : m.radar_manual_hint()}</p>
        <div class="wide end">
          <button class="primary" disabled={busy}>{busy ? m.radar_wait() : m.radar_add()}</button>
        </div>
      </form>
    {/if}
    {#if board.targets.length}
      <div class="actions research">
        <a href={scope.link('#/ask?preset=compare')}>{m.ask_compare()} ↗</a>
        <details class="method">
          <summary>{m.radar_explain()}</summary>
          <p>{m.radar_method()}</p>
        </details>
      </div>
    {:else if !adding}
      <div class="empty">
        <p>{m.radar_empty()}</p>
        <button onclick={() => (adding = true)}>{m.radar_add()}</button>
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
              {t.app ? '· ' + t.app : ''} · {t.kind === 'apple'
                ? m.radar_auto() + ' · ' + t.country
                : m.radar_manual()}
            </div>
            <h2>{t.name}</h2>
          </div>
          <span class="signal" class:active={t.signal === 'accelerating'}>{signals[t.signal]()}</span>
        </div>
        {#if t.error}<p class="error" role="alert">{t.error}</p>{/if}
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
        <div class="actions">
          <button
            disabled={busy}
            onclick={() => {
              editID = editID === t.id ? '' : t.id
              removeID = ''
              error = ''
            }}
          >
            {editID === t.id ? m.radar_cancel() : m.radar_new()}
          </button>
          {#if !board.demo || !t.url.startsWith('https://demo.invalid/')}
            <a href={t.url} rel="noopener noreferrer" target="_blank">{m.radar_source()} ↗</a>
          {/if}
          <button
            class="subtle"
            disabled={busy}
            onclick={() => {
              removeID = t.id
              editID = ''
              error = ''
            }}
          >
            {m.radar_remove()}
          </button>
        </div>
        {#if editID === t.id}
          <form
            onsubmit={(e) => {
              e.preventDefault()
              const data = fields(e.currentTarget)
              void mutate('/' + t.id + '/observations', {
                ...data,
                value: data.value ? Number(data.value) : null,
              })
            }}
          >
            <label>
              {m.radar_day()}<input required type="date" name="day" max={today()} value={today()} />
            </label>
            {#if t.kind === 'manual'}
              <label>
                {m.radar_count()}<input type="number" name="value" min="0" max="1000000000000" step="1" />
              </label>
              <small class="wide">{m.radar_replace()}</small>
            {/if}
            <label class="wide">
              {m.radar_note()}<textarea
                required={t.kind === 'apple'}
                name="note"
                maxlength="3000"
                placeholder={m.radar_placeholder()}></textarea>
            </label>
            {#if error}<p class="wide error">{error}</p>{/if}
            <div class="wide end"><button class="primary" disabled={busy}>{m.radar_save()}</button></div>
          </form>
        {:else if removeID === t.id}
          <div class="actions">
            <p>{m.radar_confirm()}</p>
            <button disabled={busy} onclick={() => (removeID = '')}>{m.radar_cancel()}</button>
            <button class="error" disabled={busy} onclick={() => mutate('/' + t.id)}>
              {m.radar_delete()}
            </button>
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
  label,
  .subtle {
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
  .subtle {
    margin-left: auto;
    background: transparent;
    border-color: transparent;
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
  select,
  textarea {
    font: inherit;
    width: 100%;
    min-width: 0;
    padding: 0.6rem;
    border-radius: var(--radius-sm);
    background: var(--bg);
    border: 1px solid var(--border);
    color: var(--text);
  }
  textarea {
    min-height: 5rem;
    resize: vertical;
  }
  a {
    color: var(--accent);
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
