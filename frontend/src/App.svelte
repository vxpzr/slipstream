<script lang="ts">
  import { onMount } from 'svelte'
  import Palette from './lib/Palette.svelte'
  import Sidebar from './lib/Sidebar.svelte'
  import SignIn from './lib/SignIn.svelte'
  import Swap from './lib/Swap.svelte'
  import Toasts from './lib/Toasts.svelte'
  import TopBar from './lib/TopBar.svelte'
  import WindowControls, { isMac } from './lib/WindowControls.svelte'
  import { store, type View } from './lib/store.svelte'
  import Changes from './views/Changes.svelte'
  import History from './views/History.svelte'

  let palette = $state(false)
  let returnTo: HTMLElement | null = null
  const views: View[] = ['inbox', 'changes', 'history', 'pulls']

  const viewOf = (id: string) => id.slice(id.lastIndexOf('|') + 1)

  onMount(() => void store.start())

  function togglePalette() {
    palette = !palette
    if (palette) returnTo = document.activeElement as HTMLElement | null
    else returnTo?.focus()
  }

  function onkeydown(e: KeyboardEvent) {
    if (palette && e.key === 'Escape') return togglePalette()
    if (!(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey) return
    const view = views[Number(e.key) - 1]
    if (store.signingIn) return
    if (e.key === 'k' && store.repo) togglePalette()
    else if (e.key === 'o') void store.pickRepo()
    else if (view && store.repo && !palette) store.view = view
    else return
    e.preventDefault()
  }
</script>

<svelte:window {onkeydown} />

{#snippet later(what: string, plan: string)}
  <div class="empty">
    <strong>{what} {what.endsWith('s') ? 'are' : 'is'} being built</strong>{plan}
    {#if !store.account}<button class="btn first" onclick={() => (store.signingIn = true)}>Sign in to GitHub</button>{/if}
  </div>
{/snippet}

{#if store.ready}
  <Swap value={store.repo !== null} id={String}>
    {#snippet children(open)}
      {#if open}
        <div class="app">
          <Sidebar />
          <div class="main">
            <TopBar onpalette={togglePalette} />
            <main>
              <Swap value={`${store.repo?.path}|${store.view}`} id={(v) => v} y={8}>
                {#snippet children(v)}
                  {#if viewOf(v) === 'changes'}<Changes />
                  {:else if viewOf(v) === 'history'}<History />
                  {:else if viewOf(v) === 'pulls'}
                    {@render later('Pull requests', "You'll review, comment and merge here.")}
                  {:else}
                    {@render later('The inbox', 'Review requests, failing checks and mentions from every repo will land here.')}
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
{#if palette}<Palette onclose={togglePalette} />{/if}
<Toasts />
{#if !isMac}<WindowControls />{/if}

<style>
  .app { height: 100%; display: flex; }
  .main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  main { flex: 1; min-height: 0; }
  .handle { position: absolute; inset: 0 0 auto; height: 52px; --wails-draggable: drag; }
  .first { margin-top: 14px; }
</style>
