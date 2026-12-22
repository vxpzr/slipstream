<script lang="ts">
  import { slide } from 'svelte/transition'
  import ContextMenu from '../lib/ContextMenu.svelte'
  import ConflictView from '../lib/ConflictView.svelte'
  import DiffPane from '../lib/DiffPane.svelte'
  import FileRow from '../lib/FileRow.svelte'
  import Icon from '../lib/Icon.svelte'
  import MotionList, { type Row } from '../lib/MotionList.svelte'
  import StashView from '../lib/StashView.svelte'
  import Swap from '../lib/Swap.svelte'
  import type { Pick } from '../lib/DiffView.svelte'
  import { folderName, place } from '../lib/menu'
  import { work } from '../lib/work.svelte'
  import { keys } from '../lib/keys.svelte'
  import { MOVE, appear, ms } from '../lib/motion'
  import { ago } from '../lib/time'
  import { store, stashName, type File, type Group, type Stash } from '../lib/store.svelte'

  type Item = Row & { group?: Group; stash?: Stash; count?: number; file?: File; title?: string; files?: File[] }

  const titles: Record<Group, string> = { conflicted: 'Conflicts', staged: 'Staged', unstaged: 'Changes' }
  const all = $derived(store.files())
  const staged = $derived(store.status?.staged ?? [])

  // A file keeps one key as it moves between groups, so its row slides across.
  // Only a partly staged file, which is in both groups, needs a second key.
  const items = $derived.by(() => {
    const stagedPaths = new Set(staged.map((f) => f.path))
    const out: Item[] = []
    for (const group of ['conflicted', 'staged', 'unstaged'] as const) {
      const files = all.filter((f) => f.group === group)
      if (!files.length) continue
      out.push({ key: `h:${group}`, height: 36, header: true, group, title: titles[group], files })
      for (const file of files) {
        const twin = group === 'unstaged' && stagedPaths.has(file.path)
        out.push({ key: `${twin ? 'f2' : 'f'}:${file.path}`, height: 30, group, file })
      }
    }
    const { stashes } = store
    if (stashes.length) out.push({ key: 'h:stashes', height: 36, header: true, title: 'Stashes', count: stashes.length })
    for (const stash of stashes) out.push({ key: `s:${stash.hash}`, height: 48, stash })
    return out
  })
  const selected = $derived(store.stash ? `s:${store.stash.hash}` : items.find((i) => i.file?.path === store.selected?.path && i.group === store.selected?.group)?.key ?? null)

  let menu = $state.raw<{ file: File & { group: Group }; x: number; y: number } | null>(null)

  function openMenu(e: MouseEvent, i: Item) {
    menu = { file: { ...i.file!, group: i.group! }, ...place(e) }
    store.select({ path: i.file!.path, group: i.group! })
  }

  const toggle = (i: Item) => i.file && store.setStaged([i.file], i.group !== 'staged')
  // Picked lines belong to one exact version of a diff, so a new one starts afresh.
  let choice = $state.raw<{ tag: string; picked: ReadonlySet<number> }>({ tag: '', picked: new Set() })
  const pick = $derived.by<Pick | undefined>(() => {
    const diff = store.diff?.diff
    const file = all.find((f) => f.path === store.selected?.path && f.group === store.selected?.group)
    if (!diff || !file || diff.truncated || file.group === 'conflicted' || file.kind === 'typechange' || (file.group === 'staged' && file.kind === 'deleted')) return undefined
    return {
      verb: file.group === 'staged' ? 'Unstage' : 'Stage',
      picked: choice.tag === diff.tag ? choice.picked : new Set(),
      set: (picked) => (choice = { tag: diff.tag, picked }),
      act: (lines) => void store.stageLines(lines),
      discard: file.group === 'unstaged' ? (lines) => void store.discardLines(lines) : undefined,
    }
  })
  /** Whether the open file has a history to look at. */
  const tracked = $derived(all.some((f) => f.path === store.selected?.path && f.group === store.selected.group && !['untracked', 'added', 'deleted'].includes(f.kind)))
  /** Without anything staged, a commit takes every file. */
  const loose = $derived(store.status?.conflicted?.length ? 0 : (store.status?.unstaged?.length ?? 0))
  const hint = $derived(
    store.committing ? 'Committing…'
      : staged.length ? `Commit ${staged.length} ${staged.length === 1 ? 'file' : 'files'} to ${store.status?.branch || 'HEAD'}`
        : !loose ? 'Nothing to commit'
          : `Commit ${loose === 1 ? '1 file' : `all ${loose} files`} to ${store.status?.branch || 'HEAD'}`,
  )
</script>

