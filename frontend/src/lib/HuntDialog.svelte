<!-- Starts looking for the commit that broke something: when did it last work? -->
<script lang="ts">
  import { untrack } from 'svelte'
  import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { BisectPlan } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
  import Dialog from './Dialog.svelte'
  import Picker, { type Choice } from './Picker.svelte'
  import Swap from './Swap.svelte'
  import { count, hunt, tests } from './hunt.svelte'
  import { store, type Commit } from './store.svelte'
  import { ago } from './time'

  let { good }: { good: Commit | null } = $props()
  const given = untrack(() => good)
  let picked = $state.raw<Commit | null>(given)
  let commits = $state.raw<Commit[]>([])
  let plan = $state.raw<BisectPlan | null>(null)
  let problem = $state('')

  if (!given) void api.Log(store.repo!.path, false, 1, 400).then((c) => (commits = c ?? []), (e) => store.fail(e))

  $effect(() => {
    const c = picked
    plan = null
    problem = ''
    if (!c) return
    let current = true
    api.PlanBisect(store.repo!.path, c.hash).then((p) => { if (current) plan = p }, (e) => { if (current) problem = e instanceof Error ? e.message : String(e) })
    return () => (current = false)
  })

  const tags = (c: Commit) => (c.refs ?? []).filter((r) => r.startsWith('tag: ')).map((r) => r.slice(5)).join(', ')
  const choices = $derived(commits.map((c): Choice => ({
    key: c.hash, label: tags(c) ? `${tags(c)}: ${c.subject}` : c.subject, hint: ago(c.time), icon: tags(c) ? 'tag' : 'history', run: () => (picked = c),
  })))
  const close = () => { if (!hunt.busy) hunt.asking = null }

  async function start() {
    if (picked && plan) problem = await hunt.start(picked, plan.changed > 0)
  }
</script>

<Dialog title="Find what broke it" width={500} onclose={close}>
  <div class={['room', { short: picked }]}>
  <Swap value={picked} id={(p) => p?.hash ?? ''} duration={160}>
    {#snippet children(c)}
      {#if !c}
        <p>Choose a commit from when it still worked. It doesn’t have to be the last one, and an older one only takes a test or two more.</p>
        <div class="list"><Picker {choices} placeholder="Find a commit or a tag" onpick={() => {}} height={250} /></div>
      {:else}
        <p>It still worked at <strong>“{c.subject}”</strong>, {ago(c.time)}, and it’s broken now.</p>
        {#if plan}
          {#if plan.commits === 1}
            <p>There is only one commit since then, so there is nothing to test.</p>
          {:else}
            <p><strong>{count(plan.commits, 'commit')}</strong> since then, which takes about <strong>{count(tests(plan.commits), 'test')}</strong>.</p>
            <ol>
              <li>Slipstream puts your files back to a commit half way.</li>
              <li>You run your project and say whether it works there.</li>
              <li>That rules out half of what is left, until one commit remains.</li>
            </ol>
          {/if}
          <p class="muted">{plan.changed ? `You have changes to ${count(plan.changed, 'file')}. They go in a stash first, and you can bring them back at the end.` : `Your branch doesn’t change, and you go back to ${store.status?.branch} at the end.`}</p>
        {/if}
        <p class="warn" role="alert">{problem}</p>
        <div class="acts">
          <button class="btn" disabled={hunt.busy} onclick={() => (given ? close() : (picked = null))}>{given ? 'Cancel' : 'Back'}</button>
          <button class="btn primary" disabled={!plan || hunt.busy} onclick={start}>{hunt.busy ? 'Starting' : plan?.changed ? 'Stash and start' : 'Start'}</button>
        </div>
      {/if}
    {/snippet}
  </Swap>
  </div>
</Dialog>

<style>
  .room { height: 372px; transition: height var(--move) var(--ease); }
  .short { height: 296px; }
  p { margin: 12px 0 0; line-height: 1.55; overflow-wrap: anywhere; }
  strong { font-weight: 600; }
  .list { height: 300px; margin: 12px -8px 0; }
  ol { margin: 12px 0 0; padding-left: 20px; line-height: 1.7; color: var(--muted); }
  .warn { color: var(--warn); }
  .acts { position: absolute; right: 0; bottom: 0; display: flex; gap: 8px; }
</style>
