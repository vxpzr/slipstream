<script lang="ts">
  import type { File } from './store.svelte'

  let { file }: { file: File } = $props()

  const letters: Record<string, string> = {
    added: 'A', untracked: 'N', deleted: 'D', renamed: 'R', copied: 'C', typechange: 'T', conflicted: '!', modified: 'M',
  }
  const clean = $derived(file.path.replace(/\/$/, ''))
  const slash = $derived(clean.lastIndexOf('/'))
</script>

<span class="name truncate" title={file.orig ? `${file.orig} → ${file.path}` : file.path}>
  {clean.slice(slash + 1)}<span class="muted dir">{slash > 0 ? clean.slice(0, slash) : ''}</span>
</span>
<span class="kind {file.kind}" title={file.kind}>{letters[file.kind] ?? 'M'}</span>

<style>
  .name { flex: 1; min-width: 0; }
  .dir { margin-left: 8px; font-size: 12px; }
  .kind { flex: none; width: 14px; text-align: center; font-size: 11px; font-weight: 600; color: var(--warn); }
  .added, .untracked { color: var(--add); }
  .deleted, .conflicted { color: var(--del); }
  .renamed, .copied { color: var(--accent); }
</style>