<div class="view">
  <section class="side">
    <div class="list">
      {#if all.length === 0}
        <div class="empty clean" transition:appear>{#if store.status?.head}<strong>All clear</strong>Your files match the last commit.{:else}<strong>Nothing here yet</strong>Files you add to the folder show up here.{/if}
          <div class="ways">
            {#if store.editor}<button class="btn" onclick={() => store.openIn(false)}>Open in {store.editor}</button>{/if}
            <button class="btn" onclick={() => store.showFolder()}>Show in {folderName}</button>
          </div></div>
      {/if}
      <MotionList {items} {selected} label="Changed files" onselect={(i) => i.stash ? store.selectStash(i.stash) : i.file && store.select({ path: i.file.path, group: i.group! })} onactivate={toggle}>
        {#snippet row(i)}
          {#if i.files}
            <div class="head">
              <span class="grow">{i.title} <span class="muted">{i.files.length}</span></span>
              {#if i.group === 'unstaged'}
                <button class="tool" aria-label="Stash all changes" title="Stash all changes, staged ones too ({keys.label('stash')})" onclick={() => store.saveStash()}><Icon name="stash" size={14} /></button>
                <button class="tool" aria-label="Discard all" title="Discard all" onclick={() => store.discard(i.files!)}><Icon name="undo" size={14} /></button>
              {/if}
              {#if i.group !== 'conflicted'}
                <button onclick={() => store.setStaged(i.files!, i.group !== 'staged')}>{i.group === 'staged' ? 'Unstage all' : 'Stage all'}</button>
              {/if}
            </div>
          {:else if i.header}
            <div class="head"><span>{i.title} <span class="muted">{i.count}</span></span></div>
          {:else if i.stash}
            <div class="file">
              <span class="muted"><Icon name="stash" /></span>
              <div class="grow"><div class="truncate">{stashName(i.stash)}</div><div class="muted truncate small">{ago(i.stash.time)}</div></div>
            </div>
          {:else if i.file}
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <div class={['file', { loose: i.group === 'unstaged' }]} oncontextmenu={(e) => openMenu(e, i)}>
              <button class={['tick', { on: i.group === 'staged' }]} tabindex="-1"
                title={i.group === 'staged' ? 'Unstage' : i.group === 'conflicted' ? 'Mark as resolved' : 'Stage'}
                aria-label="{i.group === 'staged' ? 'Unstage' : i.group === 'conflicted' ? 'Mark as resolved' : 'Stage'} {i.file.path}"
                onclick={(e) => { e.stopPropagation(); toggle(i) }}><Icon name="check" size={12} /></button>
              <FileRow file={i.file} />
              {#if i.group === 'unstaged' && !i.file.path.endsWith('/')}
                <button class="drop" tabindex="-1" aria-label="Discard changes to {i.file.path}" title="Discard changes"
                  onclick={(e) => { e.stopPropagation(); void store.discard([i.file!]) }}><Icon name="undo" size={14} /></button>
              {/if}
            </div>
          {/if}
        {/snippet}
      </MotionList>
    </div>
    {#if !store.status?.operation}
    <form transition:slide={{ duration: ms(MOVE) }} onsubmit={(e) => { e.preventDefault(); void store.commitStaged() }}>
      <input class="field" placeholder="Summary" aria-label="Commit summary" bind:value={store.summary} />
      <textarea class="field" rows="3" placeholder="Description (optional)" aria-label="Commit description" bind:value={store.body}></textarea>
      <button class="btn primary" title={keys.label('submit')} disabled={store.committing || !(staged.length || loose) || !store.summary.trim()}><span class="truncate">{hint}</span></button>
    </form>
    {/if}
  </section>
  <section class="detail">
    <Swap value={{ stash: store.stash, conflict: store.stash ? null : store.conflict }} id={(v) => v.stash?.hash ?? v.conflict?.id ?? ''} duration={140}>
      {#snippet children(v)}
        {#if v.stash}<StashView stash={v.stash} />{:else if v.conflict}<ConflictView path={v.conflict.path} conflict={v.conflict.conflict} />{:else}<DiffPane loaded={store.diff} {pick} history={tracked ? '' : undefined} empty={all.length ? 'Pick a file to see its changes' : ''} />{/if}
      {/snippet}
    </Swap>
  </section>
</div>

{#if menu}
  {#key menu}<ContextMenu x={menu.x} y={menu.y} label={menu.file.path} items={work.fileMenu(menu.file)} onclose={() => (menu = null)} />{/key}
{/if}

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; display: flex; flex-direction: column; border-right: 1px solid var(--line); }
  .list { position: relative; flex: 1; min-height: 0; padding-top: 4px; }
  .clean { position: absolute; inset: 0; }
  .ways { margin-top: 12px; display: grid; gap: 8px; }
  .detail { flex: 1; min-width: 0; }
  .head { height: 100%; padding: 6px 16px 0; display: flex; align-items: center; justify-content: space-between; font-weight: 600; }
  .head .muted { font-weight: 400; margin-left: 4px; }
  .head button { color: var(--muted); font-weight: 400; transition: color var(--quick); }
  .head button:hover { color: var(--accent); }
  .grow { flex: 1; min-width: 0; }
  .small { font-size: 12px; }
  .head { gap: 4px; }
  .head .tool { width: 26px; height: 26px; margin: -2px 0; display: grid; place-items: center; border-radius: 6px; transition: background var(--quick), color var(--quick); }
  .head .tool:hover { background: var(--accent-soft); }
  .head .tool + button:not(.tool) { margin-left: 6px; }
  .file { position: relative; height: 100%; padding: 0 16px; display: flex; align-items: center; gap: 10px; }
  .drop { position: absolute; right: 10px; width: 26px; height: 24px; display: grid; place-items: center; border-radius: 6px; color: var(--muted); opacity: 0; transition: opacity var(--quick), background var(--quick), color var(--quick); }
  .loose:hover .drop { opacity: 1; }
  .drop:hover { background: var(--accent-soft); color: var(--text); }
  .loose :global(.kind) { transition: opacity var(--quick); }
  .loose:hover :global(.kind) { opacity: 0; }
  .tick {
    flex: none; width: 17px; height: 17px; display: grid; place-items: center; border-radius: 5px; color: transparent;
    box-shadow: inset 0 0 0 1.5px var(--muted); transition: background var(--quick), color var(--quick), box-shadow var(--quick);
  }
  .tick:hover { box-shadow: inset 0 0 0 1.5px var(--accent); }
  .tick.on { background: var(--accent); color: var(--on-accent); box-shadow: inset 0 0 0 1.5px var(--accent); }
  form { flex: none; padding: 12px; display: flex; flex-direction: column; gap: 8px; border-top: 1px solid var(--line); }
  textarea { resize: none; }
</style>
