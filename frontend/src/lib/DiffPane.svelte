<script lang="ts">
  import BlameView from './BlameView.svelte'
  import type { LoadedDiff } from './store.svelte'
  import DiffView, { type Notes, type Pick } from './DiffView.svelte'
  import Icon from './Icon.svelte'
  import { appear } from './motion'
  import Swap from './Swap.svelte'

  let { loaded, empty = '', notes, pick, history }: {
    loaded: LoadedDiff | null; empty?: string; notes?: Notes; pick?: Pick
    /** The commit to look at the lines of the file from, or '' for the file as it is now. */
    history?: string
  } = $props()
  /** The diff whose line history is open instead. */
  let blaming = $state('')
</script>

<Swap value={{ d: loaded, blame: !!loaded && blaming === loaded.id }} id={(v) => `${v.blame}|${v.d?.id ?? 'none'}`} duration={140}>
  {#snippet children({ d, blame })}
    {#if d && blame}
      <BlameView hash={history ?? ''} path={d.path} onclose={() => (blaming = '')} />
    {:else if d}
      <div class="pane">
        <header>
          <span class="truncate path">{d.path}</span>
          {#if d.diff.truncated}<span class="warn">Too large to show in full</span>{/if}
          <span class="plus">+{d.diff.added}</span><span class="minus">−{d.diff.deleted}</span>
          {#if history !== undefined && !d.diff.binary}
            <button class="lines" aria-label="Line history" title="See who last changed each line" onclick={() => (blaming = d.id)}><Icon name="history" /></button>
          {/if}
          {#if pick?.picked.size && d.id === loaded?.id}
            {const lines = $derived([...pick.picked].sort((a, b) => a - b))}
            <div class="bar" transition:appear>
              <span class="many">{lines.length} {lines.length === 1 ? 'line' : 'lines'}</span>
              <button class="btn small" onclick={() => pick!.set(new Set())}>Clear</button>
              {#if pick.discard}<button class="btn small" onclick={() => pick!.discard!(lines)}>Discard</button>{/if}
              <button class="btn primary small" onclick={() => pick!.act(lines)}>{pick.verb}</button>
            </div>
          {/if}
        </header>
        <div class="body"><DiffView diff={d.diff} path={d.path} notes={d.id === loaded?.id ? notes : undefined} pick={d.id === loaded?.id ? pick : undefined} /></div>
      </div>
    {:else}
      <div class="empty">{empty}</div>
    {/if}
  {/snippet}
</Swap>

<style>
  .pane { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; height: 40px; padding: 0 16px; display: flex; align-items: center; gap: 10px; border-bottom: 1px solid var(--line); }
  header { position: relative; }
  .bar { position: absolute; inset: 0 8px 0 auto; padding-left: 32px; display: flex; align-items: center; gap: 6px; background: linear-gradient(90deg, transparent, var(--bg) 24px); }
  .many { margin-right: 6px; color: var(--accent); font-variant-numeric: tabular-nums; }
  .small { height: 28px; padding: 0 11px; }
  .lines { width: 28px; height: 28px; margin-right: -8px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .lines:hover { background: var(--accent-soft); color: var(--text); }
  .path { flex: 1; user-select: text; }
  .plus { color: var(--add); font-variant-numeric: tabular-nums; }
  .minus { color: var(--del); font-variant-numeric: tabular-nums; }
  .warn { color: var(--warn); }
  .body { flex: 1; min-height: 0; }
</style>
