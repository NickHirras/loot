<script lang="ts">
  import { m } from '../paraglide/messages'
  import Notifications from './Notifications.svelte'
  import Proposals from './Proposals.svelte'
</script>

<main>
  <h1>{m.nav_inbox()}</h1>
  <p>{m.fb_portfolio_inbox()}</p>
  <Proposals />
  <Notifications />
</main>

<style>
  main { max-width: 1024px; margin: auto; padding: 2rem 1.1rem 4rem; overflow-wrap: anywhere; }
  h1 { font-size: 2rem; letter-spacing: -.04em; margin: 0; }
  p { color: var(--text-dim); margin: .3rem 0 1rem; }
</style>
