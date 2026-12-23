<script lang="ts">
  import { Clipboard } from '@wailsio/runtime'
  import { flip } from 'svelte/animate'
  import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import { folderName, place, type MenuItem } from './menu'
  import AccountButton from './AccountButton.svelte'
  import UpdateButton from './UpdateButton.svelte'
  import ContextMenu from './ContextMenu.svelte'
  import Icon from './Icon.svelte'
  import Mark from './Mark.svelte'
  import { builds } from './builds.svelte'
  import { inbox } from './inbox.svelte'
  import { MOVE, appear, ms } from './motion'
  import { store, type RepoInfo, type View } from './store.svelte'
  import { isMac } from './WindowControls.svelte'

  const nav: { view: Exclude<View, 'changelog'>; label: string }[] = [
    { view: 'inbox', label: 'Inbox' },
    { view: 'changes', label: 'Changes' },
    { view: 'history', label: 'History' },
    { view: 'pulls', label: 'Pull requests' },
    { view: 'builds', label: 'Builds' },
    { view: 'releases', label: 'Releases' },
  ]
  const at = $derived(nav.findIndex((n) => n.view === store.view))
  const changed = $derived(new Set(store.files().map((f) => f.path)).size)
  let menu = $state.raw<{ repo: RepoInfo; x: number; y: number } | null>(null)
  let page = $state('')

  $effect(() => {
    const repo = menu?.repo
    page = ''
    if (repo) void api.WebPage(repo.path).then((p) => { if (repo === menu?.repo) page = p }, () => {})
  })

  function items(repo: RepoInfo): MenuItem[] {
    return [
      { icon: 'repo', label: 'Open', disabled: repo.path === store.repo?.path, run: () => void store.openRepo(repo.path) },
      { icon: 'folder', label: `Show in ${folderName}`, run: () => store.showFolder(repo) },
      { icon: 'edit', label: `Open in ${store.editor || 'a code editor'}`, disabled: !store.editor, run: () => store.openIn(false, '', repo) },
      { icon: 'terminal', label: 'Open in a terminal', run: () => store.openIn(true, '', repo) },
      { icon: 'external', label: 'View on GitHub', disabled: !page, run: () => store.browse(page) },
      { icon: 'copy', label: 'Copy path', run: () => void Clipboard.SetText(repo.path).then(() => store.toast('Copied the path'), (e) => store.fail(e)) },
      { icon: 'close', label: 'Remove', apart: true, disabled: !store.canForget(repo), run: () => void store.forget(repo) },
    ]
  }

  // Alphabetical, so a repository never moves out from under the pointer.
  const repos = $derived([...store.recents].sort((a, b) => a.name.localeCompare(b.name) || a.path.localeCompare(b.path)))
</script>

<nav aria-label="Main" class={{ mac: isMac }}>
  <div class="views">
    <div class={['highlight', { off: at < 0 }]} style:transform="translateY({Math.max(at, 0) * 36}px)"></div>
    {#each nav as { view, label }}
      <button class={["item", { on: store.view === view }]} aria-current={store.view === view ? 'page' : undefined}
        onclick={() => (store.view = view)}>
        <Icon name={view} />{label}
        {#if view === 'inbox' && inbox.count}<span class="count" transition:appear>{inbox.count}</span>{/if}
        {#if view === 'changes' && changed}<span class="count" transition:appear>{changed}</span>{/if}
        {#if view === 'builds' && builds.state}<span class="count" transition:appear><Mark state={builds.state} /></span>{/if}
      </button>
    {/each}
  </div>

  <h2>Repositories</h2>
  <div class="repos">
    {#each repos as r (r.path)}
      <button class={["item", "repo", { on: r.path === store.repo?.path }]} title={r.path} onclick={() => store.openRepo(r.path)}
        oncontextmenu={(e) => (menu = { repo: r, ...place(e) })}
        animate:flip={{ duration: ms(MOVE) }} in:appear>
        <Icon name="repo" /><span class="truncate">{r.name}</span>
      </button>
    {/each}
  </div>
  <button class="item add" onclick={() => store.pickRepo()}><Icon name="plus" />Open repository</button>
  <div class="space"></div>
  <UpdateButton />
  <AccountButton />
</nav>
{#if menu}
  {#key menu}<ContextMenu x={menu.x} y={menu.y} label={menu.repo.name} items={items(menu.repo)} onclose={() => (menu = null)} />{/key}
{/if}

<style>
  nav { width: 208px; flex: none; padding: 10px 8px; background: var(--panel); border-right: 1px solid var(--line); display: flex; flex-direction: column; min-height: 0; --wails-draggable: drag; }
  nav > :not(.space, h2) { --wails-draggable: no-drag; }
  .mac { padding-top: 48px; }
  .views { position: relative; }
  .highlight { position: absolute; inset: 0 0 auto; height: 36px; border-radius: 8px; background: var(--accent-soft); transition: transform var(--move) var(--ease), opacity var(--move); }
  .off { opacity: 0; }
  .item { position: relative; width: 100%; height: 36px; padding: 0 11px; display: flex; align-items: center; gap: 10px; border-radius: 8px; color: var(--muted); text-align: left; transition: color var(--quick), background var(--quick); }
  .item:hover, .on { color: var(--text); }
  .count { margin-left: auto; font-size: 12px; font-variant-numeric: tabular-nums; }
  h2 { margin: 22px 11px 6px; font-size: 12px; font-weight: 500; color: var(--muted); }
  .repos { flex: 0 1 auto; min-height: 0; overflow: hidden auto; }
  .repo { height: 32px; }
  .repo.on { background: color-mix(in srgb, var(--text), transparent 93%); }
  .space { flex: 1 0 0; }
  .add { height: 32px; flex: none; }
</style>
