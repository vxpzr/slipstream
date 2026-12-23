<script lang="ts">
  import { hunt } from './hunt.svelte'
  import { keys } from './keys.svelte'
  import { appear, grow } from './motion'
  import Picker, { type Choice } from './Picker.svelte'
  import { pulls } from './pulls.svelte'
  import { search } from './search.svelte'
  import { store } from './store.svelte'
  import { updates } from './updates.svelte'
  import { work } from './work.svelte'

  let panel: HTMLDivElement
  const onclose = () => store.togglePalette()

  const choices = $derived.by<Choice[]>(() => {
    const go = (view: Exclude<typeof store.view, 'changelog'>, label: string): Choice =>
      ({ key: `go-${view}`, label: `Go to ${label}`, hint: keys.label(view), icon: view, run: () => (store.view = view) })
    return [
      go('inbox', 'Inbox'), go('changes', 'Changes'), go('history', 'History'), go('pulls', 'Pull requests'), go('builds', 'Builds'), go('releases', 'Releases'), go('settings', 'Settings'),
      ...(store.status?.hasRemote ? [
        { key: 'fetch', label: 'Fetch from remote', hint: keys.label('fetch'), icon: 'fetch', run: () => void store.runSync('fetch') },
        { key: 'pull', label: 'Pull', hint: keys.label('pull'), icon: 'pull', run: () => void store.runSync('pull') },
        { key: 'push', label: 'Push', hint: keys.label('push'), icon: 'push', run: () => void store.runSync('push') },
      ] satisfies Choice[] : []),
      ...(store.status?.hasRemote && store.account ? [
        { key: 'fork', label: 'Fork this repository', icon: 'repo', run: () => void store.askFork() },
        { key: 'new-pull', label: 'New pull request', hint: keys.label('new-pull'), icon: 'pulls', run: () => (pulls.creating = true) },
      ] satisfies Choice[] : []),
      ...(store.files().length ? [
        { key: 'stash', label: 'Stash all changes', hint: keys.label('stash'), icon: 'stash', run: () => void store.saveStash() },
      ] satisfies Choice[] : []),
      { key: 'all-branches', label: store.allBranches ? 'Show only this branch in History' : 'Show all branches in History', icon: 'branch', run: () => { store.view = 'history'; store.tab = 'commits'; void store.setAllBranches(!store.allBranches) } },
      ...(store.status?.branch ? [{ key: 'rename', label: `Rename ${store.status.branch}…`, icon: 'edit', run: () => (work.asking = { kind: 'rename', branch: store.status!.branch }) } satisfies Choice] : []),
      { key: 'timeline', label: 'Undo something with the timeline', hint: keys.label('timeline'), icon: 'history', run: () => { store.view = 'history'; store.tab = 'timeline' } },
      { key: 'tidy', label: 'Tidy commits: reorder, combine or rename', hint: keys.label('tidy'), icon: 'grip', run: () => { store.view = 'history'; store.tab = 'tidy' } },
      ...(hunt.canStart ? [{ key: 'hunt', label: 'Find what broke it…', hint: keys.label('hunt'), icon: 'search', run: () => hunt.ask() } satisfies Choice] : []),
      { key: 'undo-discard', label: 'Bring back the last discarded changes', icon: 'undo', run: () => void store.undoDiscard() },
      ...(store.canJoin ? [
        { key: 'merge', label: `Merge a branch into ${store.status!.branch}`, hint: keys.label('join'), icon: 'pulls', run: () => (store.combining = 'merge') },
        { key: 'rebase', label: `Rebase ${store.status!.branch} onto another branch`, icon: 'pulls', run: () => (store.combining = 'rebase') },
      ] satisfies Choice[] : []),
      ...(store.status && !store.status.hasRemote ? [{ key: 'publish', label: 'Publish to GitHub…', icon: 'push', run: () => (store.publishing = true) } satisfies Choice] : []),
      ...(store.editor ? [{ key: 'editor', label: `Open in ${store.editor}`, hint: keys.label('editor'), icon: 'external', run: () => store.openIn(false) } satisfies Choice] : []),
      { key: 'changelog', label: 'Changelog', icon: 'history', run: () => updates.changelog() },
      { key: 'terminal', label: 'Open in a terminal', hint: keys.label('terminal'), icon: 'external', run: () => store.openIn(true) },
      { key: 'search', label: 'Search history', hint: keys.label('search'), icon: 'search', run: () => search.open() },
      { key: 'new', label: 'New repository…', hint: keys.label('new'), icon: 'plus', run: () => (store.creating = { folder: '' }) },
      { key: 'clone', label: 'Clone a repository…', hint: keys.label('clone'), icon: 'pull', run: () => (store.cloning = { open: true, busy: false }) },
      { key: 'open', label: 'Open a repository…', hint: keys.label('open'), icon: 'folder', run: () => void store.pickRepo() },
      store.account
        ? { key: 'sign-out', label: 'Sign out of GitHub', hint: store.account.login, icon: 'user', run: () => void store.signOut() }
        : { key: 'sign-in', label: 'Sign in to GitHub', icon: 'user', run: () => (store.signingIn = true) },
      ...store.branches.filter((b) => !b.current && !b.taken).map((b): Choice =>
        ({ key: `b-${b.remote}-${b.name}`, label: `Switch to ${b.name}`, icon: 'branch', run: () => void store.switchBranch(b) })),
      ...store.recents.filter((r) => r.path !== store.repo?.path).map((r): Choice =>
        ({ key: `r-${r.path}`, label: `Open ${r.name}`, hint: r.path, icon: 'repo', run: () => void store.openRepo(r.path) })),
    ]
  })
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" transition:appear={{ duration: 140 }} onclick={(e) => { if (!panel.contains(e.target as Node)) onclose() }}>
  <div class="strip"></div>
  <div class="panel" bind:this={panel} role="dialog" aria-modal="true" aria-label="Commands" transition:grow>
    <Picker {choices} placeholder="Type a command, branch or repository" onpick={onclose} height={340}
      extra={(text) => ({ key: 'look', label: `Search history for “${text}”`, icon: 'search', run: () => search.open(text) })} />
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; background: rgb(0 0 0 / 0.35); display: flex; justify-content: center; align-items: flex-start; padding-top: 14vh; }
  /* The top of the window still moves it while something is open over the app. */
  .strip { position: absolute; top: 0; left: 0; width: 100%; height: 52px; --wails-draggable: drag; }
  .panel { position: relative; width: min(560px, 90vw); transform-origin: 50% 0; background: var(--raised); border: 1px solid var(--line); border-radius: 12px; box-shadow: var(--shadow); overflow: hidden; }
</style>
