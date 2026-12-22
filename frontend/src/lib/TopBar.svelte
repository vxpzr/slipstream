<script lang="ts">
  import Icon from './Icon.svelte'
  import ContextMenu from './ContextMenu.svelte'
  import Menu from './Menu.svelte'
  import Picker, { type Choice } from './Picker.svelte'
  import Swap from './Swap.svelte'
  import { keys } from './keys.svelte'
  import { pulls } from './pulls.svelte'
  import { store, type Branch } from './store.svelte'
  import { work } from './work.svelte'
  import { isMac } from './WindowControls.svelte'

  let more = $state.raw<{ branch: Branch; x: number; y: number } | null>(null)

  const repoChoices = $derived<Choice[]>([
    ...store.recents.map((r): Choice => ({ key: r.path, label: r.name, hint: r.path, icon: 'repo', current: r.path === store.repo?.path, run: () => void store.openRepo(r.path) })),
    { key: 'open', label: 'Open a repository…', icon: 'folder', run: () => void store.pickRepo() },
    { key: 'new', label: 'New repository…', icon: 'plus', run: () => (store.creating = { folder: '' }) },
    { key: 'clone', label: 'Clone a repository…', icon: 'pull', run: () => (store.cloning = { open: true, busy: false }) },
  ])
  const branchChoices = $derived([...store.branches.filter((b) => !b.taken).map((b): Choice => ({
    key: `${b.remote}-${b.name}`, label: b.name, hint: b.remote ? 'remote' : undefined, icon: 'branch', current: b.current,
    run: () => { if (!b.current) void store.switchBranch(b) }, more: (at) => (more = { branch: b, ...at }),
  })),
    ...(store.canJoin ? [{ key: 'join', label: `Merge or rebase ${store.status!.branch}…`, icon: 'pulls', run: () => (store.combining = 'merge') } satisfies Choice] : [])])
  const branch = $derived(store.status?.branch || (store.status?.head ? (store.status.rebasing || `${store.status.bisect ? 'Testing' : 'Detached at'} ${store.status.head.slice(0, 7)}`) : '…'))
  const sync = $derived(store.sync)
  const face = $derived(store.syncing ? { ...sync, label: { fetch: 'Fetching', pull: 'Pulling', push: 'Pushing', publish: 'Publishing' }[sync.action], count: 0 } : sync)

  async function press() {
    if (sync.action === 'publish') return void (store.publishing = true)
    const fresh = sync.action === 'push' && !store.status?.upstream
    const name = store.status?.branch
    if (!(await store.runSync(sync.action)) || !fresh || !store.account || name === 'main' || name === 'master') return
    store.toast(`Published ${name}`, { label: 'New pull request', run: () => (pulls.creating = true) })
  }

  function create(name: string): Choice | null {
    const clean = name.replace(/\s+/g, '-')
    if (store.branches.some((b) => b.name === clean)) return null
    return { key: 'create', label: `Create branch “${clean}”`, icon: 'plus', run: () => void store.createBranch(clean) }
  }
</script>

<header class={{ controls: !isMac }}>
  <Menu icon="repo" title="Repository" label={store.repo?.name ?? ''}>
    {#snippet children(close)}<Picker choices={repoChoices} placeholder="Find a repository" onpick={close} />{/snippet}
  </Menu>
  <Menu icon="branch" title="Branch" label={branch}>
    {#snippet children(close)}<Picker choices={branchChoices} placeholder="Find or create a branch" extra={create} onpick={close} />
      {#if more}
        {#key more}<ContextMenu x={more.x} y={more.y} label={more.branch.name} onclose={() => (more = null)}
          items={work.branchMenu(more.branch).map((i) => ({ ...i, run: () => { close(); i.run() } }))} />{/key}
      {/if}
    {/snippet}
  </Menu>
  <div class="space"></div>
  <button class={['palette', 'muted', { short: keys.label('palette') }]} aria-label="Search commands" title="Search commands" onclick={() => store.togglePalette()}><span>Search commands</span>{#if keys.label('palette')}<kbd>{keys.label('palette')}</kbd>{/if}</button>
  <button class={['btn', 'sync', { primary: sync.enabled && sync.label !== 'Fetch', busy: store.syncing }]}
    disabled={!sync.enabled || store.syncing} onclick={press}>
    <Swap value={face} id={(f) => f.label} y={6}>
      {#snippet children(f)}
        <span class="face"><Icon name={f.action === 'publish' ? 'push' : f.action} />{f.label}{#if f.count}<b>{f.count}</b>{/if}</span>
      {/snippet}
    </Swap>
  </button>
</header>

<style>
  header { flex: none; height: 52px; padding: 0 12px; display: flex; align-items: center; gap: 4px; border-bottom: 1px solid var(--line); --wails-draggable: drag; }
  .controls { padding-right: 138px; }
  header > :global(:not(.space)) { --wails-draggable: no-drag; }
  /* Long names never take all the room: this much is always left to move the window by. */
  .space { flex: 1 0 64px; align-self: stretch; --wails-draggable: drag; }
  .palette { flex: none; margin-right: 8px; height: 32px; padding: 0 10px; display: flex; align-items: center; gap: 10px; border-radius: 7px; white-space: nowrap; transition: background var(--quick); }
  @media (max-width: 1040px) { .short span { display: none; } }
  .palette:hover { background: var(--raised); }
  kbd { font: 11px var(--sans); padding: 1px 6px; border-radius: 4px; border: 1px solid var(--line); }
  .sync { position: relative; flex: none; width: 152px; padding: 0; overflow: hidden; }
  .sync:disabled.busy { opacity: 1; }
  .sync :global(.swap) { width: 100%; }
  .face { height: 100%; display: flex; align-items: center; justify-content: center; gap: 7px; }
  .busy::after { content: ""; position: absolute; left: 0; bottom: 0; height: 2px; width: 40%; background: currentColor; animation: run 1.1s ease-in-out infinite alternate; }
  @keyframes run { to { transform: translateX(150%); } }
  :global([data-motion="reduced"]) .busy::after { width: 100%; opacity: 0.5; }
</style>
