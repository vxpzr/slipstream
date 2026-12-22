<script lang="ts" module>
  import type { Snippet } from 'svelte'

  export type Notes = {
    /** The open line, such as "RIGHT:12". */
    open: string | null
    count: (key: string) => number
    toggle: (side: 'LEFT' | 'RIGHT', line: number) => void
    card: Snippet
  }

  /** Lets changed lines be picked by their place in the diff. */
  export type Pick = {
    verb: 'Stage' | 'Unstage'
    picked: ReadonlySet<number>
    set: (picked: Set<number>) => void
    act: (lines: number[]) => void
    discard?: (lines: number[]) => void
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import Code from './Code.svelte'
  import { highlight, type Colours, type Painted } from './highlight'
  import { grow, ms } from './motion'
  import { settings } from './settings.svelte'
  import type { Diff, DiffLine } from './store.svelte'

  let { diff, path, notes, pick, find = '' }: { diff: Diff; path: string; notes?: Notes; pick?: Pick; /** Text to go to and mark. */ find?: string } = $props()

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
  // Colours arrive a moment after the text. Until then, lines that were already on
  // screen keep the ones they had, so that saving a file does not make it flicker.
  let colours = $state.raw<Colours>(null)
  let before = $state.raw<Map<string, Painted> | null>(null)
  let inking = $state(false)
  $effect(() => {
    const now = lines
    const from = path
    let current = true
    untrack(() => {
      if (painted && colours) before = new Map(painted.flatMap((l, i) => (colours![i] ? [[l.t, colours![i]!]] : [])))
      colours = null
    })
    const asked = performance.now()
    void highlight(from, now).then((found) => {
      if (!current) return
      colours = found
      painted = now
      if (!before && found && performance.now() - asked > 30) inking = true
      before = null
    })
    return () => (current = false)
  })
  $effect(() => {
    if (!inking) return
    const timer = setTimeout(() => (inking = false), 260)
    return () => clearTimeout(timer)
  })
  let painted: DiffLine[] | null = null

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

  const has = (l: DiffLine) => find !== '' && (l.k === '+' || l.k === '-') && l.t.toLowerCase().includes(find.toLowerCase())
  $effect(() => {
    if (!box || !find) return
    const at = lines.findIndex(has) * untrack(() => LINE)
    if (at > 0) box.scrollTop = Math.max(0, at - box.clientHeight / 3)
  })

  const changed = (l?: DiffLine) => l?.k === '+' || l?.k === '-'
  const hunks = $derived(lines.reduce((n, l) => n + (l.k === '@' ? 1 : 0), 0))

  /** The changed lines from one place to another. */
  function between(a: number, b: number) {
    const out: number[] = []
    for (let i = Math.min(a, b); i <= Math.max(a, b); i++) if (changed(lines[i])) out.push(i)
    return out
  }

  function hunkAt(i: number) {
    let end = i
    while (lines[end + 1] && lines[end + 1].k !== '@') end++
    return between(i, end)
  }

  // Dragging over line numbers picks them, or drops them if it started on a picked one.
  let drag: { from: number; add: boolean; before: ReadonlySet<number> } | null = null
  let last = -1

  function extend(to: number) {
    if (!drag || !pick) return
    const next = new Set(drag.before)
    for (const i of between(drag.from, to)) if (drag.add) next.add(i); else next.delete(i)
    pick.set(next)
  }

  function start(e: PointerEvent, i: number) {
    if (!pick || e.button !== 0 || !(e.target as Element).closest('.num, .sign')) return
    e.preventDefault() // no text selection
    box?.focus({ preventScroll: true })
    const range = e.shiftKey && changed(lines[last])
    drag = { from: range ? last : i, add: range || !pick.picked.has(i), before: pick.picked }
    last = i
    extend(i)
  }

  // New contents in the same place settle in gently.
  let tag = ''
  $effect(() => {
    const now = diff.tag
    untrack(() => {
      if (tag && now !== tag) box?.querySelector('.window')?.animate([{ opacity: 0.25 }, { opacity: 1 }], { duration: ms(180), easing: 'ease-out' })
      tag = now
      drag = null
      last = -1
    })
  })

  const total = (l: DiffLine) => (notes ? notes.count(keyOf(l)) + (l.k === ' ' ? notes.count(`LEFT:${l.o}`) : 0) : 0)

  function press(l: DiffLine) {
    // Prefer a conversation on the old side over starting a new one next to it.
    if (l.k === ' ' && !notes!.count(keyOf(l)) && notes!.count(`LEFT:${l.o}`)) notes!.toggle('LEFT', l.o)
    else notes!.toggle(side(l), l.k === '-' ? l.o : l.n)
  }
</script>

<svelte:window onpointerup={() => (drag = null)} onpointercancel={() => (drag = null)} />

{#if diff.note}
  <div class="empty">{diff.note}</div>
{:else if diff.binary}
  <div class="empty"><strong>Binary file</strong>There is no text to compare.</div>
{:else if lines.length === 0}
  <div class="empty"><strong>No line changes</strong>The file is empty, or only its name or mode changed.</div>
{:else}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div class="scroll" bind:this={box} bind:clientHeight={height} onscroll={(e) => (top = e.currentTarget.scrollTop)}
    onkeydown={(e) => { if (e.key === 'Escape' && pick?.picked.size) { e.stopPropagation(); pick.set(new Set()) } }}
    role="region" aria-label="Diff" tabindex="0" style:--num="{digits + 2}ch">
    <div class="content" style:height="{lines.length * LINE + 24}px" style:min-width="calc({widest + 6}ch + 2 * var(--num))">
      <div class={['window', { inking }]} style:transform="translateY({from * LINE}px)">
        {#each shown as line, i (from + i)}
          <!-- svelte-ignore a11y_no_static_element_interactions, a11y_no_noninteractive_element_interactions -->
          <div class={['line', kinds[line.k], { pickable: pick && changed(line), picked: pick?.picked.has(from + i), found: has(line) }]}
            onpointerdown={(e) => changed(line) && start(e, from + i)} onpointerenter={() => drag && extend(from + i)}>
            <span class="num">{line.o || ''}</span><span class="num">{line.n || ''}</span><span
              class="sign">{line.k === '+' ? '+' : line.k === '-' ? '−' : ''}{#if notes && line.k !== '@' && line.k !== '\\'}{const n = $derived(total(line))}<button
              class={['add-note', { has: n }]} tabindex={n ? 0 : -1} aria-label={n ? `Show ${n} ${n === 1 ? 'comment' : 'comments'}` : 'Comment on this line'}
              onclick={() => press(line)}>{n || '+'}</button>{/if}</span><span class="text">{#if line.k === '@'}{line.t}{:else}<Code text={line.t} painted={colours ? colours[from + i] : before?.get(line.t)} />{/if}</span>
            {#if pick && line.k === '@' && hunks > 1}
              <span class="acts">
                {#if pick.discard}<button onclick={() => pick!.discard!(hunkAt(from + i))}>Discard block</button>{/if}
                <button onclick={() => pick!.act(hunkAt(from + i))}>{pick.verb} block</button>
              </span>
            {/if}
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
  .pickable .num, .pickable .sign { cursor: pointer; transition: background var(--quick), color var(--quick); }
  .pickable:hover .num, .pickable:hover .sign { background: color-mix(in srgb, var(--accent), transparent 78%); }
  .picked .num, .picked .sign { background: var(--accent); color: var(--on-accent); opacity: 1; }
  .picked:hover .num, .picked:hover .sign { background: color-mix(in srgb, var(--accent), var(--bg) 12%); }
  .picked .text { box-shadow: inset 2px 0 var(--accent); }
  .acts { position: sticky; right: 14px; margin-left: auto; display: flex; gap: 14px; font: 12px/var(--code-line) var(--sans); }
  .acts button { color: var(--muted); transition: color var(--quick); }
  .acts button:hover { color: var(--accent); }
  .found .text { background: color-mix(in srgb, var(--accent), transparent 72%); border-radius: 3px; }
  .hunk { background: var(--panel); color: var(--muted); }
  .note { color: var(--muted); font-style: italic; }
</style>
