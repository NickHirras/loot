<script lang="ts">
  import { m } from '../paraglide/messages'
  import { withApp } from './route.svelte'
  import { getJSON } from './api'
  import { dayLabel, integer } from './types'
  import { risingCandidate, risingPeer, sameMarket, type Market } from './market'
  import { experimentLink, reviewTheme, reviewIdea, type ReviewOpportunity } from './marketReviews'
  import type { Watch } from './planning'

  let { app, targets, inspect, editing }: { editing: boolean; app: string; targets: Watch[]; inspect: (id: string) => void } = $props()
  let ideas = $state<ReviewOpportunity[]>([])
  let lead = $state<ReturnType<typeof risingCandidate>>()
  const rising = $derived(risingPeer(targets))
  const idea = $derived(rising ? ideas.find((o) => o.peer.id === rising.id) : ideas[0])
  const peer = $derived(rising ?? targets.find((t) => t.id === idea?.peer.id))
  const own = $derived(rising && sameMarket(rising, targets)[0])

  $effect(() => {
    let active = true
    ideas = []
    void getJSON<{ opportunities: ReviewOpportunity[] }>('/api/radar/reviews?app=' + encodeURIComponent(app))
      .then((data) => { if (active) ideas = data.opportunities })
      .catch(() => { /* Review coverage and retries are available under Reviews. */ })
    lead = undefined
    if (targets.some((t) => t.kind === 'apple' && t.role === 'own' && t.app)) {
      void getJSON<{ markets: Market[] }>('/api/radar/discovery?app=' + encodeURIComponent(app))
        .then((data) => { if (active) lead = risingCandidate(data.markets) })
        .catch(() => { /* Discover reports its own errors. */ })
    }
    return () => { active = false }
  })
</script>

{#if peer}
  <section>
    <div class="line">
      <strong>{m.radar_pulse_watch()}</strong>
      <small>{peer.app || m.radar_none()} · {peer.kind === 'apple' ? 'Apple App Store' : 'Google Play'} · {peer.country}</small>
    </div>
    {#if rising}
      <h2>{m.radar_pulse_head({ name: rising.name })}</h2>
      <p>{m.radar_pulse_growth({ count: integer(rising.weekly!), before: integer(rising.prior_weekly!), date: dayLabel(rising.as_of, true) })}
        {#if own}{m.radar_pulse_own({ name: own.name, count: integer(own.weekly!) })}{/if}
      </p>
    {:else if idea}
      <h2>{reviewTheme(idea.theme)} · {idea.peer.name}</h2>
    {/if}
    {#if idea}
      <p>
        {m.radar_pulse_theme({ theme: reviewTheme(idea.theme), count: idea.peer.count, total: idea.peer.total, name: idea.peer.name })}
        {#if idea.own}{m.radar_pulse_shared({ count: idea.own.count, total: idea.own.total, name: idea.own.name })}{/if}
      </p>
      <p class="idea"><b>{m.radar_themes_try()}</b> · {reviewIdea(idea.theme)}</p>
    {:else}
      <p>{m.radar_tip()}</p>
    {/if}
    <div class="line links">
      {#if idea}
        <a href={experimentLink(idea)}>{m.radar_themes_experiment()} →</a>
        <a href={withApp('#/radar?view=reviews', idea.app)}>{m.radar_pulse_reviews()}</a>
      {/if}
      <button disabled={editing} onclick={() => inspect(peer.id)}>{m.radar_pulse_trend()}</button>
    </div>
  </section>
{/if}
{#if lead}
  <a class="candidate" href={withApp('#/radar?view=discover', lead.market.app)}>
    <b>{m.radar_tab_discover()}</b> ·
    {m.radar_pulse_discover({ name: lead.candidate.name, term: lead.term, country: lead.market.country,
      gain: lead.gain, rank: lead.candidate.rank })} →
  </a>
{/if}

<style>
  section {
    background: linear-gradient(115deg, color-mix(in oklab, var(--accent) 6%, var(--panel)), var(--panel) 85%);
    border: 1px solid color-mix(in oklab, var(--accent) 26%, var(--border));
    border-radius: var(--radius); padding: clamp(1rem, 2vw, 1.3rem); margin-top: 1rem;
  }
  .candidate { display: block; margin-top: 0.75rem; line-height: 1.5; text-decoration: none; }
  .candidate:hover { text-decoration: underline; }
  .line { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.35rem 1rem; }
  strong { text-transform: uppercase; letter-spacing: 0.1em; font-size: 0.73rem; color: var(--accent); }
  h2 { font-size: 1.24rem; letter-spacing: -0.025em; margin: 0.55rem 0 0; }
  small, p { color: var(--text-dim); }
  p { margin: 0.3rem 0; font-size: 0.92rem; line-height: 1.55; }
  .idea { color: var(--text); margin-top: 0.7rem; }
  .links { margin-top: 0.8rem; gap: 0.65rem 1.25rem; }
  a, button { color: var(--accent); font-size: 0.87rem; }
  button { padding: 0; border: none; background: transparent; font-weight: normal; }
  button:hover { text-decoration: underline; }
</style>
