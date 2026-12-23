<script lang="ts">
  import { untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Hit } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
  import ContextMenu from '../lib/ContextMenu.svelte'
  import DiffPane from '../lib/DiffPane.svelte'
  import Graph from '../lib/Graph.svelte'
  import FileRow from '../lib/FileRow.svelte'
  import Icon from '../lib/Icon.svelte'
  import MotionList from '../lib/MotionList.svelte'
  import Swap from '../lib/Swap.svelte'
  import Tabs from '../lib/Tabs.svelte'
  import TidyView from '../lib/TidyView.svelte'
  import Timeline from '../lib/Timeline.svelte'
  import { hunt } from '../lib/hunt.svelte'
  import { layout, type Spot } from '../lib/graph'
  import { place } from '../lib/menu'
  import { MOVE, appear, ms } from '../lib/motion'
  import { search } from '../lib/search.svelte'
  import { work } from '../lib/work.svelte'
  import { store, type Commit } from '../lib/store.svelte'
  import { ago } from '../lib/time'

  // While looking for what broke it, HEAD is somewhere in the middle of the branch.
  const tip = $derived(hunt.now ? store.commits.find((c) => c.refs?.some((r) => refName(r) === hunt.now!.from))?.hash : store.status?.head)
  const spots = $derived(layout(store.commits, tip ?? ''))
  type Line = { key: string; height: number; commit: Commit; spot: Spot | null }
  const items = $derived<Line[]>(store.commits.map((commit, i) => ({ key: commit.hash, height: 54, commit, spot: spots[i] })))
  const files = $derived(store.commitFiles?.files.map((file) => ({ key: `${store.commitFiles!.hash}:${file.path}`, height: 30, file })) ?? [])

  $effect(() => {
    if (!store.commit && store.commits[0]) void store.selectCommit(store.commits[0])
  })

  const hits = $derived<Line[]>(search.hits.map((commit) => ({ key: commit.hash, height: 54, commit, spot: null })))
  const reasons: Record<string, string> = { file: 'file name', id: 'commit ID' }
  const summary = $derived(search.busy ? 'Looking' : search.problem || (!search.active ? '' : search.hits.length ? `${search.hits.length}${search.partial ? '+' : ''} ${search.hits.length === 1 ? 'commit' : 'commits'} on any branch` : 'No commits match'))
  let field = $state<HTMLInputElement | null>(null)
  let list = $state<ReturnType<typeof MotionList> | null>(null)
  let seen = 0
  $effect(() => {
    if (!search.asked || search.asked === seen || !field) return
    seen = search.asked
    field.focus()
    field.select()
  })

  const focus = $derived(hunt.now?.found?.hash ?? hunt.now?.testing?.hash)
  $effect(() => {
    const [to, on] = [focus, list]
    if (to && on && !search.active) requestAnimationFrame(() => { if (on === list) on.show(to) })
  })

  function onSearchKey(e: KeyboardEvent) {
    if (e.key === 'ArrowDown') list?.move(1)
    else if (e.key === 'ArrowUp') list?.move(-1)
    else if (e.key === 'Escape' && search.text) {
      search.clear()
      e.stopPropagation()
    } else return
    e.preventDefault()
  }

  // The notes take the room they need. Long ones stop at a preview until opened.
  const PREVIEW = 210
  let notes = $state(0)
  let room = $state(0)
  let expanded = $state(false)
  let scroller = $state<HTMLDivElement | null>(null)
  const long = $derived(notes > PREVIEW)
  const aboutHeight = $derived(Math.min(notes, expanded ? room * 0.6 : PREVIEW))

  $effect(() => {
    void store.commit?.hash
    untrack(() => (expanded = false))
  })

  function toggleNotes() {
    expanded = !expanded
    if (!expanded) scroller?.scrollTo({ top: 0 })
  }

  let menu = $state.raw<{ commit?: Commit; path?: string; x: number; y: number } | null>(null)
  let page = $state('')
  $effect(() => {
    const repo = store.repo
    page = ''
    if (repo) void api.WebPage(repo.path).then((p) => { if (repo === store.repo) page = p }, () => {})
  })

  const refName = (ref: string) => ref.replace(/^HEAD -> /, '').replace(/^tag: /, '')
</script>

