<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import AgentAsk from './lib/AgentAsk.svelte'
  import Clone from './lib/Clone.svelte'
  import Combine from './lib/Combine.svelte'
  import OperationBar from './lib/OperationBar.svelte'
  import FixDialog from './lib/FixDialog.svelte'
  import Fork from './lib/Fork.svelte'
  import Guard from './lib/Guard.svelte'
  import HuntDialog from './lib/HuntDialog.svelte'
  import Icon from './lib/Icon.svelte'
  import MergeDialog from './lib/MergeDialog.svelte'
  import NewPull from './lib/NewPull.svelte'
  import NewRepo from './lib/NewRepo.svelte'
  import Palette from './lib/Palette.svelte'
  import Publish from './lib/Publish.svelte'
  import GuestBuild from './lib/GuestBuild.svelte'
  import AllowBuild from './lib/AllowBuild.svelte'
  import PublishRelease from './lib/PublishRelease.svelte'
  import Sidebar from './lib/Sidebar.svelte'
  import SignIn from './lib/SignIn.svelte'
  import Swap from './lib/Swap.svelte'
  import Toasts from './lib/Toasts.svelte'
  import TopBar from './lib/TopBar.svelte'
  import UpdateButton from './lib/UpdateButton.svelte'
  import WindowControls, { isMac } from './lib/WindowControls.svelte'
  import WorkDialog from './lib/WorkDialog.svelte'
  import { agents } from './lib/agents.svelte'
  import { builds } from './lib/builds.svelte'
  import { hunt } from './lib/hunt.svelte'
  import { inbox } from './lib/inbox.svelte'
  import { keys } from './lib/keys.svelte'
  import { pulls, shared } from './lib/pulls.svelte'
  import { making } from './lib/making.svelte'
  import { releases } from './lib/releases.svelte'
  import { store } from './lib/store.svelte'
  import { updates } from './lib/updates.svelte'
  import { work } from './lib/work.svelte'
  import Builds from './views/Builds.svelte'
  import Changelog from './views/Changelog.svelte'
  import Changes from './views/Changes.svelte'
  import Inbox from './views/Inbox.svelte'
  import History from './views/History.svelte'
  import Pulls from './views/Pulls.svelte'
  import Releases from './views/Releases.svelte'
  import Settings from './views/Settings.svelte'

  const viewOf = (id: string) => id.slice(id.lastIndexOf('|') + 1)

  onMount(() => void store.start())
  onMount(() => agents.start())
  $effect(() => {
    const login = store.account?.login ?? ''
    untrack(() => inbox.start(login))
  })

  $effect(() => {
    const [repo, login, branch] = [store.repo?.path ?? '', store.account?.login ?? '', store.status?.branch ?? '']
    untrack(() => void builds.start(repo, login, branch))
  })

  function onkeydown(e: KeyboardEvent) {
    if (e.defaultPrevented || keys.recording) return
    if (store.palette && e.key === 'Escape') return store.togglePalette()
    const command = keys.find(e)
    if (!command || (command.when && !command.when())) return
    if (store.signingIn || shared.merging || pulls.creating || store.combining || store.forking || store.stopping || store.guard || store.fixing || agents.asks.length || work.asking || store.cloning.open || store.creating || store.publishing || releases.asking || making.asking || making.guest?.asking || hunt.asking) return
    if (store.palette && command.id !== 'palette') return
    if (!store.repo && !['open', 'new', 'clone', 'settings'].includes(command.id)) return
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
            <OperationBar />
            <main>
              <Swap value={`${store.view === 'inbox' ? '' : store.repo?.path}|${store.view}`} id={(v) => v} y={8}>
                {#snippet children(v)}
                  {#if viewOf(v) === 'changes'}<Changes />
                  {:else if viewOf(v) === 'history'}<History />
                  {:else if viewOf(v) === 'pulls'}<Pulls />
                  {:else if viewOf(v) === 'builds'}<Builds />
                  {:else if viewOf(v) === 'releases'}<Releases />
                  {:else if viewOf(v) === 'settings'}<Settings />
                  {:else if viewOf(v) === 'changelog'}<Changelog />
                  {:else}<Inbox />
                  {/if}
                {/snippet}
              </Swap>
            </main>
          </div>
        </div>
      {:else}
        <Swap value={store.view} id={(v) => (v === 'settings' || v === 'changelog' ? v : '')} y={8}>
          {#snippet children(view)}
            {#if view === 'settings' || view === 'changelog'}
              <div class="alone">
                <button class={['corner', 'back', { mac: isMac }]} onclick={() => (view === 'changelog' ? updates.leave() : (store.view = 'changes'))}><span><Icon name="chevron" /></span>Back</button>
                <div class="rest">{#if view === 'settings'}<Settings />{:else}<Changelog />{/if}</div>
              </div>
            {:else}
              <div class="empty">
                <strong>Open a repository to get started</strong>
                Choose any folder on this computer that uses Git.
                <button class="btn primary first" onclick={() => store.pickRepo()}>Open repository</button>
                <button class="btn second" onclick={() => (store.cloning = { open: true, busy: false })}>Clone from GitHub</button>
                <button class="btn second" onclick={() => (store.creating = { folder: '' })}>New repository</button>
              </div>
              <button class="corner gear" aria-label="Settings" title="Settings" onclick={() => (store.view = 'settings')}><Icon name="settings" /></button>
              <div class="update"><UpdateButton /></div>
            {/if}
          {/snippet}
        </Swap>
        <div class="handle"></div>
      {/if}
    {/snippet}
  </Swap>
{/if}

{#if store.signingIn}<SignIn />{/if}
{#if shared.merging}<MergeDialog {...shared.merging} />{/if}
{#if pulls.creating}<NewPull />{/if}
{#if store.combining}<Combine />{/if}
{#if store.forking}<Fork />{/if}
{#if store.guard}<Guard />{/if}
{#if work.asking}<WorkDialog ask={work.asking} />{/if}
{#if store.cloning.open}<Clone />{/if}
{#if store.creating}<NewRepo folder={store.creating.folder} />{/if}
{#if store.publishing}<Publish />{/if}
{#if making.asking}<AllowBuild {...making.asking} />{/if}
{#if releases.asking}<PublishRelease release={releases.asking} />{/if}
{#if hunt.asking}<HuntDialog good={hunt.asking.good} />{/if}
{#if store.palette}<Palette />{/if}
{#if store.fixing}{#key store.fixing}<FixDialog fix={store.fixing} />{/key}{/if}
{#if agents.asks.length}{#key agents.asks[0].id}<AgentAsk ask={agents.asks[0]} more={agents.asks.length - 1} />{/key}{/if}
{#if making.guest}<GuestBuild guest={making.guest} />{/if}
<Toasts />
{#if !isMac}<WindowControls />{/if}

<style>
  .app { height: 100%; display: flex; }
  .main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  main { flex: 1; min-height: 0; }
  .handle { position: absolute; inset: 0 0 auto; height: 52px; --wails-draggable: drag; }
  .alone { height: 100%; display: flex; flex-direction: column; }
  .rest { flex: 1; min-height: 0; border-top: 1px solid var(--line); }
  .corner { height: 36px; display: flex; align-items: center; gap: 6px; border-radius: 8px; color: var(--muted); transition: background var(--quick), color var(--quick); --wails-draggable: no-drag; }
  .corner:hover { background: color-mix(in srgb, var(--text), transparent 93%); color: var(--text); }
  .gear { position: absolute; left: 12px; bottom: 12px; width: 36px; justify-content: center; }
  .update { position: absolute; left: 56px; bottom: 3px; width: 200px; --wails-draggable: no-drag; }
  .back { flex: none; align-self: flex-start; position: relative; z-index: 1; margin: 8px; padding: 0 12px 0 8px; }
  .back.mac { margin-left: 84px; } /* clear of the traffic lights */
  .back span { transform: rotate(90deg); }
  .second { margin-top: 4px; }
  .first { margin-top: 14px; }
</style>
