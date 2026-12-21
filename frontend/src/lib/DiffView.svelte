<script lang="ts">
  import { settings } from './settings.svelte'
  import type { Diff } from './store.svelte'

  let { diff }: { diff: Diff } = $props()

  const kinds: Record<string, string> = { '+': 'add', '-': 'del', '@': 'hunk', '\\': 'note' }
  const LINE = $derived(settings.lineHeight)
  const OVERSCAN = 12
  let top = $state(0)
  let height = $state(0)

  const lines = $derived(diff.lines ?? [])
  const from = $derived(Math.max(0, Math.floor(top / LINE) - OVERSCAN))
  const shown = $derived(lines.slice(from, Math.ceil((top + height) / LINE) + OVERSCAN))
  // Sized from every line, so the horizontal scrollbar does not jump about while scrolling.
  const widest = $derived(lines.reduce((n, l) => Math.max(n, l.t.length + (settings.values.tabSize - 1) * (l.t.split('\t').length - 1)), 0))
  const digits = $derived(String(lines.reduce((n, l) => Math.max(n, l.o, l.n), 0)).length)
</script>

{#if diff.note}
  <div class="empty">{diff.note}</div>
{:else if diff.binary}
  <div class="empty"><strong>Binary file</strong>There is no text to compare.</div>
{:else if lines.length === 0}
  <div class="empty"><strong>No line changes</strong>The file is empty, or only its name or mode changed.</div>
{:else}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="scroll" bind:clientHeight={height} onscroll={(e) => (top = e.currentTarget.scrollTop)}
    role="region" aria-label="Diff" tabindex="0" style:--num="{digits + 2}ch">
    <div class="content" style:height="{lines.length * LINE + 24}px" style:min-width="calc({widest + 6}ch + 2 * var(--num))">
      <div class="window" style:transform="translateY({from * LINE}px)">
        {#each shown as line, i (from + i)}
          <div class={['line', kinds[line.k]]}>
            <span class="num">{line.o || ''}</span><span class="num">{line.n || ''}</span><span
              class="sign">{line.k === '+' ? '+' : line.k === '-' ? '−' : ''}</span><span class="text">{line.t}</span>
          </div>
        {/each}
      </div>
    </div>
  </div>
{/if}

<style>
  .scroll { height: 100%; overflow: auto; outline: none; font: var(--code-size)/var(--code-line) var(--mono); font-variant-ligatures: var(--ligatures); }
  .window { will-change: transform; }
  .line { display: flex; height: var(--code-line); white-space: pre; tab-size: var(--tab); }
  .num { flex: none; width: var(--num); padding-right: 1ch; text-align: right; color: var(--muted); opacity: 0.65; }
  .sign { flex: none; width: 3ch; text-align: center; color: var(--muted); }
  .text { user-select: text; cursor: text; padding-right: 2ch; }
  .add { background: var(--add-bg); }
  .add .sign, .add .num { color: var(--add); opacity: 1; }
  .del { background: var(--del-bg); }
  .del .sign, .del .num { color: var(--del); opacity: 1; }
  .hunk { background: var(--panel); color: var(--muted); }
  .note { color: var(--muted); font-style: italic; }
</style>
