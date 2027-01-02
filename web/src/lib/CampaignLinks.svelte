<script lang="ts">
  import { m } from '../paraglide/messages'
  import { appleCampaign, playCampaign } from './campaign'

  let store = $state('apple')
  let apple = $state('')
  let provider = $state('')
  let campaign = $state('')
  let pkg = $state('')
  let source = $state('')
  let medium = $state('')
  let copied = $state('')
  let error = $state('')
  const url = $derived(store === 'apple'
    ? appleCampaign(apple.trim(), provider.trim(), campaign)
    : playCampaign(pkg.trim(), source, medium, campaign))
  const filled = $derived(Boolean(campaign && (store === 'apple' ? apple && provider : pkg && source)))
  async function copy(link: string) {
    copied = error = ''
    try {
      await navigator.clipboard.writeText(link)
      copied = link
    } catch {
      error = link
    }
  }
</script>

<details class="sheet">
  <summary>{m.fb_coverage_campaigns()}</summary>
  <p>{m.fb_coverage_local()}</p>
  <div class="fields">
    <label>{m.fb_coverage_destination()}
      <select bind:value={store}>
        <option value="apple">App Store</option>
        <option value="play">Google Play</option>
      </select>
    </label>
    <label>{m.fb_coverage_campaign()}<input bind:value={campaign} placeholder="spring_launch" /></label>
    {#if store === 'apple'}
      <label>{m.fb_coverage_apple_id()}<input bind:value={apple} inputmode="numeric" placeholder="123456789" /></label>
      <label>{m.fb_coverage_provider()}<input bind:value={provider} inputmode="numeric" placeholder="123456" /></label>
    {:else}
      <label>{m.fb_coverage_package()}<input bind:value={pkg} placeholder="com.example.app" /></label>
      <label>utm_source<input bind:value={source} placeholder="newsletter" /></label>
      <label>utm_medium · {m.fb_coverage_optional()}<input bind:value={medium} placeholder="email" /></label>
    {/if}
  </div>
  <p>{store === 'apple' ? m.fb_coverage_apple_note() : m.fb_coverage_play_note()}</p>
  {#if url}
    <div class="result">
      <code dir="ltr">{url}</code>
      <button class="main-link" onclick={() => copy(url)}>{copied === url ? m.fb_coverage_copied() : m.fb_coverage_copy()}</button>
    </div>
    {#if error === url}<p role="alert">{m.recap_copy_error()}</p>{/if}
  {:else if filled}
    <p role="alert">{store === 'apple' ? m.fb_coverage_bad_apple() : m.fb_coverage_bad_play()}</p>
  {/if}
  <p>{m.fb_coverage_cloudflare()}
    <a href="https://github.com/NickHirras/loot/blob/main/docs/sources/cloudflareanalytics.md" target="_blank" rel="noreferrer">{m.fb_coverage_setup()} ↗</a>
  </p>
</details>

<style>
  details { margin-top: 1rem; }
  summary { font-size: 1.15rem; font-weight: 620; }
  .fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 175px), 1fr)); gap: 1rem; margin: 1rem 0; }
  label { font-size: .875rem; }
  .result { display: flex; align-items: center; flex-wrap: wrap; gap: 1rem; margin: 1rem 0; }
  code { flex: 1 1 15rem; user-select: all; font-size: .875rem; }
  [role=alert] { color: var(--caution); }
</style>
