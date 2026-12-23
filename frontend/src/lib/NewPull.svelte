<!-- Opens a pull request from the current branch, pushing it first if needed. -->
<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { PullService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { PullStart } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Slug } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
  import Dialog from './Dialog.svelte'
  import Swap from './Swap.svelte'
  import { keys } from './keys.svelte'
  import { pulls } from './pulls.svelte'
  import { store, type Commit } from './store.svelte'

  type Step = { name: 'loading' } | { name: 'stuck'; reason: string; open?: number } | { name: 'form' }

  const repo = untrack(() => store.repo!.path)
  let step = $state.raw<Step>({ name: 'loading' })
  let start = $state.raw<PullStart | null>(null)
  let slug: Slug | null = null
  let base = $state('')
  let commits = $state.raw<Commit[] | null>(null)
  let title = $state('')
  let body = $state('')
  let draft = $state(false)
  let sending = $state(false)
  let problem = $state('')
  let alive = true
  let asked = 0

  const source = $derived(start?.source ?? null)
  const key = $derived(source ? `${repo}|${source.branch}` : '')
  const unsaved = $derived(new Set(store.files().map((f) => f.path)).size)
  const mustPush = $derived(!store.status?.upstream || store.status.ahead > 0)
  const ready = $derived(!sending && title.trim() !== '' && !!commits?.length)
  const count = $derived(commits === null ? 'Counting commits' : commits.length === 0 ? `Nothing here that isn't already in ${base}`
    : `${commits.length >= 250 ? '250 or more' : commits.length} ${commits.length === 1 ? 'commit' : 'commits'}`)

  onMount(() => {
    void load()
    return () => (alive = false)
  })

  const said = (e: unknown) => (e instanceof Error ? e.message : String(e))

  async function load() {
    step = { name: 'loading' }
    try {
      slug = await api.Slug(repo)
      if (!alive) return
      if (!slug) return void (step = { name: 'stuck', reason: "This repository isn't on GitHub." })
      start = await api.Start(repo, slug)
      if (!alive || !start?.source) return
      const { source: from, open } = start
      if (open) return void (step = { name: 'stuck', reason: `${from.branch} already has a pull request, #${open}.`, open })
      const same = from.head.owner.toLowerCase() === slug.owner.toLowerCase()
      const bases = (from.bases ?? []).filter((b) => !same || b !== from.headBranch)
      if (same && from.headBranch === start.default) {
        return void (step = { name: 'stuck', reason: `You're on ${start.default}, the main branch. Create a branch for your changes first.` })
      }
      if (!bases.length) return void (step = { name: 'stuck', reason: 'There is no other branch to merge into. Fetch, then try again.' })
      base = bases.includes(start.default) ? start.default : bases[0]
      await compare()
      if (!alive) return
      const kept = pulls.unsent[`${repo}|${from.branch}`]
      const only = commits?.length === 1 ? commits[0] : null
      const words = from.branch.slice(from.branch.lastIndexOf('/') + 1).replace(/[-_]+/g, ' ').trim()
      title = kept?.title ?? only?.subject ?? words.charAt(0).toUpperCase() + words.slice(1)
      body = kept?.body ?? (from.template || only?.body || '')
      draft = kept?.draft ?? false
      step = { name: 'form' }
    } catch (e) {
      if (alive) step = { name: 'stuck', reason: said(e) }
    }
  }

  async function compare() {
    const mine = ++asked
    commits = null
    problem = ''
    try {
      const found = (await api.CommitsSince(repo, start!.source!.remote, base)) ?? []
      if (mine === asked) commits = found
    } catch (e) {
      if (mine === asked) problem = said(e)
    }
  }

  /** Closing keeps the words for next time. */
  function keep() {
    if (key && step.name === 'form') pulls.unsent = { ...pulls.unsent, [key]: { title, body, draft } }
  }

  function close() {
    if (sending) return
    keep()
    pulls.creating = false
  }

  async function create() {
    if (!ready || !slug || !source) return
    keep()
    sending = true
    problem = ''
    try {
      if (store.status?.branch !== source.branch) throw new Error(`You're no longer on ${source.branch}. Close this and start again.`)
      if (mustPush && !(await store.runSync('push'))) return
      const number = await api.Create(slug, { title, body, draft, base, head: `${source.head.owner}:${source.headBranch}` })
      const { [key]: _, ...rest } = pulls.unsent
      pulls.unsent = rest
      pulls.creating = false
      store.toast(`Opened #${number}`)
      pulls.goTo(number)
    } catch (e) {
      problem = said(e)
    } finally {
      sending = false
    }
  }
