<script lang="ts">
  import { getJSON } from './api'
  import { dayLabel } from './types'
  import { withApp } from './route.svelte'
  import { m } from '../paraglide/messages'

  let { app, full = false }: { app: string; full?: boolean } = $props()
  type Review = {
    from: string
    to: string
    previous_from: string
    previous_to: string
    headline: string
    priorities: string[]
    outcomes: string[]
    goals: string[]
    context: string[]
    experiments: string[]
    coverage: string[]
  }
  let review = $state<Review>()
  let failed = $state(false)
  let retry = $state(0)
  const range = (start: string, end: string) => dayLabel(start) + ' – ' + dayLabel(end, true)

  $effect(() => {
    void retry
    const path = '/api/weekly?app=' + encodeURIComponent(app)
    let active = true
    let busy = false
    failed = false
    review = undefined

    async function refresh() {
      if (busy) return
      busy = true
      try {
        const next = await getJSON<Review>(path)
        if (active) {
          review = next
          failed = false
        }
      } catch {
        if (active) failed = true
      } finally {
        busy = false
      }
    }
    void refresh()
    const timer = setInterval(() => {
      if (!document.hidden) void refresh()
    }, 300000)
    return () => {
      active = false
      clearInterval(timer)
    }
  })
</script>

{#snippet links(data: Review)}
  <div class="actions">
    {#if !full}<a href={withApp('#/weekly', app)}>{m.fb_weekly_open()} →</a>{/if}
    <a href={withApp('#/plan', app)}>{m.fb_weekly_plan()} →</a>
    <a class="ask" href={withApp('#/ask?question=' + encodeURIComponent(m.fb_weekly_question({
      from: data.from, to: data.to,
    })), app)}>✧ {m.ask_title()}</a>
  </div>
{/snippet}

{#snippet priorities(data: Review)}
  <h2>{m.fb_weekly_priorities()}</h2>
  <ol>
    {#each data.priorities as action}<li>{action}</li>{/each}
  </ol>
  {@render links(data)}
{/snippet}

{#snippet status()}
  {#if failed}
    <p role="alert">{m.fb_failed()} <button onclick={() => retry++}>{m.fb_retry()}</button></p>
  {:else if !review}
    <p role="status">{m.fb_loading()}</p>
  {/if}
{/snippet}

{#if full}
  <main>
    <div class="line">
      <nav aria-label={m.scope_menu_label()}>
        <a href={withApp('#/',app)}>{m.fb_weekly_back()}</a>
        {#if app} / <a href="#/weekly">{m.fb_weekly_scoped()}</a>{/if}
        / <bdi>{app || m.fb_weekly_scoped()}</bdi>
      </nav>
      {#if review}
        <span>{m.fb_weekly_period({
          current: range(review.from, review.to),
          previous: range(review.previous_from, review.previous_to),
        })}</span>
      {/if}
    </div>
    <h1>{m.fb_weekly_title()}</h1>
    {@render status()}
    {#if review}
      <p class="headline">{review.headline}</p>
      {@const outcomes = review.outcomes.filter((text) => text !== review?.headline)}
      <div class="columns">
        <div>
          <section class="priority">
            {@render priorities(review)}
          </section>
          {#if review.context.length}
            <section>
              <h2>{m.fb_weekly_context()}</h2>
              {#each review.context as text}<p>{text}</p>{/each}
            </section>
          {/if}
          <section>
            <h2>{m.fb_weekly_goals()}</h2>
            {#each review.goals as text}<p>{text}</p>
            {:else}<p><a href={withApp('#/plan', app)}>{m.fb_weekly_no_goals()}</a></p>{/each}
          </section>
        </div>
        <div>
          {#if outcomes.length}
            <section>
              <h2>{m.fb_weekly_outcomes()}</h2>
              {#each outcomes as text}<p>{text}</p>{/each}
            </section>
          {/if}
          {#if review.experiments.length}
            <section>
              <h2>{m.fb_weekly_experiments()}</h2>
              {#each review.experiments as text}<p>{text}</p>{/each}
              <small>{m.fb_weekly_explain()}</small>
            </section>
          {/if}
          {#if review.coverage.length}
            <section>
              <h2 class="warn">{m.fb_weekly_coverage()}</h2>
              {#each review.coverage as text}<p>{text}</p>{/each}
            </section>
          {/if}
        </div>
      </div>
      <details class="method">
        <summary>{m.fb_weekly_method()}</summary>
        <p>{m.fb_weekly_notes()}</p>
        <p>{m.fb_weekly_action_notes()}</p>
      </details>
    {/if}
  </main>
{:else}
  <div class="weekly-card">
    {@render status()}
    {#if review}
      <details>
        <summary>
          <b>{m.fb_weekly_title()}</b>
          <span>{range(review.from, review.to)} · {m.fb_utc()}</span>
          <span>{review.headline}</span>
        </summary>
        {@render priorities(review)}
      </details>
    {/if}
  </div>
{/if}

<style>
  main, .weekly-card { overflow-wrap: anywhere; }
  main { max-width: 1150px; margin: auto; padding: 2rem 1.1rem 4rem; }
  h1, h2, p { margin: 0; }
  h1 { font-size: clamp(2rem, 4vw, 3rem); letter-spacing: -0.045em; margin: 1rem 0 0.4rem; }
  h2 { font-size: 1.08rem; letter-spacing: -0.02em; }
  p, li { line-height: 1.55; }
  p { margin-top: 0.6rem; }
  .headline { font-size: 1.16rem; margin-bottom: 1.4rem; }
  .actions, .line { display: flex; gap: 0.6rem 1.1rem; align-items: center; flex-wrap: wrap; }
  .line { justify-content: space-between; color: var(--text-dim); font-size: 0.87rem; }
  a { color: var(--accent); text-decoration: none; }
  a:hover { text-decoration: underline; }
  a.ask { color: var(--epic); }
  .columns { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 1rem; }
  section, .weekly-card {
    padding: clamp(1rem, 2vw, 1.4rem);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--panel);
    font-size: 0.94rem;
  }
  section + section { margin-top: 1rem; }
  section p + p { padding-top: 0.6rem; border-top: 1px solid var(--border); }
  section.priority { border-inline-start: 3px solid var(--accent); }
  ol { margin: 0.8rem 0 1rem; padding-inline-start: 1.5rem; }
  li { padding-inline-start: 0.4rem; margin-top: 0.65rem; }
  li::marker { color: var(--accent); font-weight: 650; }
  .warn { color: var(--legendary); }
  summary { cursor: pointer; }
  .method, small { display: block; color: var(--text-dim); font-size: 0.84rem; margin-top: 1rem; line-height: 1.5; }
  .weekly-card { margin-block: 0.9rem; font-size: 0.9rem; padding: 0.9rem 1rem; }
  .weekly-card summary span { margin-inline-start: 0.8rem; }
  .weekly-card summary span:first-of-type { font-size: 0.82rem; color: var(--text-dim); }
  .weekly-card h2 { margin-top: 1rem; }
  @media(max-width: 780px) {
    .columns { grid-template-columns: minmax(0,1fr); }
    .weekly-card summary span:last-of-type { display: block; margin: 0.45rem 0 0; }
  }
</style>
