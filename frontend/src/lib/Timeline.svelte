<!-- Everything that happened to the repository, each with a way back to before it. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import MotionList from './MotionList.svelte'
  import Swap from './Swap.svelte'
  import { store, type Commit, type Return, type Step } from './store.svelte'
  import { ago } from './time'

  const icons: Record<string, IconName> = {
    commit: 'check', uncommit: 'undo', tidy: 'grip', revert: 'undo', copy: 'copy', 'cherry-pick': 'copy', merge: 'pulls', rebase: 'pulls', pull: 'pull', switch: 'branch', branch: 'branch', back: 'history', discard: 'undo', stash: 'stash',
  }

  let picked = $state<string | null>(null)
  let plan = $state.raw<{ step: Step; back: Return | null } | null>(null)

  // Anything that moves a branch or changes a file also changes the status.
  $effect(() => {
    void store.status
    void store.stashes
    untrack(() => void store.loadSteps())
  })

  const items = $derived(store.steps.list.map((step, i) => ({ key: step.id, height: 54, step, i, alone: !!step.discard || !!step.stash })))
  const at = $derived(store.steps.list.findIndex((s) => s.id === picked))
  const single = $derived(!!plan?.step.discard || !!plan?.step.stash)

  $effect(() => {
    const { list, repo } = store.steps
    if (repo !== store.repo?.path) return
    const step = list.find((s) => s.id === picked) ?? list[0]
    picked = step?.id ?? null
    if (!step) return void (plan = null)
    const alone = step.discard || step.stash
    void (alone ? Promise.resolve(null) : store.before(step)).then((back) => {
      if (picked === step.id && (alone || back)) plan = { step, back }
    })
  })

  const already = (b: Return) => b.to.hash === store.status?.head && b.to.branch === store.status?.branch && !b.branches?.length

  async function goBack(step: Step) {
    const top = store.steps.list[0]?.id
    await store.goBack(step)
    const now = store.steps.list[0]?.id
    if (now !== top && picked === step.id) picked = now ?? null // the step that undoes this one
  }

  const count = (n: number, word: string) => `${n === 100 ? '100 or more' : n} ${word}${n === 1 ? '' : 's'}`
  const what = (s: Step) => {
    if (s.discard || s.stash) return s.usable ? 'You can still bring this back. It goes on its own, without undoing anything else.' : "This is already back, or it is no longer kept."
    return ''
  }
</script>

