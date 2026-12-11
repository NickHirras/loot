<script lang="ts">
  import { onMount } from 'svelte'
  import { request } from './api'
  import { scope } from './scope.svelte'
  import { m } from '../paraglide/messages'

  type Provider = { enabled: boolean; demo: boolean; provider: string; model: string; host: string }
  type Preview = { prompt: string; digest: string; status: Provider }
  const presets = [
    { label: m.ask_brief, prompt: m.ask_brief_prompt, source: '' },
    { label: m.ask_explain, prompt: m.ask_explain_prompt, source: '' },
    { label: m.ask_week, prompt: m.ask_week_prompt, source: '' },
    { label: m.ask_feedback, prompt: m.ask_feedback_prompt, source: 'reviews' },
    { label: m.ask_compare, prompt: m.ask_compare_prompt, source: 'compare' },
    { label: m.ask_market, prompt: m.ask_market_prompt, source: 'radar' },
    { label: m.ask_plan, prompt: m.ask_plan_prompt, source: 'plan' },
  ]
  const mcpConfig = JSON.stringify(
    {
      mcpServers: { loot: { command: 'loot', args: ['mcp'], env: { LOOT_URL: 'http://127.0.0.1:8080' } } },
    },
    null,
    2,
  )
  let status = $state<Provider>()
  let unavailable = $state(false)
  let question = $state('')
  let plan = $state(false)
  let radar = $state(false)
  let reviews = $state(false)
  let peerReviews = $state(false)
  let error = $state('')
  let preview = $state<Preview>()
  let copied = $state(false)
  let answer = $state('')
  let busy = $state<'prepare' | 'ask' | ''>('')
  let active: AbortController | undefined

  function clearResult() {
    active?.abort()
    active = undefined
    preview = undefined
    answer = ''
    error = ''
    busy = ''
    copied = false
  }

  function choose(text: string, source = '') {
    clearResult()
    question = text
    plan = source === 'plan'
    radar = source === 'radar'
    reviews = source === 'reviews' || source === 'compare'
    peerReviews = source === 'compare'
  }

  // Deep links can prefill the question only. They can never add optional
  // private context, build a prompt or send anything to a provider.
  function fromHash() {
    const params = new URLSearchParams(location.hash.split('?')[1] ?? '')
    const preset = presets.find((p) => p.source === params.get('preset'))
    choose((params.get('question') ?? preset?.prompt() ?? '').slice(0, 1500))
  }

  onMount(() => {
    fromHash()
    const ctrl = new AbortController()
    request('/api/ai/status', { signal: ctrl.signal })
      .then(async (res) => {
        if (!res.ok) throw new Error()
        const initial = await res.json()
        if (!preview) status = initial
      })
      .catch(() => {
        unavailable = true
      })
    return () => {
      ctrl.abort()
      active?.abort()
    }
  })

  async function analyze(step: 'prepare' | 'ask') {
    if (!question.trim() || busy || (step === 'ask' && (!preview || !status?.enabled))) return
    const ctrl = new AbortController()
    active = ctrl
    busy = step
    error = ''
    const app = scope.current
    try {
      const res = await request('/api/ai/' + step + '?app=' + encodeURIComponent(app), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          question,
          plan,
          reviews,
          radar,
          peer_reviews: peerReviews,
          digest: preview?.digest,
        }),
        signal: ctrl.signal,
      })
      const data = await res.json()
      if (ctrl.signal.aborted || scope.current !== app) return
      if (!res.ok) {
        if (res.status === 409) preview = undefined
        error =
          res.status === 409
            ? m.ask_changed()
            : res.status === 429
              ? m.ask_busy()
              : res.status === 413
                ? m.ask_narrow()
                : res.status === 502
                  ? m.ask_failed()
                  : m.ask_error()
      } else if (step === 'prepare') {
        preview = data
        status = data.status
      } else answer = data.answer
    } catch {
      if (!ctrl.signal.aborted) error = m.ask_error()
    } finally {
      if (active === ctrl) {
        active = undefined
        busy = ''
      }
    }
  }

  async function copyPrompt() {
    const snapshot = preview
    if (!snapshot) return
    try {
      await navigator.clipboard.writeText(snapshot.prompt)
      if (preview === snapshot) {
        copied = true
        error = ''
      }
    } catch {
      if (preview === snapshot) error = m.ask_select()
    }
  }
</script>

<svelte:window onhashchange={fromHash} />

