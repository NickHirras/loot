<script lang="ts">
  import WeeklyReview from './lib/WeeklyReview.svelte'
  import FounderPage from './lib/FounderPage.svelte'
  import AskPage from './lib/AskPage.svelte'
  import ChestOverlay from './lib/ChestOverlay.svelte'
  import BrandPage from './lib/BrandPage.svelte'
  import CodexPage from './lib/CodexPage.svelte'
  import DevPanel from './lib/DevPanel.svelte'
  import Feed from './lib/Feed.svelte'
  import Header from './lib/Header.svelte'
  import QuestsPage from './lib/QuestsPage.svelte'
  import ReviewsPage from './lib/ReviewsPage.svelte'
  import RoadPage from './lib/RoadPage.svelte'
  import VaultPage from './lib/VaultPage.svelte'
  import { router } from './lib/route.svelte'
  import { scope } from './lib/scope.svelte'
  import { loot } from './lib/state.svelte'
  import { road } from './lib/road.svelte'
  import { brand } from './lib/brand.svelte'
  import { slots } from './lib/markup'
  import { m } from './paraglide/messages'

  $effect(() => {
    void loot.start()
    return () => loot.stop()
  })

  // Whether there is a Road tab at all depends on whether an ads source has
  // ever reported, so it is asked once up front rather than on first visit.
  $effect(() => road.watch())
  $effect(() => brand.watch())

  $effect(() => router.start(() => scope.syncFromHash()))

  // Browsers will not start an AudioContext without a gesture, so the banner
  // stays until the user clicks (or explicitly mutes).
  const needsUnlock = $derived((router.tab === 'feed' || router.tab === 'hearth') && !loot.audioReady && !loot.muted)

  // Ambient mode is the Hearth alone on the screen: no header, no footer, no
  // dev panel — nothing that would spoil a globe left running on a spare
  // monitor. The sound banner still shows, because a muted ambient globe is
  // half the experience and one click fixes it.
  const bare = $derived(router.ambient)

  // "press <kbd>m</kbd> to mute" is one sentence to a translator; the <kbd> is
  // a placeholder in it, so the key can move to wherever the sentence puts it.
  const muteHint = $derived(slots((key) => m.app_footer_mute_hint({ key })))
</script>

<svelte:window
  onkeydown={(e) => {
    if (e.key === 'm' && !e.metaKey && !e.ctrlKey && !(e.target instanceof HTMLElement && (e.target.isContentEditable || e.target.closest('input,textarea,select')))) loot.toggleMute()
  }}
/>

{#if needsUnlock}
  <button class="unlock" onclick={() => loot.enableAudio()}>
    <span class="speaker" aria-hidden="true">🔈</span>
    {m.app_enable_sounds()}
    <span class="dismiss" onclick={(e) => { e.stopPropagation(); loot.toggleMute() }} role="none"
      >{m.app_enable_sounds_dismiss()}</span
    >
  </button>
{/if}

{#if !bare}
  <Header />
{/if}

{#if router.tab === 'overview' || router.tab === 'apps' || router.tab === 'plan'}
  {#key scope.current}
    <FounderPage page={router.tab} />
  {/key}
{:else if router.tab === 'weekly'}
  <WeeklyReview app={scope.current} full />
{:else if router.tab === 'inbox'}
  {#await import('./lib/InboxPage.svelte')}
    <p role="status">{m.fb_loading()}</p>
  {:then page}
    <page.default />
  {:catch}
    <p role="alert">{m.fb_failed()} <button onclick={() => location.reload()}>{m.fb_retry()}</button></p>
  {/await}
{:else if router.tab === 'ask'}
  <AskPage />
{:else if router.tab === 'radar'}
  {#await import('./lib/RadarPage.svelte')}
    <p role="status">{m.radar_wait()}</p>
  {:then page}
    <page.default />
  {:catch}
    <p role="alert">{m.radar_error()} <button onclick={() => location.reload()}>{m.fb_retry()}</button></p>
  {/await}
{:else if router.tab === 'hearth'}
  {#await import('./lib/HearthPage.svelte')}
    <p role="status">{m.hearth_loading()}</p>
  {:then page}
    <page.default />
  {:catch}
    <p role="alert">{m.hearth_load_failed()} <button onclick={() => location.reload()}>{m.fb_retry()}</button></p>
  {/await}
{:else if router.tab === 'reviews'}
  <ReviewsPage />
{:else if router.tab === 'vault'}
  <VaultPage />
{:else if router.tab === 'road'}
  <RoadPage />
{:else if router.tab === 'brand'}
  <BrandPage />
{:else if router.tab === 'quests'}
  <QuestsPage />
{:else if router.tab === 'codex'}
  <CodexPage />
{:else}
  <Feed />
{/if}

{#if loot.chestOverlay}
  <ChestOverlay />
{/if}

{#if loot.devEnabled && !bare}
  <DevPanel />
{/if}

{#if !bare}
  <footer>
    <span>{m.app_footer_tagline()}</span>
    <span class="hint">{muteHint[0]}<kbd>m</kbd>{muteHint[1]}</span>
  </footer>
{/if}

<style>
  .unlock {
    position: sticky;
    top: 0;
    z-index: 30;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.6rem;
    width: 100%;
    border: 0;
    border-bottom: 1px solid color-mix(in oklab, var(--legendary) 35%, transparent);
    border-radius: 0;
    padding: 0.5rem 1rem;
    /* Installed on a phone this banner is the topmost thing on screen, so it
       is the one that has to clear the notch. */
    padding-top: max(0.5rem, env(safe-area-inset-top, 0px));
    font-size: 0.8rem;
    color: #1a1405;
    background: linear-gradient(90deg, var(--legendary), #ffd97a);
    font-weight: 600;
  }

  /* …and while it is there, the header behind it must not pad for the notch
     a second time. */
  :global(#app:has(> .unlock) > header) {
    padding-top: 0;
  }

  .unlock:hover {
    background: linear-gradient(90deg, #ffcf5c, var(--legendary));
  }

  .speaker {
    font-size: 0.95rem;
  }

  .dismiss {
    font-weight: 500;
    text-decoration: underline;
    opacity: 0.75;
    margin-left: 0.4rem;
  }

  .dismiss:hover {
    opacity: 1;
  }

  footer {
    display: flex;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.5rem;
    max-width: 780px;
    margin: 0 auto;
    padding: 1.2rem 1.1rem 2.5rem;
    padding-bottom: calc(2.5rem + env(safe-area-inset-bottom, 0px));
    border-top: 1px solid var(--border-soft);
    color: var(--text-faint);
    font-size: 0.72rem;
  }

  kbd {
    font-family: var(--mono);
    font-size: 0.9em;
    background: var(--panel-2);
    border: 1px solid var(--border);
    border-bottom-width: 2px;
    border-radius: 4px;
    padding: 0 0.3rem;
  }
</style>
