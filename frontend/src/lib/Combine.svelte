<!-- Merge or rebase: with a branch the user picks or, when both sides have new commits, with the remote. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Distance } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
  import Dialog from './Dialog.svelte'
  import Picker, { type Choice } from './Picker.svelte'
  import Tabs from './Tabs.svelte'
  import { store, type Branch } from './store.svelte'

  const pulling = untrack(() => store.combining === 'pull')
  const repo = untrack(() => store.repo!.path)
  const branch = untrack(() => store.status!.branch)
  const remote = untrack(() => store.status!.upstream)
  const ours = untrack(() => store.status!.ahead)
  const theirs = untrack(() => store.status!.behind)

  let how = $state<'merge' | 'rebase'>(untrack(() => (store.combining === 'rebase' ? 'rebase' : 'merge')))
  let picked = $state.raw<Branch | null>(null)
  let distance = $state.raw<Distance | null>(null)
  const { possible, others } = untrack(() => store.rewrite)
  const rewritten = possible && !others
  let asked = 0

  const commits = (n: number) => `${n.toLocaleString()} ${n === 1 ? 'commit' : 'commits'}`
  const choices = $derived(store.branches.filter((b) => !b.current).map((b): Choice => ({
    key: `${b.remote}-${b.name}`, label: b.name, hint: b.remote ? 'remote' : undefined, icon: 'branch',
    current: b.name === picked?.name && b.remote === picked.remote, run: () => void pick(b),
  })))

  async function pick(b: Branch) {
    picked = b
    distance = null
    const mine = ++asked
    const found = await api.Compare(repo, b.name, b.remote).catch((e) => { store.fail(e); return null })
    if (mine === asked) distance = found
  }

  const about = $derived.by(() => {
    if (!picked) return `Pick the branch to ${how === 'merge' ? `bring into ${branch}` : `move ${branch} on top of`}.`
    if (!distance) return 'Comparing the branches'
    if (!distance.theirs) return `${branch} already has everything in ${picked.name}.`
    if (!distance.ours) return `Brings ${commits(distance.theirs)} from ${picked.name}. ${branch} has none of its own, so it simply moves forward.`
    return how === 'merge' ? `Brings ${commits(distance.theirs)} from ${picked.name} into ${branch}, and adds one that joins them.`
      : `Puts your ${commits(distance.ours)} on top of ${picked.name}. They get new IDs, so avoid this if others work on ${branch}.`
  })

  const close = () => { if (!store.joining) store.combining = null }
</script>

{#snippet replace()}
  <button class="way" disabled={store.joining} onclick={() => store.replaceRemote()}><strong>Replace {remote}</strong>
    <span class="muted">{others ? `Removes ${commits(others)} by other people from the branch. Only do this if you meant to drop them.` : 'Your version takes over, and the old commits leave the branch.'}</span></button>
{/snippet}

{#if pulling}
  <Dialog title={rewritten ? `${branch} has been rewritten` : 'Both sides have new commits'} width={460} onclose={close}>
    <p class="muted">{branch} has {commits(ours)} that {remote} doesn't, and {remote} has {commits(theirs)} that {branch} doesn't.
      {#if rewritten}All of those were on your branch before, so you probably want to replace them.{/if}</p>
    <div class="ways">
      {#if rewritten}{@render replace()}{/if}
      <button class="way" disabled={store.joining} onclick={() => store.pullWith(false)}><strong>Merge</strong><span class="muted">Keeps every commit as it is and adds one that joins them.</span></button>
      <button class="way" disabled={store.joining} onclick={() => store.pullWith(true)}><strong>Rebase</strong><span class="muted">Puts your {commits(ours)} after theirs, so history stays in one line.</span></button>
      {#if possible && others}{@render replace()}{/if}
    </div>
  </Dialog>
{:else}
  <Dialog title={how === 'merge' ? `Merge into ${branch}` : `Rebase ${branch}`} width={460} onclose={close}>
    <div class="tabs"><Tabs label="How to combine" value={how} onchange={(h) => (how = h)} options={[{ key: 'merge', label: 'Merge' }, { key: 'rebase', label: 'Rebase' }]} /></div>
    <div class="list"><Picker {choices} placeholder="Find a branch" onpick={() => {}} height={204} /></div>
    <p class="muted about">{about}</p>
    <button class="btn primary wide" disabled={!picked || !distance?.theirs || store.joining} onclick={() => store.join(how, picked!)}>
      {store.joining ? 'Working' : how === 'merge' ? 'Merge' : 'Rebase'}</button>
  </Dialog>
{/if}

<style>
  p { margin: 10px 0 0; line-height: 1.5; overflow-wrap: anywhere; }
  .ways { margin-top: 16px; display: flex; flex-direction: column; gap: 8px; }
  .way { padding: 12px 14px; display: flex; flex-direction: column; gap: 3px; border: 1px solid var(--line); border-radius: 9px; text-align: left; transition: background var(--quick), border-color var(--quick); }
  .way:hover:not(:disabled) { background: var(--accent-soft); border-color: var(--accent); }
  .way:disabled { opacity: 0.5; }
  strong { font-weight: 600; }
  .tabs { margin-top: 16px; }
  .list { height: 262px; margin: 8px -8px 0; }
  /* Room for two lines, so picking a branch never moves the button. */
  .about { min-height: 42px; }
  .wide { width: 100%; margin-top: 14px; }
</style>
