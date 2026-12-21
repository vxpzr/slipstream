<script lang="ts" module>
  import type { Snippet } from 'svelte'

  export type Notes = {
    /** The open line, such as "RIGHT:12". */
    open: string | null
    count: (key: string) => number
    toggle: (side: 'LEFT' | 'RIGHT', line: number) => void
    card: Snippet
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import { grow } from './motion'
  import { settings } from './settings.svelte'
  import type { Diff, DiffLine } from './store.svelte'

  let { diff, notes }: { diff: Diff; notes?: Notes } = $props()

  const kinds: Record<string, string> = { '+': 'add', '-': 'del', '@': 'hunk', '\\': 'note' }
  const LINE = $derived(settings.lineHeight)
  const OVERSCAN = 12
  let top = $state(0)
  let height = $state(0)

  let box = $state<HTMLDivElement | null>(null)

  const side = (l: DiffLine) => (l.k === '-' ? 'LEFT' : 'RIGHT')
  const keyOf = (l: DiffLine) => `${side(l)}:${l.k === '-' ? l.o : l.n}`
  const lines = $derived(diff.lines ?? [])
  const from = $derived(Math.max(0, Math.floor(top / LINE) - OVERSCAN))
  const shown = $derived(lines.slice(from, Math.ceil((top + height) / LINE) + OVERSCAN))
  // Sized from every line, so the horizontal scrollbar does not jump about while scrolling.
  const widest = $derived(lines.reduce((n, l) => Math.max(n, l.t.length + (settings.values.tabSize - 1) * (l.t.split('\t').length - 1)), 0))
  const digits = $derived(String(lines.reduce((n, l) => Math.max(n, l.o, l.n), 0)).length)
  // A comment can sit on the old or the new side of a line that did not change.
  const openAt = $derived(notes?.open ? lines.findIndex((l) => l.k !== '@' && l.k !== '\\' && (keyOf(l) === notes!.open || (l.k === ' ' && `LEFT:${l.o}` === notes!.open))) : -1)

  // Opened from elsewhere, the line may be out of sight.
  $effect(() => {
    if (openAt < 0 || !box) return
    const at = openAt * untrack(() => LINE)
    untrack(() => {
      if (box && (at < box.scrollTop || at > box.scrollTop + box.clientHeight - 160)) box.scrollTop = Math.max(0, at - box.clientHeight / 3)
    })
  })

  const total = (l: DiffLine) => (notes ? notes.count(keyOf(l)) + (l.k === ' ' ? notes.count(`LEFT:${l.o}`) : 0) : 0)

  function press(l: DiffLine) {
    // Prefer a conversation on the old side over starting a new one next to it.
    if (l.k === ' ' && !notes!.count(keyOf(l)) && notes!.count(`LEFT:${l.o}`)) notes!.toggle('LEFT', l.o)
    else notes!.toggle(side(l), l.k === '-' ? l.o : l.n)
  }
</script>

{#if diff.note}
  <div class="empty">{diff.note}</div>
{:else if diff.binary}
  <div class="empty"><strong>Binary file</strong>There is no text to compare.</div>
{:else if lines.length === 0}
  <div class="empty"><strong>No line changes</strong>The file is empty, or only its name or mode changed.</div>
{:else}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="scroll" bind:this={box} bind:clientHeight={height} onscroll={(e) => (top = e.currentTarget.scrollTop)}
    role="region" aria-label="Diff" tabindex="0" style:--num="{digits + 2}ch">
    <div class="content" style:height="{lines.length * LINE + 24}px" style:min-width="calc({widest + 6}ch + 2 * var(--num))">
      <div class="window" style:transform="translateY({from * LINE}px)">
        {#each shown as line, i (from + i)}
          <div class={['line', kinds[line.k]]}>
            <span class="num">{line.o || ''}</span><span class="num">{line.n || ''}</span><span
              class="sign">{line.k === '+' ? '+' : line.k === '-' ? '−' : ''}{#if notes && line.k !== '@' && line.k !== '\\'}{const n = $derived(total(line))}<button
              class={['add-note', { has: n }]} tabindex={n ? 0 : -1} aria-label={n ? `Show ${n} ${n === 1 ? 'comment' : 'comments'}` : 'Comment on this line'}
              onclick={() => press(line)}>{n || '+'}</button>{/if}</span><span class="text">{line.t}</span>
          </div>
        {/each}
      </div>
      {#if notes && openAt >= 0}
        {#key notes.open}
          <div class="note-row" style:top="{(openAt + 1) * LINE + 4}px"><div class="card" in:grow out:grow>{@render notes.card()}</div></div>
        {/key}
      {/if}
    </div>
  </div>
{/if}

<style>
  .scroll { container-type: inline-size; height: 100%; overflow: auto; outline: none; font: var(--code-size)/var(--code-line) var(--mono); font-variant-ligatures: var(--ligatures); }
  .content { position: relative; }
  .note-row { position: absolute; z-index: 2; left: 0; right: 0; padding-bottom: 16px; pointer-events: none; }
  .card { position: sticky; left: 24px; width: min(540px, calc(100cqw - 48px)); transform-origin: 40px 0; pointer-events: auto; }
  .add-note {
    position: absolute; inset: 1px 2px; border-radius: 5px; opacity: 0; background: var(--accent); color: var(--on-accent);
    font: 600 12px/1 var(--sans); transition: opacity var(--quick);
  }
  .line:hover .add-note, .add-note.has, .add-note:focus-visible { opacity: 1; }
  .window { will-change: transform; }
  .line { display: flex; height: var(--code-line); white-space: pre; tab-size: var(--tab); }
  .num { flex: none; width: var(--num); padding-right: 1ch; text-align: right; color: var(--muted); opacity: 0.65; }
  .sign { position: relative; flex: none; width: 3ch; text-align: center; color: var(--muted); }
  .text { user-select: text; cursor: text; padding-right: 2ch; }
  .add { background: var(--add-bg); }
  .add .sign, .add .num { color: var(--add); opacity: 1; }
  .del { background: var(--del-bg); }
  .del .sign, .del .num { color: var(--del); opacity: 1; }
  .hunk { background: var(--panel); color: var(--muted); }
  .note { color: var(--muted); font-style: italic; }
</style>
