<!-- Shown everywhere while a merge or rebase is waiting for the user. -->
<script lang="ts">
  import { slide } from 'svelte/transition'
  import Dialog from './Dialog.svelte'
  import HuntBar from './HuntBar.svelte'
  import { hunt } from './hunt.svelte'
  import { MOVE, ms } from './motion'
  import { store } from './store.svelte'

  const s = $derived(store.status)
  const left = $derived(s?.conflicted?.length ?? 0)
  const words: Record<string, string> = { merge: 'merge', rebase: 'rebase', 'cherry-pick': 'cherry-pick', revert: 'revert' }
  const what = $derived(!s?.operation ? '' : s.operation === 'merge' ? `Merging ${s.merging || 'another branch'} into ${s.branch || 'this branch'}`
    : s.operation === 'rebase' ? `Rebasing ${s.rebasing || 'this branch'}${s.steps > 1 ? `, commit ${s.step} of ${s.steps}` : ''}` : `A ${s.operation} is in progress`)
</script>

{#if s?.operation}
  <div class={['bar', { hunt: s.operation === 'bisect' }]} transition:slide={{ duration: ms(MOVE) }}>
    {#if s.operation === 'bisect'}<HuntBar />{:else}
    <div class="row" role="status">
      <span class="dot"></span>
      <strong class="truncate">{what}</strong>
      <span class="muted grow">{left ? `${left} ${left === 1 ? 'file has' : 'files have'} conflicts` : 'No conflicts left'}</span>
      {#if left && store.view !== 'changes'}<button class="btn" onclick={() => (store.view = 'changes')}>Show conflicts</button>{/if}
      <button class="btn" onclick={() => (store.stopping = true)}>Stop</button>
      <button class="btn primary" disabled={left > 0 || store.joining} onclick={() => store.carryOn()}>{s.operation === 'rebase' && s.step < s.steps ? 'Continue' : `Finish ${words[s.operation]}`}</button>
    </div>
    {/if}
  </div>
{/if}

{#if store.stopping && s?.bisect}
  <Dialog title="Stop looking?" onclose={() => (store.stopping = false)}>
    <p>Your files go back to {s.bisect.from}. Your answers so far are forgotten.</p>
    <div class="acts">
      <button class="btn" onclick={() => (store.stopping = false)}>Keep going</button>
      <button class="btn primary" onclick={() => hunt.finish()}>Stop looking</button>
    </div>
  </Dialog>
{:else if store.stopping && s?.operation}
  <Dialog title="Stop the {words[s.operation]}?" onclose={() => (store.stopping = false)}>
    <p>Your branch goes back to how it was before the {words[s.operation]}. Conflicts you've already resolved will be lost.</p>
    <div class="acts">
      <button class="btn" onclick={() => (store.stopping = false)}>Keep going</button>
      <button class="btn primary" onclick={() => store.abort()}>Stop the {words[s.operation]}</button>
    </div>
  </Dialog>
{/if}

<style>
  .bar { flex: none; border-bottom: 1px solid var(--line); background: color-mix(in srgb, var(--warn), var(--bg) 91%); }
  .hunt { background: var(--panel); border-bottom: 0; }
  .row { height: 48px; padding: 0 12px 0 16px; display: flex; align-items: center; gap: 10px; white-space: nowrap; }
  .dot { flex: none; width: 8px; height: 8px; border-radius: 50%; background: var(--warn); }
  strong { font-weight: 600; }
  .grow { flex: 1; }
  p { margin: 12px 0 20px; line-height: 1.5; color: var(--muted); }
  .acts { display: flex; justify-content: flex-end; gap: 8px; }
</style>