<div class="page">
<div class={['tabs', { wide: store.tab !== 'commits' }]}>
  <Tabs label="History" value={store.tab} onchange={(key) => (store.tab = key)}
    options={[{ key: 'commits', label: 'Commits' }, { key: 'timeline', label: 'Timeline' }, { key: 'tidy', label: 'Tidy' }]} />
  {#if store.tab === 'commits'}
    <button class={['every', { on: store.allBranches }]} aria-pressed={store.allBranches} aria-label="Show all branches" transition:appear
      title={store.allBranches ? 'Show only this branch' : 'Show all branches'} onclick={() => store.setAllBranches(!store.allBranches)}><Icon name="branch" /></button>
  {/if}
</div>
<div class="body">
<Swap value={store.tab} id={String}>
{#snippet children(tab)}
{#if tab === 'timeline'}
  <Timeline />
{:else if tab === 'tidy'}
  <TidyView />
{:else if items.length === 0 && !search.text}
  <div class="empty"><strong>No commits yet</strong>Your first commit will show up here.</div>
{:else}
  <div class="view">
    <section class="side">
      <div class="look">
        <Icon name="search" size={14} />
        <input class="field" bind:this={field} value={search.text} oninput={(e) => search.look(e.currentTarget.value)} onkeydown={onSearchKey}
          placeholder="Search history" aria-label="Search history" spellcheck="false" autocomplete="off" />
        {#if search.text}<button aria-label="Clear the search" title="Clear" transition:appear onclick={() => { search.clear(); field?.focus() }}><Icon name="close" size={13} /></button>{/if}
      </div>
      {#if search.text}
        <div class="how" transition:slide={{ duration: ms(MOVE) }}>
          <Tabs label="Where to look" value={search.code ? 'code' : 'about'} onchange={(k) => search.look(search.text, k === 'code')}
            options={[{ key: 'about', label: 'Commits' }, { key: 'code', label: 'Changed lines' }]} />
          <div class="muted truncate said" role="status">{summary}</div>
        </div>
      {/if}
      <div class="list">
      <Swap value={{ all: store.allBranches, items: search.active ? hits : items, found: search.active }} id={(v) => (v.found ? 'found' : String(v.all))} duration={160}>
      {#snippet children(v)}
      <MotionList bind:this={list} items={v.items} selected={store.commit?.hash ?? null} label={v.found ? 'Commits that match' : 'Commits'} anchored={!v.found}
        onselect={(i) => (v.found ? search.pick(i.commit as Hit) : store.selectCommit(i.commit))} onend={() => { if (!v.found) void store.loadMoreCommits() }}>
        {#snippet row({ commit, spot })}
          {const mark = $derived(hunt.mark(commit.hash))}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class={['commit', { out: !mark && hunt.ruledOut.has(commit.hash) }]} oncontextmenu={(e) => { menu = { commit, ...place(e) }; void store.selectCommit(commit) }}>
            {#if spot}<Graph {spot} height={54} />{/if}
            <div class="text">
            <div class="line">
              <span class="truncate subject">{commit.subject}</span>
              {#if mark}<span class={['mark', mark.kind]} transition:appear>{mark.text}</span>{/if}
              {#each (commit.refs ?? []).filter((r) => r !== 'HEAD' && !r.endsWith('/HEAD')).slice(0, 2) as ref}<span class="ref truncate g{(spot?.color ?? 0) % 7}" title={refName(ref)}>{refName(ref)}</span>{/each}
            </div>
            <div class="muted truncate">{commit.author}, {ago(commit.time)}{'why' in commit && reasons[String(commit.why)] ? ` · matches a ${reasons[String(commit.why)]}` : ''}</div>
            </div>
          </div>
        {/snippet}
      </MotionList>
      {/snippet}
      </Swap>
      </div>
    </section>
    <section class="detail" bind:clientHeight={room}>
      <div class={['about', { cut: long && !expanded }]} style:height="{aboutHeight}px">
        <Swap value={store.commit} id={(c) => c?.hash ?? 'none'} duration={140}>
          {#snippet children(c)}
            {#if c}
              <div class="info" bind:this={scroller}>
                <div class="notes" bind:clientHeight={notes}>
                  <h1>{c.subject}</h1>
                  <div class="muted">{c.author} committed <span class="hash">{c.hash.slice(0, 7)}</span> on {new Date(c.time * 1000).toLocaleString()}</div>
                  {#if c.body}<p>{c.body}</p>{/if}
                </div>
              </div>
            {/if}
          {/snippet}
        </Swap>
        {#if store.commit}
          <button class="dots" aria-label="More to do with this commit" title="More" onclick={(e) => (menu = { commit: store.commit!, ...place(e) })}><Icon name="more" /></button>
        {/if}
        {#if long}
          <button class="more" aria-expanded={expanded} transition:appear onclick={toggleNotes}>
            {expanded ? 'Show less' : 'Show all notes'}<span class={['turn', { up: expanded }]}><Icon name="chevron" size={14} /></span>
          </button>
        {/if}
      </div>
      <div class="split">
        <div class="files">
          <MotionList items={files} label="Files in this commit" onselect={(i) => store.selectCommitFile(i.file)}
            selected={store.commitFile && store.commitFiles ? `${store.commitFiles.hash}:${store.commitFile.path}` : null}>
            {#snippet row({ file })}
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <div class="file" oncontextmenu={(e) => { menu = { path: file.path, ...place(e) }; void store.selectCommitFile(file) }}><FileRow {file} /></div>
            {/snippet}
          </MotionList>
        </div>
        <div class="diff"><DiffPane loaded={store.commitDiff} history={store.commitFile?.kind === 'deleted' ? undefined : store.commit?.hash} find={search.active && search.shown.code ? search.shown.text : ''} empty="This commit changes no files" /></div>
      </div>
    </section>
  </div>
{/if}
{/snippet}
</Swap>
</div>
</div>
{#if menu}
  {#key menu}<ContextMenu x={menu.x} y={menu.y} label={menu.commit?.subject ?? menu.path!} items={menu.commit ? work.commitMenu(menu.commit, page) : work.placeMenu(menu.path!)} onclose={() => (menu = null)} />{/key}
{/if}

<style>
  .page { position: relative; height: 100%; }
  .tabs { position: absolute; z-index: 1; top: 10px; left: 12px; width: 268px; transition: width var(--move) var(--ease); }
  .wide { width: 305px; }
  .every { position: absolute; top: 0; left: 275px; width: 30px; height: 30px; display: grid; place-items: center; border-radius: 8px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .every:hover { color: var(--text); background: color-mix(in srgb, var(--text), transparent 94%); }
  .every.on { color: var(--accent); background: var(--accent-soft); }
  .body { height: 100%; }
  .view { height: 100%; display: flex; }
  .look { position: relative; flex: none; margin: 4px 12px 8px; }
  .look > :global(svg) { position: absolute; top: 9px; left: 10px; color: var(--muted); pointer-events: none; }
  .look .field { height: 32px; padding: 0 32px 0 32px; }
  .look button { position: absolute; top: 3px; right: 3px; width: 26px; height: 26px; display: grid; place-items: center; border-radius: 6px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .look button:hover { background: var(--accent-soft); color: var(--text); }
  .how { flex: none; padding: 0 12px; }
  .said { height: 28px; line-height: 28px; padding: 0 4px; font-size: 12px; }
  .list { flex: 1; min-height: 0; }
  .side { width: 330px; flex: none; display: flex; flex-direction: column; padding: 46px 0 6px; border-right: 1px solid var(--line); }
  .commit { height: 100%; padding: 0 16px 0 12px; display: flex; align-items: center; gap: 8px; }
  .commit { transition: opacity var(--move) var(--ease); }
  .out { opacity: 0.42; }
  .mark { flex: none; padding: 0 6px; border-radius: 4px; font-size: 11px; font-weight: 600; color: var(--c); background: color-mix(in srgb, var(--c), transparent 85%); --c: var(--muted); }
  .good { --c: var(--add); }
  .bad { --c: var(--del); }
  .now { --c: var(--accent); }
  .text { flex: 1; min-width: 0; }
  .line { display: flex; align-items: center; gap: 6px; }
  .subject { flex: 1; min-width: 0; font-weight: 500; }
  .ref { flex: none; max-width: 110px; padding: 0 6px; border-radius: 4px; font-size: 11px; color: var(--c); background: color-mix(in srgb, var(--c), transparent 87%); }
  .detail { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .about { position: relative; flex: none; box-sizing: content-box; border-bottom: 1px solid var(--line); transition: height var(--move) var(--ease); }
  /* Fades the last lines of a preview, so it is clear there is more. */
  .about::after { content: ""; position: absolute; inset: auto 0 0; height: 72px; pointer-events: none; background: linear-gradient(transparent, var(--bg) 80%); opacity: 0; transition: opacity var(--move); }
  .cut::after { opacity: 1; }
  .info { height: 100%; overflow: auto; user-select: text; }
  .cut .info { overflow: hidden; }
  .notes { padding: 18px 60px 18px 20px; }
  .dots { position: absolute; top: 13px; right: 14px; width: 30px; height: 30px; display: grid; place-items: center; border-radius: 8px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .dots:hover { background: var(--accent-soft); color: var(--text); }
  .more { position: absolute; z-index: 1; right: 18px; bottom: 10px; height: 28px; padding: 0 8px 0 12px; display: flex; align-items: center; gap: 4px; border-radius: 7px; background: var(--raised); box-shadow: inset 0 0 0 1px var(--line); font-size: 12px; transition: background var(--quick); }
  .more:hover { background: var(--line); }
  .turn { transition: transform var(--move) var(--ease); }
  .up { transform: rotate(180deg); }
  h1 { margin: 0 0 4px; font-size: 16px; line-height: 1.35; font-weight: 600; }
  p { margin: 14px 0 0; max-width: 90ch; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
  .hash { font-family: var(--mono); font-size: 12px; }
  .split { flex: 1; min-height: 0; display: flex; }
  .files { width: 230px; flex: none; padding: 6px 0; border-right: 1px solid var(--line); }
  .file { height: 100%; padding: 0 14px; display: flex; align-items: center; gap: 8px; }
  .diff { flex: 1; min-width: 0; }
</style>
