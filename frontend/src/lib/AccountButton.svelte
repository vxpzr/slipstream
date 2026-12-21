<!-- The bottom of the sidebar: who is signed in, or a way to sign in. -->
<script lang="ts">
  import Avatar from './Avatar.svelte'
  import Icon from './Icon.svelte'
  import Swap from './Swap.svelte'
  import { keys } from './keys.svelte'
  import { grow } from './motion'
  import { store } from './store.svelte'

  let open = $state(false)
  let root: HTMLDivElement
</script>

<svelte:window onpointerdown={(e) => { if (open && !root.contains(e.target as Node)) open = false }} />

<div class="account" bind:this={root} role="presentation" onkeydown={(e) => { if (e.key === 'Escape') open = false }}>
  {#if open && store.account}
    <div class="panel" transition:grow>
      <button onclick={() => { open = false; store.view = 'settings' }}>Settings{#if keys.label('settings')}<span class="muted">{keys.label('settings')}</span>{/if}</button>
      <button onclick={() => { open = false; void store.signOut() }}>Sign out of GitHub</button>
    </div>
  {/if}
  <Swap value={store.account} id={(a) => a?.login ?? ''} y={6}>
    {#snippet children(a)}
      {#if a}
        <button class="face" aria-expanded={open} onclick={() => (open = !open)}>
          <span class="face-pic"><Avatar login={a.login} src={a.avatar} /></span>
          <span class="truncate">{a.name || a.login}</span>
        </button>
      {:else}
        <div class="pair">
          <button class="face" onclick={() => (store.signingIn = true)}><Icon name="user" />Sign in to GitHub</button>
          <button class="face gear" aria-label="Settings" title="Settings" onclick={() => (store.view = 'settings')}><Icon name="settings" /></button>
        </div>
      {/if}
    {/snippet}
  </Swap>
</div>

<style>
  .account { position: relative; flex: none; height: 38px; margin-top: auto; }
  .account :global(.swap) { border-radius: 8px; }
  .face { width: 100%; height: 100%; padding: 0 11px; display: flex; align-items: center; gap: 10px; border-radius: 8px; color: var(--muted); text-align: left; transition: background var(--quick), color var(--quick); }
  .face:hover, .face[aria-expanded="true"] { background: color-mix(in srgb, var(--text), transparent 93%); color: var(--text); }
  .pair { height: 100%; display: flex; }
  .gear { flex: none; width: 36px; padding: 0; justify-content: center; }
  .face-pic { margin-left: -3px; }
  .panel { position: absolute; z-index: 20; left: 0; right: 0; bottom: 44px; padding: 5px; transform-origin: 50% 100%; background: var(--raised); border: 1px solid var(--line); border-radius: 10px; box-shadow: var(--shadow); }
  .panel button { width: 100%; height: 32px; padding: 0 10px; border-radius: 6px; text-align: left; display: flex; align-items: center; justify-content: space-between; transition: background var(--quick); }
  .panel button:hover { background: var(--line); }
</style>
