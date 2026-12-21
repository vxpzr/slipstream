<script lang="ts">
  import DiffPane from '../lib/DiffPane.svelte'
  import FileRow from '../lib/FileRow.svelte'
  import Icon from '../lib/Icon.svelte'
  import MotionList, { type Row } from '../lib/MotionList.svelte'
  import { appear } from '../lib/motion'
  import { store, type File, type Group } from '../lib/store.svelte'

  type Item = Row & { group: Group; file?: File; title?: string; files?: File[] }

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
    return out
  })
  const selected = $derived(items.find((i) => i.file?.path === store.selected?.path && i.group === store.selected?.group)?.key ?? null)

  const toggle = (i: Item) => i.file && store.setStaged([i.file], i.group !== 'staged')
  const hint = $derived(
    store.committing ? 'Committing…'
      : staged.length ? `Commit ${staged.length} ${staged.length === 1 ? 'file' : 'files'} to ${store.status?.branch || 'HEAD'}`
        : 'Stage files to commit',
  )
  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      void store.commitStaged()
    }
  }
</script>

<div class="view">
  <section class="side">
    <div class="list">
      {#if items.length === 0}
        <div class="empty clean" transition:appear><strong>All clear</strong>Your files match the last commit.</div>
      {/if}
      <MotionList {items} {selected} label="Changed files" onselect={(i) => i.file && store.select({ path: i.file.path, group: i.group })} onactivate={toggle}>
        {#snippet row(i)}
          {#if i.files}
            <div class="head">
              <span>{i.title} <span class="muted">{i.files.length}</span></span>
              {#if i.group !== 'conflicted'}
                <button onclick={() => store.setStaged(i.files!, i.group !== 'staged')}>{i.group === 'staged' ? 'Unstage all' : 'Stage all'}</button>
              {/if}
            </div>
          {:else if i.file}
            <div class="file">
              <button class={['tick', { on: i.group === 'staged' }]} tabindex="-1"
                title={i.group === 'staged' ? 'Unstage' : i.group === 'conflicted' ? 'Mark as resolved' : 'Stage'}
                aria-label="{i.group === 'staged' ? 'Unstage' : i.group === 'conflicted' ? 'Mark as resolved' : 'Stage'} {i.file.path}"
                onclick={(e) => { e.stopPropagation(); toggle(i) }}><Icon name="check" size={12} /></button>
              <FileRow file={i.file} />
            </div>
          {/if}
        {/snippet}
      </MotionList>
    </div>
    <form onsubmit={(e) => { e.preventDefault(); void store.commitStaged() }}>
      <input class="field" placeholder="Summary" aria-label="Commit summary" bind:value={store.summary} {onkeydown} />
      <textarea class="field" rows="3" placeholder="Description (optional)" aria-label="Commit description" bind:value={store.body} {onkeydown}></textarea>
      <button class="btn primary" disabled={store.committing || !staged.length || !store.summary.trim()}><span class="truncate">{hint}</span></button>
    </form>
  </section>
  <section class="detail"><DiffPane loaded={store.diff} empty={items.length ? 'Pick a file to see its changes' : ''} /></section>
</div>

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; display: flex; flex-direction: column; border-right: 1px solid var(--line); }
  .list { position: relative; flex: 1; min-height: 0; padding-top: 4px; }
  .clean { position: absolute; inset: 0; }
  .detail { flex: 1; min-width: 0; }
  .head { height: 100%; padding: 6px 16px 0; display: flex; align-items: center; justify-content: space-between; font-weight: 600; }
  .head .muted { font-weight: 400; margin-left: 4px; }
  .head button { color: var(--muted); font-weight: 400; transition: color var(--quick); }
  .head button:hover { color: var(--accent); }
  .file { height: 100%; padding: 0 16px; display: flex; align-items: center; gap: 10px; }
  .tick {
    flex: none; width: 17px; height: 17px; display: grid; place-items: center; border-radius: 5px; color: transparent;
    box-shadow: inset 0 0 0 1.5px var(--muted); transition: background var(--quick), color var(--quick), box-shadow var(--quick);
  }
  .tick:hover { box-shadow: inset 0 0 0 1.5px var(--accent); }
  .tick.on { background: var(--accent); color: var(--on-accent); box-shadow: inset 0 0 0 1.5px var(--accent); }
  form { flex: none; padding: 12px; display: flex; flex-direction: column; gap: 8px; border-top: 1px solid var(--line); }
  textarea { resize: none; }
</style>
