<!-- One pull request: its conversation and checks, or the files it changes. -->
<script lang="ts">
  import { tick } from 'svelte'
  import { slide } from 'svelte/transition'
  import { PullService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Avatar from './Avatar.svelte'
  import Composer from './Composer.svelte'
  import DiffPane from './DiffPane.svelte'
  import LineThread from './LineThread.svelte'
  import FileRow from './FileRow.svelte'
  import Icon from './Icon.svelte'
  import MotionList from './MotionList.svelte'
  import Prose from './Prose.svelte'
  import Swap from './Swap.svelte'
  import Tabs from './Tabs.svelte'
  import { MOVE, appear, ms } from './motion'
  import { follow, opensHere } from './links'
  import type { Pulls } from './pulls.svelte'
  import { store } from './store.svelte'
  import { ago } from './time'

  let { pulls, number, repo = false }: { pulls: Pulls; number: number; /** Say which repository it is in. */ repo?: boolean } = $props()

  const detail = $derived(pulls.details[number])
  const pull = $derived(detail ?? pulls.known[number])
  const error = $derived(pulls.errors[number])
  const files = $derived(pulls.files[number])
  const fileItems = $derived((files?.files ?? []).map((file) => ({ key: file.path, height: 30, file })))
  const file = $derived(files?.files?.find((f) => f.path === pulls.file[number]))
  let showChecks = $state(false)
  let composer = $state<ReturnType<typeof Composer> | null>(null)

  const blocked: Record<string, string> = {
    blocked: "This can't merge yet. It still needs a review or a check that the repository requires.",
    behind: 'This branch has to be brought up to date with its base before it can merge.',
    conflicts: 'This branch has conflicts that need fixing before it can merge.',
    draft: 'This is a draft, so it can\'t merge yet.',
    checking: 'GitHub is checking whether this can merge.',
  }
  const live = $derived(pull?.state === 'open' || pull?.state === 'draft')
  const problem = $derived(live && detail ? (detail.state === 'draft' ? blocked.draft : (blocked[detail.merge.state] ?? '')) : '')

  async function review() {
    pulls.tab = 'conversation'
    await tick()
    composer?.focus()
  }

  const states: Record<string, string> = { open: 'Open', draft: 'Draft', merged: 'Merged', closed: 'Closed' }
  const kinds: Record<string, string> = {
    comment: 'commented', approved: 'approved these changes', changes: 'requested changes', reviewed: 'reviewed', dismissed: 'left a review that was dismissed',
  }
  const checkText = $derived.by(() => {
    const count = (state: string) => (detail?.checkRuns ?? []).filter((c) => c.state === state).length
    const parts = (['failed', 'running', 'passed', 'skipped'] as const).filter((s) => count(s)).map((s) => `${count(s)} ${s}`)
    return parts.length ? `Checks: ${parts.join(', ')}` : ''
  })

  const notes = $derived.by(() => {
    if (!file || !detail) return undefined
    const { path } = file
    const spot = pulls.spot
    return {
      open: spot?.path === path ? `${spot.side}:${spot.line}` : null,
      count: (key: string) => counts.get(`${path}|${key}`) ?? 0,
      toggle: (side: 'LEFT' | 'RIGHT', line: number) => {
        const same = spot?.path === path && spot.side === side && spot.line === line
        pulls.spot = same ? null : { path, side, line }
      },
      card,
    }
  })
  const counts = $derived.by(() => {
    const out = new Map<string, number>()
    for (const t of detail?.threads ?? []) {
      const key = `${t.path}|${t.side}:${t.line}`
      if (t.line) out.set(key, (out.get(key) ?? 0) + (t.comments?.length ?? 0))
    }
    return out
  })

  function showFile(path: string, line = 0) {
    if (!files?.files?.some((f) => f.path === path)) return
    pulls.selectFile(number, path)
    pulls.tab = 'files'
    const side = detail?.threads?.find((t) => t.path === path && t.line === line)?.side
    pulls.spot = line && side ? { path, line, side: side as 'LEFT' | 'RIGHT' } : null
  }
</script>

{#snippet card()}
  {#if pulls.spot}<LineThread {pulls} {number} spot={pulls.spot} onclose={() => (pulls.spot = null)} />{/if}
{/snippet}

{#snippet failed()}
  <div class="empty" role="alert">{error}<button class="btn again" onclick={() => pulls.select(number)}>Try again</button></div>
{/snippet}

{#if pull}
  <div class="view">
    <header>
      <div class="heading">
        <h1>{pull.title} <span class="muted">#{pull.number}</span></h1>
        {#if detail}
          <div class="actions">
            <button class="btn only" aria-label="Open on GitHub" title="Open on GitHub" onclick={() => store.browse(detail.url)}><Icon name="external" /></button>
            {#if live && (!pulls.visiting || pulls.local)}
              <button class="btn" in:appear title="Switch your files to this branch" disabled={pulls.switching} onclick={() => pulls.checkout(number)}><Icon name="branch" />{pulls.switching ? 'Switching' : 'Switch to branch'}</button>
            {/if}
            <button class="btn" onclick={review}>{live && !detail.mine ? 'Review' : 'Comment'}</button>
            {#if detail.state === 'draft' && (detail.mine || detail.merge.allowed)}
              <button class="btn primary" disabled={pulls.busy} onclick={() => pulls.markReady(number)}>Ready for review</button>
            {:else if live && detail.merge.allowed}
              <button class="btn primary" disabled={!!problem || pulls.busy} title={problem} onclick={() => (pulls.merging = number)}>Merge</button>
            {/if}
          </div>
        {/if}
      </div>
      <div class="facts muted">
        <span class="pill {pull.state}">{states[pull.state]}</span>
        {#if repo && pulls.slug}<span class="from">{pulls.slug.owner}/{pulls.slug.name}</span>{/if}
        <span class="truncate">
          {#if !detail}{pull.author.login}
          {:else if pull.state === 'merged'}<code>{detail.head}</code> by {pull.author.login} was merged into <code>{detail.base}</code>
          {:else}{pull.author.login} {pull.state === 'closed' ? 'wanted' : 'wants'} to merge <code>{detail.head}</code> into <code>{detail.base}</code>{/if}
        </span>
      </div>
      <div class="tabs">
        <Tabs label="Pull request" value={pulls.tab} onchange={(t) => (pulls.tab = t)}
          options={[{ key: 'conversation', label: 'Conversation' }, { key: 'files', label: 'Files', count: detail?.files }]} />
        {#if detail}<span class="sum"><span class="plus">+{detail.added.toLocaleString()}</span> <span class="minus">−{detail.deleted.toLocaleString()}</span></span>{/if}
      </div>
    </header>
    <div class="body">
      <Swap value={pulls.tab} id={(t) => t} duration={140}>
        {#snippet children(t)}
          {#if t === 'files'}
            {#if files}
              <div class="split">
                <div class="files">
                  {#if files.partial}<div class="partial muted">Only the first {fileItems.length.toLocaleString()} files are shown.</div>{/if}
                  <div class="rows">
                    <MotionList items={fileItems} label="Files in this pull request" selected={file?.path ?? null} onselect={(i) => pulls.selectFile(number, i.file.path)}>
                      {#snippet row({ file })}<div class="file"><FileRow {file} /></div>{/snippet}
                    </MotionList>
                  </div>
                </div>
                <div class="diff">
                  <DiffPane {notes} empty="This pull request changes no files" loaded={file?.diff ? { id: `${number}|${file.path}`, path: file.path, diff: file.diff } : null} />
                </div>
              </div>
            {:else if error}{@render failed()}
            {:else}<div class="empty waiting" role="status">Loading files</div>{/if}
          {:else if detail}
            <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
            <div class="scroll" role="region" aria-label="Conversation" tabindex="0">
              <div class="column">
                {#if problem && (detail.merge.allowed || detail.conflicts)}<div class="notice" transition:appear>{problem}</div>{/if}
                {#if checkText}
                  <div class="card">
                    <button class="checks" aria-expanded={showChecks} onclick={() => (showChecks = !showChecks)}>
                      <span class="mark {detail.checks}"></span>{checkText}
                      <span class={['turn', { up: showChecks }]}><Icon name="chevron" size={14} /></span>
                    </button>
                    {#if showChecks}
                      <div class="runs" transition:slide={{ duration: ms(MOVE) }}>
                        {#each detail.checkRuns ?? [] as c, i (i)}
                          <button class="run" disabled={!c.url} title={!c.url ? '' : opensHere(c.url) ? 'Show this build' : 'Open in your browser'} onclick={() => follow(c.url)}>
                            <span class="mark {c.state}"></span><span class="truncate">{c.name}</span><span class="muted outcome">{c.state}</span>
                          </button>
                        {/each}
                      </div>
                    {/if}
                  </div>
                {/if}
                <article class="card">
                  <div class="who"><Avatar login={detail.author.login} src={detail.author.avatar} /><strong>{detail.author.login}</strong><span class="muted">opened this {ago(String(detail.created))}</span></div>
                  {#if detail.body}<Prose html={detail.body} />{:else}<span class="muted">No description.</span>{/if}
                </article>
                {#if detail.partial}<div class="notice">Some older comments or checks aren't shown. Open it on GitHub to see everything.</div>{/if}
                {#each detail.events ?? [] as e, i (i)}
                  <article class="card" in:appear={{ duration: MOVE }}>
                    <div class="who"><Avatar login={e.author.login} src={e.author.avatar} /><strong>{e.author.login}</strong><span class={['muted', e.kind]}>{kinds[e.kind]}</span><span class="muted">{ago(String(e.time))}</span></div>
                    {#if e.body}<Prose html={e.body} />{/if}
                    {#each e.comments ?? [] as c, j (j)}
                      <div class="inline">
                        <button class="where truncate" title="Show this file" onclick={() => showFile(c.path, c.line)}>{c.path}{c.line ? `:${c.line}` : ''}</button>
                        <Prose html={c.body} />
                      </div>
                    {/each}
                  </article>
                {/each}
                <Composer {pulls} bind:this={composer} {number} canReview={live && !detail.mine} />
              </div>
            </div>
          {:else if error}{@render failed()}
          {:else}<div class="empty waiting" role="status">Loading conversation</div>{/if}
        {/snippet}
      </Swap>
    </div>
  </div>
{:else if error}{@render failed()}
{:else}<div class="empty waiting" role="status">Loading the pull request</div>{/if}

<style>
  .view { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; padding: 16px 20px 12px; border-bottom: 1px solid var(--line); }
  .heading { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 8px 16px; min-height: 32px; }
  .actions { flex: none; display: flex; gap: 8px; }
  .from { flex: none; color: var(--text); }
  .only { width: 32px; padding: 0; }
  h1 { flex: 1 1 240px; min-width: 0; margin: 0; font-size: 16px; line-height: 1.35; font-weight: 600; overflow-wrap: anywhere; user-select: text; }
  h1 .muted { font-weight: 400; }
  .facts { display: flex; align-items: center; gap: 10px; height: 24px; margin: 4px 0 12px; }
  code { font: 12px var(--mono); color: var(--text); user-select: text; }
  .pill { flex: none; padding: 1px 9px; border-radius: 10px; font-size: 12px; color: var(--muted); background: color-mix(in srgb, currentColor, transparent 86%); }
  .open { color: var(--add); }
  .closed { color: var(--del); }
  .merged { color: var(--accent); }
  .tabs { display: flex; align-items: center; gap: 14px; }
  .sum { font-variant-numeric: tabular-nums; }
  .plus { color: var(--add); }
  .minus { color: var(--del); }
  .body { flex: 1; min-height: 0; }
  .scroll { height: 100%; overflow: auto; outline: none; }
  .column { max-width: 860px; padding: 16px 20px 32px; display: flex; flex-direction: column; gap: 12px; }
  .card { padding: 14px 16px; border: 1px solid var(--line); border-radius: 10px; background: var(--panel); }
  .who { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
  .who:last-child { margin-bottom: 0; }
  .who strong { font-weight: 600; }
  .approved { color: var(--add); }
  .changes { color: var(--warn); }
  .notice { padding: 10px 14px; border-radius: 8px; color: var(--warn); background: color-mix(in srgb, var(--warn), transparent 88%); }
  .checks { width: 100%; display: flex; align-items: center; gap: 10px; text-align: left; }
  .turn { margin-left: auto; color: var(--muted); transition: transform var(--move) var(--ease); }
  .up { transform: rotate(180deg); }
  .mark { flex: none; width: 8px; height: 8px; border-radius: 50%; background: var(--muted); }
  .mark.passed { background: var(--add); }
  .mark.failed { background: var(--del); }
  .mark.running { background: var(--warn); }
  .runs { margin: 0 -8px -6px; }
  .run { width: 100%; height: 28px; padding: 0 8px; display: flex; align-items: center; gap: 10px; border-radius: 6px; text-align: left; transition: background var(--quick); }
  .run:first-child { margin-top: 10px; }
  .run:hover:not(:disabled) { background: var(--accent-soft); }
  .outcome { margin-left: auto; font-size: 12px; }
  .inline { margin-top: 10px; padding: 10px 12px; border-radius: 8px; background: var(--bg); }
  .where { display: block; max-width: 100%; margin-bottom: 6px; font: 12px var(--mono); color: var(--accent); }
  .split { height: 100%; display: flex; }
  .files { width: 250px; flex: none; display: flex; flex-direction: column; padding: 6px 0; border-right: 1px solid var(--line); }
  .partial { padding: 4px 14px 8px; }
  .rows { flex: 1; min-height: 0; }
  .file { height: 100%; padding: 0 14px; display: flex; align-items: center; gap: 8px; }
  .diff { flex: 1; min-width: 0; }
  .again { margin-top: 14px; }
  .waiting { animation: late 200ms 300ms both; }
  @keyframes late { from { opacity: 0; } }
</style>