</script>

<Dialog title="New pull request" width={600} onclose={close}>
  <div class="steps">
    <Swap value={step} id={(s) => s.name}>
      {#snippet children(s)}
        {#if s.name === 'form' && source}
          <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
          <form onsubmit={(e) => { e.preventDefault(); void create() }}
            onkeydown={(e) => { if (keys.matches(e, 'submit')) { e.preventDefault(); void create() } }}>
            <div class="route">
              <code class="truncate">{source.branch}</code><span class="muted">into</span>
              <select class="field" aria-label="Merge into" bind:value={base} disabled={sending} onchange={compare}>
                {#each (source.bases ?? []).filter((b) => b !== source.headBranch || source.head.owner !== slug?.owner) as b}<option>{b}</option>{/each}
              </select>
              <span class="muted count">{count}</span>
            </div>
            <input class="field" placeholder="Title" aria-label="Title" bind:value={title} readonly={sending} />
            <textarea class="field" placeholder="Describe the change (optional). Markdown works here." aria-label="Description" bind:value={body} readonly={sending}></textarea>
            <p class={{ warn: problem }} role={problem ? 'alert' : undefined}>
              {#if problem}{problem}
              {:else if unsaved}{unsaved} uncommitted {unsaved === 1 ? "file isn't" : "files aren't"} included.{/if}
            </p>
            <div class="foot">
              <label><input type="checkbox" bind:checked={draft} disabled={sending} />Open as a draft</label>
              <button class="btn primary" disabled={!ready} title={keys.label('submit')}>
                {sending ? (store.syncing ? 'Pushing' : 'Opening') : mustPush ? 'Push and open' : 'Open pull request'}
              </button>
            </div>
          </form>
        {:else if s.name === 'stuck'}
          <div class="empty" role="alert">{s.reason}
            {#if s.open}<button class="btn again" onclick={() => { pulls.creating = false; pulls.goTo(s.open!) }}>Show it</button>
            {:else}<button class="btn again" onclick={load}>Try again</button>{/if}
          </div>
        {:else}
          <div class="empty waiting" role="status">Looking at your branch</div>
        {/if}
      {/snippet}
    </Swap>
  </div>
</Dialog>

<style>
  .steps { height: 390px; margin: 16px -4px 0; }
  form { height: 100%; padding: 0 4px; display: flex; flex-direction: column; gap: 10px; }
  .route { display: flex; align-items: center; gap: 10px; height: 34px; }
  code { max-width: 180px; font: 12px var(--mono); }
  select { width: auto; max-width: 190px; }
  .count { margin-left: auto; text-align: right; font-size: 12px; }
  textarea { flex: 1; min-height: 0; resize: none; line-height: 1.55; }
  p { margin: 0; min-height: 19px; color: var(--muted); overflow-wrap: anywhere; }
  .warn { color: var(--warn); }
  .foot { display: flex; align-items: center; justify-content: space-between; }
  .foot .btn { min-width: 160px; }
  label { display: flex; align-items: center; gap: 8px; cursor: pointer; }
  input[type='checkbox'] { width: 15px; height: 15px; margin: 0; accent-color: var(--accent); }
  .again { margin-top: 14px; }
  .waiting { animation: late 200ms 300ms both; }
  @keyframes late { from { opacity: 0; } }
</style>
