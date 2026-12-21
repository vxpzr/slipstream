<script lang="ts">
  import { appear, grow } from './motion'
  import Picker, { type Choice } from './Picker.svelte'
  import { store } from './store.svelte'

  let { onclose }: { onclose: () => void } = $props()

  const choices = $derived.by<Choice[]>(() => {
    const go = (view: typeof store.view, label: string, key: string): Choice =>
      ({ key: `go-${view}`, label: `Go to ${label}`, hint: `Ctrl+${key}`, icon: view, run: () => (store.view = view) })
    return [
      go('inbox', 'Inbox', '1'), go('changes', 'Changes', '2'), go('history', 'History', '3'), go('pulls', 'Pull requests', '4'),
      ...(store.status?.hasRemote ? [
        { key: 'fetch', label: 'Fetch from remote', icon: 'fetch', run: () => void store.runSync('fetch') },
        { key: 'pull', label: 'Pull', icon: 'pull', run: () => void store.runSync('pull') },
        { key: 'push', label: 'Push', icon: 'push', run: () => void store.runSync('push') },
      ] satisfies Choice[] : []),
      { key: 'open', label: 'Open a repository…', hint: 'Ctrl+O', icon: 'folder', run: () => void store.pickRepo() },
      store.account
        ? { key: 'sign-out', label: 'Sign out of GitHub', hint: store.account.login, icon: 'user', run: () => void store.signOut() }
        : { key: 'sign-in', label: 'Sign in to GitHub', icon: 'user', run: () => (store.signingIn = true) },
      ...store.branches.filter((b) => !b.current).map((b): Choice =>
        ({ key: `b-${b.remote}-${b.name}`, label: `Switch to ${b.name}`, icon: 'branch', run: () => void store.switchBranch(b) })),
      ...store.recents.filter((r) => r.path !== store.repo?.path).map((r): Choice =>
        ({ key: `r-${r.path}`, label: `Open ${r.name}`, hint: r.path, icon: 'repo', run: () => void store.openRepo(r.path) })),
    ]
  })
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" transition:appear={{ duration: 140 }} onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div class="panel" role="dialog" aria-modal="true" aria-label="Commands" transition:grow>
    <Picker {choices} placeholder="Type a command, branch or repository" onpick={onclose} height={340} />
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; background: rgb(0 0 0 / 0.35); display: flex; justify-content: center; align-items: flex-start; padding-top: 14vh; }
  .panel { width: min(560px, 90vw); transform-origin: 50% 0; background: var(--raised); border: 1px solid var(--line); border-radius: 12px; box-shadow: var(--shadow); overflow: hidden; }
</style>
