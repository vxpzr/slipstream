<script lang="ts">
  import { flip } from 'svelte/animate'
  import AccountButton from './AccountButton.svelte'
  import UpdateButton from './UpdateButton.svelte'
  import Icon from './Icon.svelte'
  import { inbox } from './inbox.svelte'
  import { MOVE, appear, ms } from './motion'
  import { store, type View } from './store.svelte'
  import { isMac } from './WindowControls.svelte'

  const nav: { view: View; label: string }[] = [
    { view: 'inbox', label: 'Inbox' },
    { view: 'changes', label: 'Changes' },
    { view: 'history', label: 'History' },
    { view: 'pulls', label: 'Pull requests' },
  ]
  const at = $derived(nav.findIndex((n) => n.view === store.view))
  const changed = $derived(new Set(store.files().map((f) => f.path)).size)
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
      </button>
    {/each}
  </div>

  <h2>Repositories</h2>
  <div class="repos">
    {#each repos as r (r.path)}
      <button class={["item", "repo", { on: r.path === store.repo?.path }]} title={r.path} onclick={() => store.openRepo(r.path)}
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

<style>
  nav { width: 208px; flex: none; padding: 10px 8px; background: var(--panel); border-right: 1px solid var(--line); display: flex; flex-direction: column; min-height: 0; --wails-draggable: drag; }
  nav > * { --wails-draggable: no-drag; }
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
