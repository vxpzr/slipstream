<script lang="ts">
  import type { LoadedDiff } from './store.svelte'
  import DiffView, { type Notes } from './DiffView.svelte'
  import Swap from './Swap.svelte'

  let { loaded, empty = '', notes }: { loaded: LoadedDiff | null; empty?: string; notes?: Notes } = $props()
</script>

<Swap value={loaded} id={(d) => d?.id ?? 'none'} duration={140}>
  {#snippet children(d)}
    {#if d}
      <div class="pane">
        <header>
          <span class="truncate path">{d.path}</span>
          {#if d.diff.truncated}<span class="warn">Too large to show in full</span>{/if}
          <span class="plus">+{d.diff.added}</span><span class="minus">−{d.diff.deleted}</span>
        </header>
        <div class="body"><DiffView diff={d.diff} notes={d.id === loaded?.id ? notes : undefined} /></div>
      </div>
    {:else}
      <div class="empty">{empty}</div>
    {/if}
  {/snippet}
</Swap>

<style>
  .pane { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; height: 40px; padding: 0 16px; display: flex; align-items: center; gap: 10px; border-bottom: 1px solid var(--line); }
  .path { flex: 1; user-select: text; }
  .plus { color: var(--add); font-variant-numeric: tabular-nums; }
  .minus { color: var(--del); font-variant-numeric: tabular-nums; }
  .warn { color: var(--warn); }
  .body { flex: 1; min-height: 0; }
</style>
