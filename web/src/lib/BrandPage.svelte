<script lang="ts">
  import { untrack } from 'svelte'
  import { scope } from './scope.svelte'
  import { brand } from './brand.svelte'
  import { loot } from './state.svelte'
  import StatTile from './StatTile.svelte'
  import TrendChart from './TrendChart.svelte'
  import { sourceName } from './labels'
  import { currentLocale } from './locale'
  import { seriesColor } from './palette'
  import type { HearthTrend, SocialDayPoint, SocialGoal, TrendPoint } from './types'
  import { BRAND_RANGES, currency, dayLabel, delta, integer, integerCompact, money, percent } from './types'
  import { m } from '../paraglide/messages'

  $effect(() => untrack(() => brand.activate()))

  type ChartMode = 'followers' | 'impressions' | 'watch_hours' | 'revenue'
  let chartMode = $state<ChartMode>('followers')
  let isolatedSource = $state<string | null>(null)

  const report = $derived(brand.report)
  const totals = $derived(report?.totals)
  const displayCurrency = $derived(report?.display_currency || loot.stats?.display_currency || 'USD')
  const off = $derived(report ? !report.enabled : brand.enabled === false)
  const rangeLabel = $derived(report ? `${report.from} → ${report.to}` : '')
  const days = $derived(report?.days ?? [])
  const accounts = $derived(report?.accounts ?? [])
  const posts = $derived(report?.posts ?? [])
  const goals = $derived(report?.goals ?? [])
  const yt = $derived(report?.youtube ?? null)
  const ytHasInsights = $derived(
    Boolean(
      yt &&
        (yt.has_retention ||
          yt.has_reach ||
          yt.has_audience_split ||
          yt.traffic_sources.length > 0 ||
          yt.videos.length > 0),
    ),
  )
  const otherPosts = $derived(yt && yt.videos.length > 0 ? posts.filter((p) => p.source !== 'youtube') : posts)

  const ytNonSubShare = $derived.by(() => {
    if (!yt || !yt.has_audience_split) return 0
    const total = yt.subscriber_views + yt.non_subscriber_views
    return total > 0 ? yt.non_subscriber_views / total : 0
  })

  const ytNonSubWatchShare = $derived.by(() => {
    if (!yt || !yt.has_audience_split) return 0
    const total = yt.subscriber_watch_hours + yt.non_subscriber_watch_hours
    return total > 0 ? yt.non_subscriber_watch_hours / total : 0
  })

  function formatDuration(sec: number): string {
    const total = Math.max(0, Math.round(sec))
    const h = Math.floor(total / 3600)
    const min = Math.floor((total % 3600) / 60)
    const s = total % 60
    if (h > 0) return `${h}h ${String(min).padStart(2, '0')}m`
    if (min > 0) return `${min}m ${String(s).padStart(2, '0')}s`
    return `${s}s`
  }

  function trafficSourceLabel(src: string): string {
    switch (src) {
      case 'browse':
        return m.brand_yt_traffic_browse()
      case 'suggested':
        return m.brand_yt_traffic_suggested()
      case 'search':
        return m.brand_yt_traffic_search()
      case 'shorts':
        return m.brand_yt_traffic_shorts()
      case 'external':
        return m.brand_yt_traffic_external()
      default:
        return m.brand_yt_traffic_other()
    }
  }

  const activeChartMode = $derived.by((): ChartMode => {
    if (chartMode === 'watch_hours' && !totals?.has_watch_hours) return 'followers'
    if (chartMode === 'revenue' && !totals?.has_revenue) return 'followers'
    return chartMode
  })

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
    if (goal.metric === 'impressions_30d') return m.brand_goal_impressions_30d()
    if (goal.metric === 'impressions_90d') return m.brand_goal_impressions_90d()
    if (goal.metric === 'subscribers') return m.brand_goal_subscribers()
    if (goal.metric === 'watch_hours_365d') return m.brand_goal_watch_hours_365d()
    if (goal.metric === 'shorts_views_90d') return m.brand_goal_shorts_views_90d()
    return goal.metric
  }

  function chartTitle(mode: ChartMode): string {
    switch (mode) {
      case 'followers':
        return m.brand_chart_followers()
      case 'impressions':
        return m.brand_chart_impressions()
      case 'watch_hours':
        return m.brand_chart_watch_hours()
      case 'revenue':
        return m.brand_chart_revenue()
    }
  }

  function round2(v: number): number {
    return Math.round(v * 100) / 100
  }

  /** Ordered platform sources contributing to the active chart mode (largest first). */
  const modeSources = $derived.by((): string[] => {
    if (days.length === 0) return []
    const mode = activeChartMode
    const rank = new Map<string, number>()

    if (mode === 'followers') {
      for (const d of days) {
        const bySrc = d.followers_by_source
        if (!bySrc) continue
        for (const [src, val] of Object.entries(bySrc)) {
          rank.set(src, val)
        }
      }
    } else {
      const seen = new Set<string>()
      for (const d of days) {
        const bySrc =
          mode === 'impressions'
            ? d.impressions_by_source
            : mode === 'watch_hours'
              ? d.watch_hours_by_source
              : d.revenue_base_by_source
        if (!bySrc) continue
        for (const [src, val] of Object.entries(bySrc)) {
          if (val === 0) continue
          seen.add(src)
          rank.set(src, (rank.get(src) ?? 0) + val)
        }
      }
      for (const src of rank.keys()) {
        if (!seen.has(src)) rank.delete(src)
      }
    }

    return [...rank.entries()]
      .sort((a, b) => (b[1] !== a[1] ? b[1] - a[1] : a[0].localeCompare(b[0])))
      .map(([src]) => src)
  })

  /** Active isolated platform when multiple platforms contribute to this chart mode. */
  const activeIsolatedSource = $derived(
    isolatedSource && modeSources.length > 1 && modeSources.includes(isolatedSource) ? isolatedSource : null,
  )

  function buildCumulativeTrend(
    daysList: SocialDayPoint[],
    from: string,
    to: string,
    opts: {
      metric: 'population' | 'revenue'
      unit: 'count' | 'money'
      displayCurrency?: string
      round: (v: number) => number
      getTotal: (d: SocialDayPoint) => number
      getBySource: (d: SocialDayPoint) => Record<string, number> | undefined
    },
    sources: string[],
    isolated: string | null,
  ): HearthTrend {
    const stacked = !isolated && sources.length > 1
    let running = 0
    let peak = 0
    let peakDay = ''
    const runningBySource: Record<string, number> = {}

    const points: TrendPoint[] = daysList.map((d) => {
      if (isolated) {
        const daily = opts.round(opts.getBySource(d)?.[isolated] ?? 0)
        running = opts.round(running + daily)
        if (daily >= peak) {
          peak = daily
          peakDay = d.day
        }
        return { day: d.day, value: running, daily }
      }

      if (stacked) {
        const srcMap = opts.getBySource(d)
        let dailySum = 0
        let totalRunning = 0
        const bySeries: Record<string, number> = {}
        for (const src of sources) {
          const dv = srcMap?.[src] ?? 0
          dailySum += dv
          runningBySource[src] = opts.round((runningBySource[src] ?? 0) + dv)
          bySeries[src] = runningBySource[src]
          totalRunning += runningBySource[src]
        }
        const daily = opts.round(dailySum)
        running = opts.round(totalRunning)
        if (daily >= peak) {
          peak = daily
          peakDay = d.day
        }
        return { day: d.day, value: running, daily, by_series: bySeries }
      }

      const daily = opts.round(opts.getTotal(d))
      running = opts.round(running + daily)
      if (daily >= peak) {
        peak = daily
        peakDay = d.day
      }
      return { day: d.day, value: running, daily }
    })

    return {
      metric: opts.metric,
      range: '30d',
      from,
      to,
      days: daysList.length,
      kind: 'cumulative',
      unit: opts.unit,
      display_currency: opts.displayCurrency,
      current: running,
      start: 0,
      change: running,
      peak,
      peak_day: peakDay,
      series_names: stacked ? sources : undefined,
      points,
    }
  }

  /** Converts the daily social series into TrendChart's HearthTrend shape. */
  const chartTrend = $derived.by((): HearthTrend | null => {
    if (!report || days.length === 0) return null
    const mode = activeChartMode
    const sources = modeSources
    const isolated = activeIsolatedSource

    if (mode === 'followers') {
      const stacked = !isolated && sources.length > 1
      let peak = 0
      let peakDay = ''
      let firstVal: number | null = null
      let lastVal = 0
      let isolatedNetTotal = 0

      const points: TrendPoint[] = days.map((d) => {
        if (isolated) {
          const bySrc = d.followers_by_source
          const val = bySrc && isolated in bySrc ? bySrc[isolated] : null
          const daily = d.net_followers_by_source?.[isolated] ?? 0
          isolatedNetTotal += daily
          if (val !== null) {
            if (firstVal === null) firstVal = val
            lastVal = val
            if (val >= peak) {
              peak = val
              peakDay = d.day
            }
          }
          return { day: d.day, value: val, daily }
        }

        if (d.followers !== null) {
          if (firstVal === null) firstVal = d.followers
          lastVal = d.followers
          if (d.followers >= peak) {
            peak = d.followers
            peakDay = d.day
          }
        }
        const bySeries = stacked && d.followers_by_source ? { ...d.followers_by_source } : undefined
        return { day: d.day, value: d.followers, daily: d.net_followers, by_series: bySeries }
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
        change: isolated ? isolatedNetTotal : report.totals.net_followers,
        peak,
        peak_day: peakDay,
        series_names: stacked ? sources : undefined,
        points,
      }
    }

    if (mode === 'watch_hours') {
      return buildCumulativeTrend(
        days,
        report.from,
        report.to,
        {
          metric: 'population',
          unit: 'count',
          round: round2,
          getTotal: (d) => d.watch_hours,
          getBySource: (d) => d.watch_hours_by_source,
        },
        sources,
        isolated,
      )
    }

    if (mode === 'revenue') {
      return buildCumulativeTrend(
        days,
        report.from,
        report.to,
        {
          metric: 'revenue',
          unit: 'money',
          displayCurrency,
          round: round2,
          getTotal: (d) => d.revenue_base,
          getBySource: (d) => d.revenue_base_by_source,
        },
        sources,
        isolated,
      )
    }

    return buildCumulativeTrend(
      days,
      report.from,
      report.to,
      {
        metric: 'population',
        unit: 'count',
        round: (v) => v,
        getTotal: (d) => d.impressions,
        getBySource: (d) => d.impressions_by_source,
      },
      sources,
      isolated,
    )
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
    {@const leader = [...accounts].sort((a,b)=>b.net_followers-a.net_followers)[0]}
    {#if leader && leader.net_followers>0}
      <div class="panel interpretation">
        <strong>{m.fb_leader({source:sourceName(leader.source),gain:integer(leader.net_followers)})}</strong>
        <p>{m.fb_followaction()}</p>
        <a href={scope.link('#/plan?experiment='+encodeURIComponent(m.fb_content({source:sourceName(leader.source)}))+'&note='+encodeURIComponent(m.fb_followaction()))}>{m.fb_experiment()} →</a>
      </div>
    {/if}
    <div class="tiles">
      <StatTile
        label={m.brand_tile_followers()}
        value={integer(totals.followers)}
        delta={delta(totals.followers, totals.followers - totals.net_followers)}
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
      {#if totals.has_watch_hours}
        <StatTile
          label={m.brand_tile_watch_hours()}
          value={ratioText(totals.watch_hours)}
          delta={delta(totals.watch_hours, totals.watch_hours_prev)}
        />
      {/if}
      {#if totals.has_revenue}
        <StatTile
          label={m.brand_tile_revenue()}
          value={currency(totals.revenue_base, displayCurrency)}
          delta={delta(totals.revenue_base, totals.revenue_base_prev)}
          note={totals.rpm > 0 ? m.brand_rpm_note({ rpm: money(totals.rpm, displayCurrency) }) : ''}
        />
      {/if}
    </div>

    {#if chartTrend}
      <div class="panel chart-panel">
        <div class="panel-head">
          <div class="chart-tabs" role="tablist">
            <button
              class="chart-tab"
              class:current={activeChartMode === 'followers'}
              role="tab"
              aria-selected={activeChartMode === 'followers'}
              onclick={() => (chartMode = 'followers')}
            >
              {m.brand_chart_followers()}
            </button>
            <button
              class="chart-tab"
              class:current={activeChartMode === 'impressions'}
              role="tab"
              aria-selected={activeChartMode === 'impressions'}
              onclick={() => (chartMode = 'impressions')}
            >
              {m.brand_chart_impressions()}
            </button>
            {#if totals.has_watch_hours}
              <button
                class="chart-tab"
                class:current={activeChartMode === 'watch_hours'}
                role="tab"
                aria-selected={activeChartMode === 'watch_hours'}
                onclick={() => (chartMode = 'watch_hours')}
              >
                {m.brand_chart_watch_hours()}
              </button>
            {/if}
            {#if totals.has_revenue}
              <button
                class="chart-tab"
                class:current={activeChartMode === 'revenue'}
                role="tab"
                aria-selected={activeChartMode === 'revenue'}
                onclick={() => (chartMode = 'revenue')}
              >
                {m.brand_chart_revenue()}
              </button>
            {/if}
          </div>
          <span class="mono chart-meta">
            {#if activeChartMode === 'followers'}
              {signedInt(chartTrend.change)}
            {:else if activeChartMode === 'watch_hours'}
              {ratioText(chartTrend.change)} hrs
            {:else if activeChartMode === 'revenue'}
              {money(chartTrend.change, displayCurrency)}
            {:else}
              {integer(chartTrend.change)}
            {/if}
          </span>
        </div>
        {#if activeIsolatedSource}
          <div class="legend-filter" role="group" aria-label={m.brand_chart_all_platforms()}>
            <button type="button" class="legend-back" onclick={() => (isolatedSource = null)}>
              ← {m.brand_chart_all_platforms()}
            </button>
            {#each modeSources as src (src)}
              <button
                type="button"
                class="legend-chip"
                class:active={activeIsolatedSource === src}
                aria-pressed={activeIsolatedSource === src}
                onclick={() => (isolatedSource = activeIsolatedSource === src ? null : src)}
              >
                <span class="swatch" style="background: {seriesColor(src)}"></span>
                <span>{sourceName(src)}</span>
              </button>
            {/each}
          </div>
        {/if}
        <TrendChart
          trend={chartTrend}
          title={activeIsolatedSource ? `${chartTitle(activeChartMode)} · ${sourceName(activeIsolatedSource)}` : chartTitle(activeChartMode)}
          code={displayCurrency}
          accentColor={activeIsolatedSource ? seriesColor(activeIsolatedSource) : undefined}
          onDrillSeries={(src) => (isolatedSource = src)}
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
                  {#if acc.monetized}
                    <span class="met-pill">{m.brand_monetized_badge()}</span>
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
                  {#if acc.watch_hours && acc.watch_hours > 0}
                    <span class="dim">{m.brand_account_watch_hours({ hours: ratioText(acc.watch_hours) })}</span>
                  {/if}
                  {#if acc.revenue_base && acc.revenue_base > 0}
                    <span class="rev-metric">
                      <strong>{money(acc.revenue_base, displayCurrency)}</strong>
                      {#if acc.rpm && acc.rpm > 0}
                        <span class="dim">· {m.brand_rpm_note({ rpm: money(acc.rpm, displayCurrency) })}</span>
                      {/if}
                    </span>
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

    {#if yt && ytHasInsights}
      <div class="yt-section">
        <div class="section-head">
          <h3>{m.brand_yt_heading()}</h3>
          {#if !yt.has_reach}
            <span class="yt-hint">{m.brand_yt_reach_hint()}</span>
          {/if}
        </div>

        {#if yt.has_retention || yt.has_reach || yt.has_audience_split}
          <div class="tiles">
            {#if yt.has_reach}
              <StatTile
                label={m.brand_yt_tile_ctr()}
                value={percent(yt.thumbnail_ctr)}
                delta={delta(yt.thumbnail_ctr, yt.thumbnail_ctr_prev)}
                note={m.brand_yt_tile_impressions_note({
                  impressions: integerCompact(yt.thumbnail_impressions),
                })}
              />
            {/if}
            {#if yt.has_retention}
              <StatTile
                label={m.brand_yt_tile_avd()}
                value={formatDuration(yt.avg_view_duration_sec)}
                delta={delta(yt.avg_view_duration_sec, yt.avg_view_duration_prev)}
                note={yt.avg_view_percentage > 0
                  ? m.brand_yt_tile_retention_note({ pct: percent(yt.avg_view_percentage / 100) })
                  : ''}
              />
            {/if}
            {#if yt.has_audience_split}
              <StatTile
                label={m.brand_yt_tile_discovery()}
                value={percent(ytNonSubShare)}
                note={m.brand_yt_tile_discovery_note({
                  non_sub: integerCompact(yt.non_subscriber_views),
                  sub: integerCompact(yt.subscriber_views),
                })}
              />
            {/if}
          </div>
        {/if}

        {#if yt.traffic_sources.length > 0 || yt.has_audience_split}
          <div class="split">
            {#if yt.traffic_sources.length > 0}
              <div class="panel">
                <h3>{m.brand_yt_traffic_heading()}</h3>
                <ul class="goal-list">
                  {#each yt.traffic_sources as ts (ts.source)}
                    <li class="goal-row">
                      <div class="goal-top">
                        <span><strong>{trafficSourceLabel(ts.source)}</strong></span>
                        <span class="goal-right mono">
                          <span>{percent(ts.share ?? 0)}</span>
                          <span class="dim">· {integerCompact(ts.views)}</span>
                          {#if ts.watch_hours && ts.watch_hours > 0}
                            <span class="dim">· {ratioText(ts.watch_hours)}h</span>
                          {/if}
                        </span>
                      </div>
                      <div class="goal-bar" aria-hidden="true">
                        <div class="goal-fill" style="width: {Math.round((ts.share ?? 0) * 100)}%"></div>
                      </div>
                    </li>
                  {/each}
                </ul>
              </div>
            {/if}

            {#if yt.has_audience_split}
              <div class="panel audience-panel">
                <h3>{m.brand_yt_audience_heading()}</h3>
                <div class="split-block">
                  <div class="split-labels">
                    <span>
                      <span class="dot dot-discovery"></span>
                      {m.brand_yt_audience_non_sub()} · <strong class="mono">{percent(ytNonSubShare)}</strong>
                    </span>
                    <span>
                      <span class="dot dot-loyal"></span>
                      {m.brand_yt_audience_sub()} · <strong class="mono">{percent(1 - ytNonSubShare)}</strong>
                    </span>
                  </div>
                  <div class="stacked-bar" aria-hidden="true">
                    <div class="stacked-discovery" style="width: {Math.round(ytNonSubShare * 100)}%"></div>
                    <div class="stacked-loyal" style="width: {Math.round((1 - ytNonSubShare) * 100)}%"></div>
                  </div>
                  <div class="split-counts mono dim">
                    <span>{integer(yt.non_subscriber_views)} views ({ratioText(yt.non_subscriber_watch_hours)}h · {percent(ytNonSubWatchShare)})</span>
                    <span>{integer(yt.subscriber_views)} views ({ratioText(yt.subscriber_watch_hours)}h)</span>
                  </div>
                </div>
                <p class="audience-note">{m.brand_yt_audience_note()}</p>
              </div>
            {/if}
          </div>
        {/if}

        {#if yt.videos.length > 0}
          <div class="panel posts-panel">
            <h3>{m.brand_yt_videos_heading()}</h3>
            <div class="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>{m.brand_yt_col_video()}</th>
                    <th class="num">{m.brand_col_date()}</th>
                    <th class="num">{m.brand_yt_col_views()}</th>
                    <th class="num">{m.brand_yt_col_watch_hours()}</th>
                    <th class="num">{m.brand_yt_col_retention()}</th>
                    {#if yt.has_reach}
                      <th class="num">{m.brand_yt_col_ctr()}</th>
                    {/if}
                    <th class="num">{m.brand_yt_col_subs()}</th>
                  </tr>
                </thead>
                <tbody>
                  {#each yt.videos as v (v.post_id)}
                    <tr class:breakout={v.breakout} class:gateway={v.gateway && !v.breakout}>
                      <td class="post-cell">
                        <div class="post-head">
                          {#if v.duration_seconds && v.duration_seconds > 0}
                            <span class="dur-pill mono">{formatDuration(v.duration_seconds)}</span>
                          {/if}
                          {#if v.gateway}
                            <span class="gateway-pill">{m.brand_yt_gateway_badge()}</span>
                          {/if}
                          {#if v.breakout}
                            <span class="breakout-pill">{m.brand_breakout_badge()}</span>
                          {/if}
                        </div>
                        {#if v.url && !loot.demo}
                          <a class="post-text" href={v.url} target="_blank" rel="noreferrer">
                            {v.title || v.post_id}
                          </a>
                        {:else}
                          <span class="post-text">{v.title || v.post_id}</span>
                        {/if}
                      </td>
                      <td class="num mono dim">{dayLabel(v.day)}</td>
                      <td class="num mono strong">{integer(v.views)}</td>
                      <td class="num mono">{v.watch_hours > 0 ? ratioText(v.watch_hours) : '—'}</td>
                      <td class="num mono">
                        {#if v.avg_view_duration_sec > 0 || v.avg_view_percentage > 0}
                          <div>{v.avg_view_duration_sec > 0 ? formatDuration(v.avg_view_duration_sec) : '—'}</div>
                          {#if v.avg_view_percentage > 0}
                            <div class="dim sub-cell">{percent(v.avg_view_percentage / 100)}</div>
                          {/if}
                        {:else}
                          <span class="dim">—</span>
                        {/if}
                      </td>
                      {#if yt.has_reach}
                        <td class="num mono">
                          {#if v.thumbnail_impressions && v.thumbnail_impressions > 0}
                            <div>{percent(v.thumbnail_ctr ?? 0)}</div>
                            <div class="dim sub-cell">{integerCompact(v.thumbnail_impressions)}</div>
                          {:else}
                            <span class="dim">—</span>
                          {/if}
                        </td>
                      {/if}
                      <td class="num mono">
                        {#if v.subscribers_gained > 0}
                          <div class="strong">+{integer(v.subscribers_gained)}</div>
                          {#if v.subscriber_rate > 0}
                            <div class="dim sub-cell">{m.brand_yt_subs_rate({ rate: ratioText(v.subscriber_rate) })}</div>
                          {/if}
                        {:else}
                          <span class="dim">—</span>
                        {/if}
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          </div>
        {/if}
      </div>
    {/if}

    {#if otherPosts.length > 0}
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
              {#each otherPosts as post (`${post.source}:${post.post_id}`)}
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
    flex-wrap: wrap;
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

  .legend-filter {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.45rem;
    margin: 0 0 0.5rem;
    font-size: 0.72rem;
  }

  .legend-back,
  .legend-chip {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.14rem 0.48rem;
    border: 1px solid var(--border-soft);
    border-radius: 999px;
    background: transparent;
    font-size: 0.72rem;
    color: var(--text-dim);
  }

  .legend-back:hover {
    color: var(--accent);
    border-color: color-mix(in oklab, var(--accent) 35%, transparent);
    background: color-mix(in oklab, var(--accent) 8%, transparent);
  }

  .legend-chip {
    border-color: transparent;
    opacity: 0.55;
  }

  .legend-chip:hover {
    opacity: 1;
    color: var(--text);
    background: var(--panel-2);
    border-color: var(--border);
  }

  .legend-chip.active {
    opacity: 1;
    color: var(--text);
    font-weight: 600;
    background: var(--panel-2);
    border-color: var(--border);
  }

  .swatch {
    width: 9px;
    height: 9px;
    border-radius: 2px;
    flex: 0 0 9px;
  }

  .split {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 320px), 1fr));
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

  .rev-metric {
    color: var(--uncommon);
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

  tr.gateway td {
    background: color-mix(in oklab, var(--uncommon) 5%, transparent);
  }

  .yt-section {
    display: flex;
    flex-direction: column;
    gap: 0.85rem;
  }

  .section-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .section-head h3 {
    margin: 0;
  }

  .yt-hint {
    font-size: 0.75rem;
    color: var(--text-faint);
  }

  .audience-panel {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    gap: 0.75rem;
  }

  .split-block {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }

  .split-labels,
  .split-counts {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0.5rem;
    font-size: 0.8rem;
  }

  .split-counts {
    font-size: 0.74rem;
  }

  .dot {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 999px;
    margin-right: 0.3rem;
  }

  .dot-discovery {
    background: var(--accent);
  }

  .dot-loyal {
    background: var(--uncommon);
  }

  .stacked-bar {
    display: flex;
    height: 10px;
    border-radius: 999px;
    overflow: hidden;
    background: var(--bg);
    border: 1px solid var(--border-soft);
  }

  .stacked-discovery {
    background: linear-gradient(90deg, var(--rare), var(--accent));
  }

  .stacked-loyal {
    background: linear-gradient(90deg, var(--uncommon), #67f0a6);
  }

  .audience-note {
    margin: 0;
    font-size: 0.75rem;
    color: var(--text-faint);
    line-height: 1.45;
  }

  .dur-pill {
    display: inline-flex;
    align-items: center;
    padding: 0.05rem 0.38rem;
    border-radius: 999px;
    font-size: 0.66rem;
    background: var(--bg);
    color: var(--text-dim);
    border: 1px solid var(--border-soft);
  }

  .gateway-pill {
    display: inline-flex;
    align-items: center;
    padding: 0.05rem 0.4rem;
    border-radius: 999px;
    font-size: 0.66rem;
    font-weight: 650;
    background: color-mix(in oklab, var(--uncommon) 18%, transparent);
    color: var(--uncommon);
    border: 1px solid color-mix(in oklab, var(--uncommon) 40%, transparent);
  }

  .sub-cell {
    font-size: 0.72rem;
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
  .interpretation p {margin:.4rem 0; color:var(--text-dim)}
  .interpretation a {color:var(--accent)}
  .split > *, .goal-right, .audience-panel { min-width:0; overflow-wrap:anywhere }
  .titles,.goal-right,.picker { flex-wrap:wrap }
</style>