<main>
  <div class="eyebrow">{scope.label}</div>
  <h1>{m.ask_title()}</h1>
  <p>{m.ask_intro()}</p>
  <p class="status">
    {#if status?.enabled}
      {m.ask_provider({ model: status.model, provider: status.provider, host: status.host })}
    {:else if status}
      {status.demo ? m.ask_demo() : m.ask_offline()}
    {:else}
      {unavailable ? m.ask_unavailable() : m.ask_loading()}
    {/if}
  </p>

  <section>
    <div class="choices">
      {#each presets as preset}
        <button
          aria-pressed={question === preset.prompt()}
          onclick={() => choose(preset.prompt(), preset.source)}
        >
          {preset.label()}
        </button>
      {/each}
    </div>
    <label for="question">{m.ask_question()}</label>
    <textarea
      id="question"
      rows="3"
      maxlength="1500"
      placeholder={m.ask_placeholder()}
      bind:value={question}
      oninput={clearResult}></textarea>
    <fieldset>
      <legend>{m.ask_evidence()}</legend>
      <label><input type="checkbox" bind:checked={plan} onchange={clearResult} />{m.ask_notes()}</label>
      <label><input type="checkbox" bind:checked={radar} onchange={clearResult} />{m.ask_radar()}</label>
      <label><input type="checkbox" bind:checked={reviews} onchange={clearResult} />{m.ask_reviews()}</label>
      <label>
        <input type="checkbox" bind:checked={peerReviews} onchange={clearResult} />{m.ask_peer_reviews()}
      </label>
      {#if peerReviews || question === m.ask_compare_prompt()}<span class="small">
          {m.ask_peer_hint()}
        </span>{/if}
      {#if !reviews && question === m.ask_feedback_prompt()}<span class="small">
          {m.ask_feedback_hint()}
        </span>{/if}
    </fieldset>
    <p class="small">{m.ask_privacy()}</p>
    {#if !preview}
      <button class="primary" disabled={!question.trim() || !!busy} onclick={() => analyze('prepare')}>
        {busy === 'prepare' ? m.ask_preparing() : m.ask_prepare()}
      </button>
    {/if}
  </section>

  {#if preview}
    <section>
      <h2>{m.ask_ready()}</h2>
      <textarea class="prompt" aria-label={m.ask_prompt_label()} readonly rows="9" value={preview.prompt}
      ></textarea>
      <div class="actions">
        <button class:primary={!preview.status.enabled} onclick={copyPrompt}>
          {copied ? m.ask_copied() : m.ask_copy()}
        </button>
        {#if preview.status.enabled && !answer}
          {#if busy === 'ask'}
            <span role="status">{m.ask_wait()}</span>
            <button
              onclick={() => {
                active?.abort()
              }}
            >
              {m.ask_cancel()}
            </button>
          {:else}
            <button class="primary" onclick={() => analyze('ask')}>
              {m.ask_send({ model: preview.status.model })}
            </button>
          {/if}
        {/if}
        <button onclick={() => choose('')}>{m.ask_restart()}</button>
      </div>
    </section>
  {/if}

  {#if error}<p role="alert">{error}</p>{/if}
  {#if answer}
    <section aria-live="polite">
      <h2>{m.ask_answer()}</h2>
      <p class="answer">{answer}</p>
      <p class="small">{m.ask_caution()}</p>
      <div class="actions">
        <b>{m.ask_sources()}</b>
        <a href={scope.link('#/')}>{m.ask_source_brief()}</a>
        {#if reviews}<a href={scope.link('#/reviews')}>{m.ask_source_reviews()}</a>{/if}
        {#if radar || peerReviews}<a href={scope.link('#/radar')}>{m.ask_source_radar()}</a>{/if}
        {#if plan}<a href={scope.link('#/plan')}>{m.ask_source_plan()}</a>{/if}
      </div>
    </section>
  {/if}

  <details>
    <summary>{m.ask_config()}</summary>
    <p>{m.ask_mcp()}</p>
    <pre>{mcpConfig}</pre>
    <p>{m.ask_configure()}</p>
    <pre>LOOT_AI_PROVIDER=ollama
LOOT_AI_MODEL=&lt;model&gt;</pre>
  </details>
</main>

<style>
  main {
    max-width: 860px;
    margin: 0 auto;
    padding: clamp(1.1rem, 4vw, 2.5rem) 1.1rem 3rem;
    overflow-wrap: anywhere;
  }
  .eyebrow {
    font-size: 0.76rem;
    font-weight: 650;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--accent);
  }
  h1 {
    margin: 0.32rem 0;
    font-size: clamp(1.7rem, 4vw, 2.2rem);
    letter-spacing: -0.035em;
  }
  h2 {
    font-size: 1rem;
    margin: 0 0 0.8rem;
  }
  p {
    color: var(--text-dim);
    margin: 0.4rem 0 1.1rem;
  }
  section {
    padding: clamp(0.9rem, 3vw, 1.45rem);
    margin: 1rem 0;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }
  .choices,
  .actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.55rem;
    font-size: 0.86rem;
  }
  .choices {
    margin-bottom: 1.25rem;
  }
  .choices button[aria-pressed='true'] {
    color: var(--accent);
    border-color: var(--accent);
  }
  label,
  legend {
    font-size: 0.9rem;
    font-weight: 600;
  }
  textarea,
  pre {
    display: block;
    width: 100%;
    border: 1px solid var(--border);
    background: var(--bg);
    color: var(--text);
    padding: 0.86rem;
    border-radius: var(--radius-sm);
    font: inherit;
  }
  textarea {
    resize: vertical;
    margin: 0.45rem 0 1rem;
  }
  textarea:focus {
    outline: 1px solid var(--accent);
  }
  .prompt,
  pre {
    font: 0.8rem/1.5 var(--mono);
    overflow: auto;
  }
  fieldset {
    border: none;
    padding: 0;
    margin: 0;
    display: grid;
    gap: 0.5rem;
    min-width: 0;
  }
  legend {
    padding: 0 0 0.6rem;
  }
  fieldset label {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    font-weight: 400;
    cursor: pointer;
  }
  input {
    margin: 0;
    width: 1rem;
    height: 1rem;
    flex: 0 0 auto;
    accent-color: var(--accent);
  }
  .small,
  .status {
    font-size: 0.82rem;
    margin: 0.9rem 0;
  }
  button {
    overflow-wrap: anywhere;
  }
  button.primary {
    background: var(--accent);
    color: var(--bg);
    font-weight: 700;
    padding: 0.58rem 0.94rem;
  }
  button:disabled {
    opacity: 0.52;
    cursor: default;
  }
  .answer {
    white-space: pre-wrap;
    color: var(--text);
  }
  [role='alert'] {
    color: var(--legendary);
  }
  a,
  summary {
    color: var(--accent);
  }
  summary {
    cursor: pointer;
  }
  details {
    font-size: 0.88rem;
  }
  details p {
    margin-top: 0.75rem;
  }
</style>
