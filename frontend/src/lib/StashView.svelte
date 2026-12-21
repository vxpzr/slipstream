<!-- One stash: what is in it, and buttons to bring it back or delete it. -->
<script lang="ts">
  import DiffPane from './DiffPane.svelte'
  import FileRow from './FileRow.svelte'
  import MotionList from './MotionList.svelte'
  import { store, stashName, type Stash } from './store.svelte'
  import { ago } from './time'

  let { stash }: { stash: Stash } = $props()

  const loaded = $derived(store.stashFiles?.hash === stash.hash ? store.stashFiles : null)
  const items = $derived((loaded?.files ?? []).map((file) => ({ key: file.path, height: 30, file })))
</script>

<div class="view">
  <header>
    <div class="words">
      <h1 class="truncate">{stashName(stash)}</h1>
      <div class="muted">{stash.message && stash.branch ? `From ${stash.branch}, ` : ''}{ago(stash.time)}</div>
    </div>
    <button class="btn" onclick={() => store.dropStash(stash)}>Delete</button>
    <button class="btn primary" onclick={() => store.restoreStash(stash)}>Bring back</button>
  </header>
  <div class="split">
    <div class="files">
      <MotionList {items} label="Files in this stash" selected={store.stashFile?.path ?? null} onselect={(i) => store.selectStashFile(i.file)}>
        {#snippet row({ file })}<div class="file"><FileRow {file} /></div>{/snippet}
      </MotionList>
    </div>
    <div class="diff"><DiffPane loaded={store.stashDiff} /></div>
  </div>
</div>

<style>
  .view { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; padding: 14px 16px 14px 20px; display: flex; align-items: center; gap: 8px; border-bottom: 1px solid var(--line); }
  .words { flex: 1; min-width: 0; margin-right: 8px; }
  h1 { margin: 0 0 2px; font-size: 16px; line-height: 1.35; font-weight: 600; }
  .split { flex: 1; min-height: 0; display: flex; }
  .files { width: 230px; flex: none; padding: 6px 0; border-right: 1px solid var(--line); }
  .file { height: 100%; padding: 0 14px; display: flex; align-items: center; gap: 8px; }
  .diff { flex: 1; min-width: 0; }
</style>