{#snippet commits(title: string, list: Commit[])}
  <h2>{title}</h2>
  <ul>
    {#each list as c (c.hash)}<li><span class="hash">{c.hash.slice(0, 7)}</span><span class="truncate">{c.subject}</span></li>{/each}
  </ul>
{/snippet}

{#if store.steps.repo !== store.repo?.path}
  <div></div>
{:else if !items.length}
  <div class="empty"><strong>Nothing to undo yet</strong>Slipstream remembers what you do from now on, for 30 days.</div>
{:else}
  <div class="view">
    <section class="side">
      <MotionList {items} selected={picked} label="Timeline" onselect={(i) => (picked = i.step.id)}>
        {#snippet row({ step, i, alone })}
          <div class={['step', { undone: i < at && !alone && !single }]}>
            <span class="icon"><Icon name={icons[step.kind] ?? 'changes'} /></span>
            <div class="text">
              <div class="truncate title">{step.title}</div>
              <div class="muted truncate">{ago(step.time)}{step.outside ? ', outside Slipstream' : step.by ? `, by ${step.by}` : ''}</div>
            </div>
          </div>
        {/snippet}
      </MotionList>
    </section>
    <section class="detail">
      <Swap value={plan} id={(p) => p?.step.id ?? ''} duration={140}>
        {#snippet children(p)}
          {#if p}
            {const step = $derived(p.step)}
            {const back = $derived(p.back)}
            <div class="scroll"><div class="column">
              <h1>{step.title}</h1>
              <div class="muted">{new Date(step.time * 1000).toLocaleString()}{step.outside ? ', with another program' : step.by ? `, by ${step.by}` : ''}</div>
              {#if back?.problem}
                <p>You can't go back to before this. {back.problem}</p>
              {:else if back && already(back)}
                <p>Everything is already as it was before this.</p>
              {:else if back}
                {const leaves = $derived(back.leaves ?? [])}
                {const returns = $derived(back.returns ?? [])}
                <div class="acts"><button class="btn primary" disabled={store.goingBack} onclick={() => goBack(step)}><Icon name="undo" />Go back to before this</button></div>
                <p>
                  {#if at > 0}This also undoes the newer steps above it.{/if}
                  {#if back.to.branch !== store.status?.branch}{back.to.branch ? `You will be on ${back.to.branch}.` : 'You will be on a single commit, with no branch.'}{/if}
                  {#if back.soft && leaves.length}Your files stay as they are, and what you committed is ready to commit again.
                  {:else}Your files go back to how they were committed then. Changes you haven't committed are kept.{/if}
                  You can undo this too.
                </p>
                {#if back.pushed}
                  <p class="note">{back.pushed === leaves.length && leaves.length === 1 ? 'That commit is' : `${count(back.pushed, 'commit')} of these ${back.pushed === 1 ? 'is' : 'are'}`} already on the remote. Going back only changes this computer, and pulling brings {back.pushed === 1 ? 'it' : 'them'} back.</p>
                {/if}
                {#if back.branches?.length}
                  <h2>Other branches</h2>
                  <ul>{#each back.branches as b (b.branch)}<li><span class="truncate">{b.branch}</span><span class="muted">{b.from ? 'moves back' : 'comes back'}</span></li>{/each}</ul>
                {/if}
                {#if leaves.length}{@render commits(`${count(leaves.length, 'commit')} will be undone`, leaves)}{/if}
                {#if returns.length}{@render commits(`${count(returns.length, 'commit')} will come back`, returns)}{/if}
              {:else}
                {#if step.usable}<div class="acts"><button class="btn primary" disabled={store.goingBack} onclick={() => store.bringBack(step)}><Icon name="undo" />Bring it back</button></div>{/if}
                <p>{what(step)}</p>
              {/if}
            </div></div>
          {/if}
        {/snippet}
      </Swap>
    </section>
  </div>
{/if}

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; padding: 46px 0 6px; /* below the tabs */ border-right: 1px solid var(--line); }
  .step { height: 100%; padding: 0 16px; display: flex; align-items: center; gap: 12px; transition: opacity var(--move); }
  .undone { opacity: 0.45; }
  .undone .title { text-decoration: line-through; text-decoration-color: var(--muted); }
  .icon { color: var(--muted); }
  .text { flex: 1; min-width: 0; }
  .title { font-weight: 500; }
  .detail { flex: 1; min-width: 0; }
  .scroll { height: 100%; overflow: auto; }
  .column { max-width: 620px; padding: 24px 28px; user-select: text; }
  h1 { margin: 0 0 4px; font-size: 16px; line-height: 1.35; font-weight: 600; overflow-wrap: anywhere; }
  h2 { margin: 22px 0 6px; font-size: 12px; font-weight: 500; color: var(--muted); }
  p { margin: 14px 0 0; line-height: 1.55; }
  .note { padding: 10px 12px; border-radius: 8px; background: var(--accent-soft); }
  .acts { margin-top: 18px; }
  .acts .btn { display: inline-flex; align-items: center; gap: 8px; }
  ul { margin: 0; padding: 0; list-style: none; }
  li { height: 30px; display: flex; align-items: center; gap: 12px; border-bottom: 1px solid var(--line); }
  li .truncate { flex: 1; min-width: 0; }
  .hash { font-family: var(--mono); font-size: 12px; color: var(--muted); }
</style>
