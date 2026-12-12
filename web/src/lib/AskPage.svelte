<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { request } from './api'
  import { scope } from './scope.svelte'
  import { m } from '../paraglide/messages'

  type Provider = { enabled: boolean; demo: boolean; provider: string; model: string; host: string }
  type Preview = { prompt: string; digest: string; status: Provider }
  type Turn = { question: string; answer: string; pasted: boolean }
  const presets = [
    { label: m.ask_brief, prompt: m.ask_brief_prompt, source: '' },
    { label: m.ask_explain, prompt: m.ask_explain_prompt, source: '' },
    { label: m.ask_week, prompt: m.ask_week_prompt, source: '' },
    { label: m.ask_audience, prompt: m.ask_audience_prompt, source: 'audience' },
    { label: m.ask_feedback, prompt: m.ask_feedback_prompt, source: 'reviews' },
    { label: m.ask_market, prompt: m.ask_advisor_market, source: 'radar' },
    { label: m.ask_plan, prompt: m.ask_plan_prompt, source: 'plan' },
    { label: m.ask_budget, prompt: m.ask_budget_prompt, source: 'plan' },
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
  let error = $state('')
  let preview = $state<Preview>()
  let copied = $state(false)
  let turns = $state<Turn[]>([])
  const latest = $derived(turns.at(-1))
  let external = $state('')
  let response = $state<HTMLElement>()
  let questionField: HTMLTextAreaElement
  let drafting = $state(false)
  let draftTitle = $state('')
  let draftNote = $state('')
  let busy = $state<'prepare' | 'ask' | ''>('')
  let active: AbortController | undefined

  function clearResult() {
    active?.abort()
    active = undefined
    preview = undefined
    external = ''
    error = ''
    busy = ''
    copied = false
  }

  function clearConversation() {
    clearResult()
    turns = []
    drafting = false
    draftTitle = draftNote = ''
  }

  function choose(text: string, source = '') {
    clearConversation()
    question = text
    plan = source === 'plan'
    radar = source === 'radar'
    reviews = source === 'reviews'
  }

  function follow(text: string) {
    clearResult()
    question = text
    questionField.focus()
  }

  async function receive(answer: string, pasted: boolean) {
    if (!answer.trim()) return
    turns = [...turns.slice(-2), { question: question.trim(), answer: answer.trim(), pasted }]
    question = ''
    drafting = false
    draftTitle = draftNote = ''
    clearResult()
    await tick()
    response?.scrollIntoView({ block: 'start' })
  }

  function draft() {
    if (!latest) return
    draftTitle = latest.answer.split(/\n/)[0].slice(0, 150)
    draftNote = latest.answer.slice(0, 2000)
    drafting = true
  }

  function openPlan() {
    const params = new URLSearchParams({ experiment: draftTitle.trim(), note: draftNote })
    location.hash = scope.link('#/plan?' + params.toString())
  }

  // Deep links can prefill the question only. They can never add optional
  // private context, build a prompt or send anything to a provider.
  function fromHash() {
    if (location.hash.split('?')[0] !== '#/ask') return
    const params = new URLSearchParams(location.hash.split('?')[1] ?? '')
    const preset = presets.find((p) => p.source === params.get('preset'))
    choose((params.get('question') ?? preset?.prompt() ?? '').slice(0, 1500))
    // A later scope change must not carry a previous product’s question.
    if (params.has('question') || params.has('preset')) {
      params.delete('question')
      params.delete('preset')
      history.replaceState(history.state, '', '#/ask' + (params.size ? '?' + params : ''))
    }
  }

  onMount(() => {
    fromHash()
    const unsubscribe = scope.onChange(() => choose(''))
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
      unsubscribe()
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
          history: turns.map((t) => ({
            question: t.question,
            answer: Array.from(t.answer).slice(0, 2400).join('').trim(),
          })),
          digest: preview?.digest,
        }),
        signal: ctrl.signal,
      })
      const data = await res.json()
      if (ctrl.signal.aborted || scope.current !== app) return
      if (!res.ok) {
        if (res.status === 409) clearResult()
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
      } else await receive(data.answer, false)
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
  <p>{m.ask_advisor_intro()}</p>
  <p class="status">
    {#if status?.enabled}
      {m.ask_provider({ model: status.model, provider: status.provider, host: status.host })}
    {:else if status}
      {status.demo ? m.ask_demo() : m.ask_offline()}
    {:else}
      {unavailable ? m.ask_unavailable() : m.ask_loading()}
    {/if}
  </p>

  {#if latest}
    <section bind:this={response} class="conversation" aria-live="polite">
      {#if turns.length > 1}
        <details class="previous">
          <summary>{m.ask_turns({ count: turns.length - 1 })}</summary>
          {#each turns.slice(0, -1) as turn}
            <h2>{turn.question}</h2>
            <p class="answer">{turn.answer}</p>
          {/each}
        </details>
      {/if}
      <h2>{latest.question}</h2>
      <small>{latest.pasted ? m.ask_pasted() : m.ask_answer()}</small>
      <p class="answer">{latest.answer}</p>
      <p class="small">{m.ask_caution()}</p>
      <div class="actions">
        <b>{m.ask_sources()}</b>
        <a href={scope.link('#/')}>{m.ask_source_brief()}</a>
        <a href={scope.link('#/brand')}>{m.ask_source_audience()}</a>
        {#if reviews}<a href={scope.link('#/reviews')}>{m.ask_source_reviews()}</a>{/if}
        {#if radar}<a href={scope.link('#/radar')}>{m.ask_source_radar()}</a>{/if}
        {#if plan}<a href={scope.link('#/plan')}>{m.ask_source_plan()}</a>{/if}
      </div>
      {#if drafting}
        <div class="draft">
          <p class="small">{m.ask_draft_help()}</p>
          <label>{m.ask_draft_title()}<textarea bind:value={draftTitle} maxlength="150" rows="2"></textarea></label>
          <label>{m.ask_draft_notes()}<textarea bind:value={draftNote} maxlength="2000" rows="4"></textarea></label>
          <div class="actions">
            <button class="primary" disabled={!draftTitle.trim()} onclick={openPlan}>{m.ask_open_plan()}</button>
            <button onclick={() => drafting = false}>{m.ask_cancel()}</button>
          </div>
        </div>
      {:else}
        <button class="draft-link" onclick={draft}>{m.ask_draft()}</button>
      {/if}
    </section>
  {/if}

  <section>
    <div class="choices">
      {#if latest}
        <button onclick={() => follow(m.ask_follow_next_prompt())}>{m.ask_follow_next()}</button>
        <button onclick={() => follow(m.ask_follow_check_prompt())}>{m.ask_follow_check()}</button>
        <button onclick={() => choose('')}>{m.ask_restart()}</button>
      {:else}
        {#each presets as preset}
          <button
            aria-pressed={question === preset.prompt()}
            onclick={() => choose(preset.prompt(), preset.source)}
          >
            {preset.label()}
          </button>
        {/each}
      {/if}
    </div>
    <label for="question">{latest ? m.ask_follow() : m.ask_question()}</label>
    <textarea
      id="question"
      bind:this={questionField}
      rows="3"
      maxlength="1500"
      placeholder={m.ask_placeholder()}
      bind:value={question}
      oninput={clearResult}></textarea>
    {#if latest}<p class="small">{m.ask_history_hint()}</p>{/if}
    <fieldset>
      <legend>{m.ask_evidence()}</legend>
      <label><input type="checkbox" bind:checked={plan} onchange={clearConversation} />{m.ask_advisor_plan()}</label>
      <label><input type="checkbox" bind:checked={radar} onchange={clearConversation} />{m.ask_advisor_radar()}</label>
      <label><input type="checkbox" bind:checked={reviews} onchange={clearConversation} />{m.ask_reviews()}</label>
      {#if !radar && question === m.ask_advisor_market()}<span class="small">
          {m.ask_market_hint()}
        </span>{/if}
      {#if !reviews && question === m.ask_feedback_prompt()}<span class="small">
          {m.ask_feedback_hint()}
        </span>{/if}
    </fieldset>
    <p class="small">{m.ask_advisor_privacy()}</p>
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
        {#if preview.status.enabled}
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
        {#if !latest}<button onclick={() => choose('')}>{m.ask_restart()}</button>{/if}
      </div>
      {#if !busy}
        {#key preview.digest}
          <details class="external">
            <summary>{m.ask_paste()}</summary>
            <p class="small">{m.ask_paste_help()}</p>
            <label>{m.ask_pasted()}<textarea rows="4" maxlength="12000" bind:value={external}></textarea></label>
            <button disabled={!external.trim()} onclick={() => receive(external, true)}>{m.ask_continue()}</button>
          </details>
        {/key}
      {/if}
    </section>
  {/if}

  {#if error}<p role="alert">{error}</p>{/if}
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
  .conversation {
    scroll-margin-top: 8rem;
    border-inline-start: 3px solid var(--accent);
  }
  .previous {
    margin-bottom: 1rem;
  }
  .previous h2, .draft-link {
    margin-top: 1rem;
  }
  .draft, .external {
    margin-top: 1rem;
    border-top: 1px solid var(--border);
    padding-top: 1rem;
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
