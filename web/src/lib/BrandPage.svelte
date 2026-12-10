<script lang="ts">
  import { untrack } from 'svelte'
  import { brand } from './brand.svelte'
  import { loot } from './state.svelte'
  import StatTile from './StatTile.svelte'
  import TrendChart from './TrendChart.svelte'
  import { currentLocale } from './locale'
  import type { HearthTrend, SocialGoal, TrendPoint } from './types'
  import { BRAND_RANGES, dayLabel, delta, integer, integerCompact, percent } from './types'
  import { m } from '../paraglide/messages'

  $effect(() => untrack(() => brand.activate()))

  type ChartMode = 'followers' | 'impressions'
  let chartMode = $state<ChartMode>('followers')

  const report = $derived(brand.report)
  const totals = $derived(report?.totals)
  const off = $derived(report ? !report.enabled : brand.enabled === false)
  const rangeLabel = $derived(report ? `${report.from} → ${report.to}` : '')
  const days = $derived(report?.days ?? [])
  const accounts = $derived(report?.accounts ?? [])
  const posts = $derived(report?.posts ?? [])
  const goals = $derived(report?.goals ?? [])

  let ratioFmt: Intl.NumberFormat | null = null
  function ratioText(value: number): string {
    ratioFmt ??= new Intl.NumberFormat(currentLocale(), { maximumFractionDigits: 1 })
    return ratioFmt.format(value)
  }

  function signedInt(v: number): string {
    const abs = integer(Math.abs(v))
    if (v > 0) return `+${abs}`
    if (v < 0) return `−${abs}`
    return '0'
  }

  function goalMetricLabel(goal: SocialGoal): string {
    if (goal.metric === 'followers') return m.brand_goal_followers()
    if (goal.metric === 'impressions_90d') return m.brand_goal_impressions_90d()
    return goal.metric
  }

  /** Converts the daily social series into TrendChart's HearthTrend shape. */
  const chartTrend = $derived.by((): HearthTrend | null => {
    if (!report || days.length === 0) return null

    if (chartMode === 'followers') {
      let peak = 0
      let peakDay = ''
      let firstVal: number | null = null
      let lastVal = 0
      const points: TrendPoint[] = days.map((d) => {
        if (d.followers !== null) {
          if (firstVal === null) firstVal = d.followers
          lastVal = d.followers
          if (d.followers >= peak) {
            peak = d.followers
            peakDay = d.day
          }
        }
        return { day: d.day, value: d.followers, daily: d.net_followers }
      })
      return {
        metric: 'population',
        range: '30d',
        from: report.from,
        to: report.to,
        days: days.length,
        kind: 'level',
        unit: 'count',
        current: lastVal,
        start: firstVal ?? 0,
        change: report.totals.net_followers,
        peak,
        peak_day: peakDay,
        points,
      }
    }

    let running = 0
    let peak = 0
    let peakDay = ''
    const points: TrendPoint[] = days.map((d) => {
      running += d.impressions
      if (d.impressions >= peak) {
        peak = d.impressions
        peakDay = d.day
      }
      return { day: d.day, value: running, daily: d.impressions }
    })
    return {
      metric: 'population',
      range: '30d',
      from: report.from,
      to: report.to,
      days: days.length,
      kind: 'cumulative',
      unit: 'count',
      current: running,
      start: 0,
      change: running,
      peak,
      peak_day: peakDay,
      points,
    }
  })
</script>

