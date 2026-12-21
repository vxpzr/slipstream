<script lang="ts">
  import { onMount } from 'svelte'
  import MergeDialog from './lib/MergeDialog.svelte'
  import NewPull from './lib/NewPull.svelte'
  import Palette from './lib/Palette.svelte'
  import Sidebar from './lib/Sidebar.svelte'
  import SignIn from './lib/SignIn.svelte'
  import Swap from './lib/Swap.svelte'
  import Toasts from './lib/Toasts.svelte'
  import TopBar from './lib/TopBar.svelte'
  import WindowControls, { isMac } from './lib/WindowControls.svelte'
  import { keys } from './lib/keys.svelte'
  import { pulls } from './lib/pulls.svelte'
  import { store } from './lib/store.svelte'
  import Changes from './views/Changes.svelte'
  import History from './views/History.svelte'
  import Pulls from './views/Pulls.svelte'
  import Settings from './views/Settings.svelte'

  const viewOf = (id: string) => id.slice(id.lastIndexOf('|') + 1)

  onMount(() => void store.start())

  function onkeydown(e: KeyboardEvent) {
    if (e.defaultPrevented || keys.recording) return
    if (store.palette && e.key === 'Escape') return store.togglePalette()
    const command = keys.find(e)
    if (!command || (command.when && !command.when())) return
    if (store.signingIn || pulls.merging !== null || pulls.creating) return
    if (store.palette && command.id !== 'palette') return
    if (!store.repo && command.id !== 'open') return
    e.preventDefault()
    if (!e.repeat) command.run()
  }
</script>

<svelte:window {onkeydown} />

{#if store.ready}
  <Swap value={store.repo !== null} id={String}>
    {#snippet children(open)}
      {#if open}
        <div class="app">
          <Sidebar />
          <div class="main">
            <TopBar />
            <main>
              <Swap value={`${store.repo?.path}|${store.view}`} id={(v) => v} y={8}>
                {#snippet children(v)}
                  {#if viewOf(v) === 'changes'}<Changes />
                  {:else if viewOf(v) === 'history'}<History />
                  {:else if viewOf(v) === 'pulls'}<Pulls />
                  {:else if viewOf(v) === 'settings'}<Settings />
                  {:else}
                    <div class="empty">
                      <strong>The inbox is being built</strong>Review requests, failing checks and mentions from every repo will land here.
                      {#if !store.account}<button class="btn first" onclick={() => (store.signingIn = true)}>Sign in to GitHub</button>{/if}
                    </div>
                  {/if}
                {/snippet}
              </Swap>
            </main>
          </div>
        </div>
      {:else}
        <div class="handle"></div>
        <div class="empty">
          <strong>Open a repository to get started</strong>
          Choose any folder on this computer that uses Git.
          <button class="btn primary first" onclick={() => store.pickRepo()}>Open repository</button>
        </div>
      {/if}
    {/snippet}
  </Swap>
{/if}

{#if store.signingIn}<SignIn />{/if}
{#if pulls.merging !== null}<MergeDialog number={pulls.merging} />{/if}
{#if pulls.creating}<NewPull />{/if}
{#if store.palette}<Palette />{/if}
<Toasts />
{#if !isMac}<WindowControls />{/if}

<style>
  .app { height: 100%; display: flex; }
  .main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  main { flex: 1; min-height: 0; }
  .handle { position: absolute; inset: 0 0 auto; height: 52px; --wails-draggable: drag; }
  .first { margin-top: 14px; }
</style>
