<!-- The bottom of the sidebar: who is signed in, or a way to sign in. -->
<script lang="ts">
  import Icon from './Icon.svelte'
  import Swap from './Swap.svelte'
  import { grow } from './motion'
  import { store } from './store.svelte'

  let open = $state(false)
  let root: HTMLDivElement
</script>

<svelte:window onpointerdown={(e) => { if (open && !root.contains(e.target as Node)) open = false }} />

<div class="account" bind:this={root} role="presentation" onkeydown={(e) => { if (e.key === 'Escape') open = false }}>
  {#if open && store.account}
    <div class="panel" transition:grow>
      <button onclick={() => { open = false; void store.signOut() }}>Sign out of GitHub</button>
    </div>
  {/if}
  <Swap value={store.account} id={(a) => a?.login ?? ''} y={6}>
    {#snippet children(a)}
      {#if a}
        <button class="face" aria-expanded={open} onclick={() => (open = !open)}>
          <span class="avatar">{a.login[0].toUpperCase()}
            <img src={a.avatar} alt="" onerror={(e) => ((e.currentTarget as HTMLElement).style.display = 'none')} /></span>
          <span class="truncate">{a.name || a.login}</span>
        </button>
      {:else}
        <button class="face" onclick={() => (store.signingIn = true)}><Icon name="user" />Sign in to GitHub</button>
      {/if}
    {/snippet}
  </Swap>
</div>

<style>
  .account { position: relative; flex: none; height: 38px; margin-top: auto; }
  .account :global(.swap) { border-radius: 8px; }
  .face { width: 100%; height: 100%; padding: 0 11px; display: flex; align-items: center; gap: 10px; border-radius: 8px; color: var(--muted); text-align: left; transition: background var(--quick), color var(--quick); }
  .face:hover, .face[aria-expanded="true"] { background: color-mix(in srgb, var(--text), transparent 93%); color: var(--text); }
  .avatar { position: relative; flex: none; width: 22px; height: 22px; margin-left: -3px; display: grid; place-items: center; border-radius: 50%; overflow: hidden; background: var(--accent); color: var(--on-accent); font-size: 11px; font-weight: 600; }
  img { position: absolute; inset: 0; width: 100%; height: 100%; }
  .panel { position: absolute; z-index: 20; left: 0; right: 0; bottom: 44px; padding: 5px; transform-origin: 50% 100%; background: var(--raised); border: 1px solid var(--line); border-radius: 10px; box-shadow: var(--shadow); }
  .panel button { width: 100%; height: 32px; padding: 0 10px; border-radius: 6px; text-align: left; transition: background var(--quick); }
  .panel button:hover { background: var(--line); }
</style>