<section class="brand" aria-label={m.brand_title()}>
  <div class="bar">
    <div class="titles">
      <h2>{m.brand_title()}</h2>
      {#if rangeLabel}<span class="range mono">{rangeLabel}</span>{/if}
    </div>

    <div class="picker" role="group" aria-label={m.brand_range_label()}>
      {#each BRAND_RANGES as range (range)}
        <button
          class="range-btn"
          class:current={brand.range === range}
          aria-pressed={brand.range === range}
          onclick={() => brand.setRange(range)}
        >
          {range}d
        </button>
      {/each}
    </div>
  </div>

  {#if brand.error && !report}
    <p class="note error">{brand.error}</p>
  {:else if !report}
    <p class="note">{m.brand_loading()}</p>
  {:else if off}
    <div class="empty">
      <h3>{m.brand_empty_title()}</h3>
      <p>{m.brand_empty_body()}</p>
    </div>
  {:else if totals}
    <div class="tiles">
      <StatTile
        label={m.brand_tile_followers()}
        value={integer(totals.followers)}
        delta={delta(totals.net_followers, totals.net_followers_prev)}
        note={m.brand_net_note({ delta: signedInt(totals.net_followers) })}
      />
      <StatTile
        tone="aside"
        label={m.brand_tile_following()}
        value={integer(totals.following)}
        note={totals.following > 0
          ? m.brand_ratio_note({ ratio: ratioText(totals.follower_ratio) })
          : totals.listed > 0
            ? m.brand_listed_note({ count: integer(totals.listed) })
            : ''}
      />
      <StatTile
        label={m.brand_tile_impressions()}
        value={integerCompact(totals.impressions)}
        delta={delta(totals.impressions, totals.impressions_prev)}
      />
      <StatTile
        label={m.brand_tile_engagement()}
        value={percent(totals.engagement_rate)}
        note={m.brand_tile_bookmarks_note({
          bookmarks: integer(totals.bookmarks),
          engagements: integer(totals.engagements),
        })}
      />
      <StatTile
        label={m.brand_tile_posts()}
        value={integer(totals.posts_in_range)}
        note={totals.lifetime_posts > 0
          ? totals.breakout_posts > 0
            ? m.brand_posts_note({
                breakouts: integer(totals.breakout_posts),
                total: integer(totals.lifetime_posts),
              })
            : m.brand_posts_note_plain({ total: integer(totals.lifetime_posts) })
          : ''}
      />
    </div>

    {#if chartTrend}
      <div class="panel chart-panel">
        <div class="panel-head">
          <div class="chart-tabs" role="tablist">
            <button
              class="chart-tab"
              class:current={chartMode === 'followers'}
              role="tab"
              aria-selected={chartMode === 'followers'}
              onclick={() => (chartMode = 'followers')}
            >
              {m.brand_chart_followers()}
            </button>
            <button
              class="chart-tab"
              class:current={chartMode === 'impressions'}
              role="tab"
              aria-selected={chartMode === 'impressions'}
              onclick={() => (chartMode = 'impressions')}
            >
              {m.brand_chart_impressions()}
            </button>
          </div>
          <span class="mono chart-meta">
            {#if chartMode === 'followers'}
              {signedInt(totals.net_followers)}
            {:else}
              {integer(totals.impressions)}
            {/if}
          </span>
        </div>
        <TrendChart
          trend={chartTrend}
          title={chartMode === 'followers' ? m.brand_chart_followers() : m.brand_chart_impressions()}
        />
      </div>
    {/if}

    <div class="split">
      {#if accounts.length > 0}
        <div class="panel">
          <h3>{m.brand_accounts_heading()}</h3>
          <ul class="account-list">
            {#each accounts as acc (`${acc.source}:${acc.account}`)}
              <li class="account-row">
                <div class="account-main">
                  <span class="source-pill">{acc.source_name}</span>
                  {#if acc.url && !loot.demo}
                    <a class="handle" href={acc.url} target="_blank" rel="noreferrer">{acc.account}</a>
                  {:else}
                    <span class="handle">{acc.account}</span>
                  {/if}
                  {#if acc.display_name}
                    <span class="display-name">{acc.display_name}</span>
                  {/if}
                </div>
                <div class="account-metrics mono">
                  <span><strong>{integer(acc.followers)}</strong> ({signedInt(acc.net_followers)})</span>
                  {#if acc.following > 0}
                    <span class="dim">{integer(acc.following)} following · {ratioText(acc.follower_ratio)}×</span>
                  {/if}
                  {#if acc.listed > 0}
                    <span class="dim">{m.brand_listed_note({ count: integer(acc.listed) })}</span>
                  {/if}
                </div>
              </li>
            {/each}
          </ul>
        </div>
      {/if}

      {#if goals.length > 0}
        <div class="panel">
          <h3>{m.brand_goals_heading()}</h3>
          <ul class="goal-list">
            {#each goals as goal (`${goal.source}:${goal.account}:${goal.program}:${goal.metric}`)}
              <li class="goal-row">
                <div class="goal-top">
                  <div class="goal-title">
                    <span class="source-pill">{goal.source_name}</span>
                    <span>{goal.program} · <strong>{goalMetricLabel(goal)}</strong></span>
                  </div>
                  <div class="goal-right mono">
                    {#if goal.met}
                      <span class="met-pill">✓ {m.brand_goal_met()}</span>
                    {/if}
                    <span>{integerCompact(goal.current)} / {integerCompact(goal.target)}</span>
                  </div>
                </div>
                <div
                  class="goal-bar"
                  role="progressbar"
                  aria-valuenow={Math.round(goal.progress * 100)}
                  aria-valuemin="0"
                  aria-valuemax="100"
                >
                  <div class="goal-fill" class:met={goal.met} style="width: {Math.round(goal.progress * 100)}%"></div>
                </div>
              </li>
            {/each}
          </ul>
        </div>
      {/if}
    </div>

    {#if posts.length > 0}
      <div class="panel posts-panel">
        <h3>{m.brand_posts_heading()}</h3>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{m.brand_col_post()}</th>
                <th class="num">{m.brand_col_date()}</th>
                <th class="num">{m.brand_col_impressions()}</th>
                <th class="num">{m.brand_col_bookmarks()}</th>
                <th class="num">{m.brand_col_likes()}</th>
                <th class="num">{m.brand_col_replies()}</th>
                <th class="num">{m.brand_col_reposts()}</th>
                <th class="num">{m.brand_col_eng_rate()}</th>
              </tr>
            </thead>
            <tbody>
              {#each posts as post (`${post.source}:${post.post_id}`)}
                <tr class:breakout={post.breakout}>
                  <td class="post-cell">
                    <div class="post-head">
                      <span class="source-pill small">{post.source_name}</span>
                      {#if post.breakout}
                        <span class="breakout-pill">{m.brand_breakout_badge()}</span>
                      {/if}
                    </div>
                    {#if post.url && !loot.demo}
                      <a class="post-text" href={post.url} target="_blank" rel="noreferrer">
                        {post.text || post.post_id}
                      </a>
                    {:else}
                      <span class="post-text">{post.text || post.post_id}</span>
                    {/if}
                  </td>
                  <td class="num mono dim">{dayLabel(post.day)}</td>
                  <td class="num mono strong">{integer(post.impressions)}</td>
                  <td class="num mono">{integer(post.bookmarks)}</td>
                  <td class="num mono">{integer(post.likes)}</td>
                  <td class="num mono">{integer(post.replies)}</td>
                  <td class="num mono">{integer(post.reposts + post.quotes)}</td>
                  <td class="num mono">{percent(post.engagement_rate)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}
  {/if}
</section>

<style>
  .brand {
    max-width: 1080px;
    margin: 0 auto;
    padding: 1.25rem 1.25rem 2.5rem;
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }

  .titles {
    display: flex;
    align-items: baseline;
    gap: 0.7rem;
  }

  h2 {
    margin: 0;
    font-size: 1.15rem;
    font-weight: 700;
  }

  h3 {
    margin: 0 0 0.75rem;
    font-size: 0.78rem;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: var(--text-dim);
  }

  .range {
    font-size: 0.76rem;
    color: var(--text-faint);
  }

  .picker {
    display: inline-flex;
    gap: 0.25rem;
    background: var(--panel);
    border: 1px solid var(--border-soft);
    border-radius: var(--radius-sm);
    padding: 0.2rem;
  }

  .range-btn {
    border: 0;
    background: transparent;
    color: var(--text-dim);
    padding: 0.28rem 0.6rem;
    font-size: 0.78rem;
    border-radius: 6px;
  }

  .range-btn.current {
    background: var(--panel-2);
    color: var(--text);
    font-weight: 600;
  }

  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
    gap: 0.7rem;
  }

  .panel {
    background: linear-gradient(180deg, var(--panel), var(--panel-2));
    border: 1px solid var(--border-soft);
    border-radius: var(--radius);
    padding: 1rem 1.1rem;
  }

  .panel-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    margin-bottom: 0.5rem;
  }

  .chart-tabs {
    display: inline-flex;
    gap: 0.25rem;
    background: var(--bg);
    border: 1px solid var(--border-soft);
    border-radius: var(--radius-sm);
    padding: 0.18rem;
  }

  .chart-tab {
    border: 0;
    background: transparent;
    color: var(--text-dim);
    padding: 0.25rem 0.65rem;
    font-size: 0.78rem;
    border-radius: 6px;
  }

  .chart-tab.current {
    background: var(--panel-2);
    color: var(--text);
    font-weight: 600;
  }

  .chart-meta {
    font-size: 0.8rem;
    color: var(--text-dim);
  }

  .split {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
    gap: 0.85rem;
  }

  .account-list,
  .goal-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .account-row {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    padding-bottom: 0.7rem;
    border-bottom: 1px solid var(--border-soft);
  }

  .account-row:last-child {
    padding-bottom: 0;
    border-bottom: 0;
  }

  .account-main {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.45rem;
  }

  .handle {
    font-weight: 650;
    color: var(--text);
    text-decoration: none;
  }

  a.handle:hover {
    color: var(--accent);
    text-decoration: underline;
  }

  .display-name {
    color: var(--text-faint);
    font-size: 0.84rem;
  }

  .account-metrics {
    display: flex;
    flex-wrap: wrap;
    gap: 0.65rem;
    font-size: 0.8rem;
  }

  .source-pill {
    display: inline-flex;
    align-items: center;
    padding: 0.1rem 0.45rem;
    border-radius: 999px;
    font-size: 0.7rem;
    font-weight: 650;
    background: color-mix(in oklab, var(--accent) 14%, transparent);
    color: var(--accent);
    border: 1px solid color-mix(in oklab, var(--accent) 30%, transparent);
  }

  .source-pill.small {
    font-size: 0.66rem;
    padding: 0.05rem 0.36rem;
  }

  .breakout-pill {
    display: inline-flex;
    align-items: center;
    padding: 0.05rem 0.4rem;
    border-radius: 999px;
    font-size: 0.66rem;
    font-weight: 650;
    background: color-mix(in oklab, var(--epic) 18%, transparent);
    color: var(--epic);
    border: 1px solid color-mix(in oklab, var(--epic) 40%, transparent);
  }

  .goal-row {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }

  .goal-top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.4rem;
    font-size: 0.82rem;
  }

  .goal-title {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.45rem;
  }

  .goal-right {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.78rem;
    color: var(--text-dim);
  }

  .met-pill {
    padding: 0.05rem 0.4rem;
    border-radius: 999px;
    font-size: 0.68rem;
    font-weight: 650;
    background: color-mix(in oklab, var(--uncommon) 18%, transparent);
    color: var(--uncommon);
    border: 1px solid color-mix(in oklab, var(--uncommon) 38%, transparent);
  }

  .goal-bar {
    height: 7px;
    border-radius: 999px;
    background: var(--bg);
    border: 1px solid var(--border-soft);
    overflow: hidden;
  }

  .goal-fill {
    height: 100%;
    border-radius: 999px;
    background: linear-gradient(90deg, var(--rare), var(--accent));
    transition: width 0.25s ease;
  }

  .goal-fill.met {
    background: linear-gradient(90deg, var(--uncommon), #67f0a6);
  }

  .table-wrap {
    overflow-x: auto;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.82rem;
  }

  th {
    text-align: left;
    font-size: 0.69rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-faint);
    font-weight: 600;
    padding: 0.45rem 0.5rem;
    border-bottom: 1px solid var(--border);
    white-space: nowrap;
  }

  td {
    padding: 0.6rem 0.5rem;
    border-bottom: 1px solid var(--border-soft);
    vertical-align: top;
  }

  tr:last-child td {
    border-bottom: 0;
  }

  tr.breakout td {
    background: color-mix(in oklab, var(--epic) 5%, transparent);
  }

  .post-cell {
    min-width: 240px;
    max-width: 440px;
  }

  .post-head {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    margin-bottom: 0.2rem;
  }

  .post-text {
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    color: var(--text);
    text-decoration: none;
    line-height: 1.4;
  }

  a.post-text:hover {
    color: var(--accent);
    text-decoration: underline;
  }

  .num {
    text-align: right;
    white-space: nowrap;
  }

  .strong {
    font-weight: 650;
  }

  .dim {
    color: var(--text-faint);
  }

  .mono {
    font-family: var(--mono);
  }

  .empty {
    padding: 2rem 1.25rem;
    text-align: center;
    background: var(--panel);
    border: 1px solid var(--border-soft);
    border-radius: var(--radius);
    color: var(--text-dim);
  }

  .empty h3 {
    color: var(--text);
    font-size: 0.95rem;
    text-transform: none;
    letter-spacing: 0;
    margin-bottom: 0.4rem;
  }

  .note {
    color: var(--text-dim);
    font-size: 0.88rem;
  }

  .note.error {
    color: var(--cursed);
  }
</style>
