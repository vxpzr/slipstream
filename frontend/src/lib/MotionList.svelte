<!--
  A virtualised list whose rows are placed with transforms. When an item's
  position changes its row glides there, even mid-flight, and so does the highlight.
-->
<script lang="ts" module>
  export type Row = { key: string; height: number; header?: boolean }
</script>

<script lang="ts" generics="T extends Row">
  import { tick, untrack, type Snippet } from 'svelte'
  import { appear, ms, setRapid } from './motion'

  let { items, selected, label, row, onselect, onactivate, onend, anchored = false, focusable = true }: {
    items: T[]
    selected: string | null
    label: string
    row: Snippet<[T, boolean]>
    onselect: (item: T) => void
    onactivate?: (item: T) => void
    onend?: () => void
    /** Hold the reader's place when rows are added above it. */
    anchored?: boolean
    focusable?: boolean
  } = $props()

  const uid = $props.id()
  const rowId = (key: string) => `${uid}-${encodeURIComponent(key)}` // IDs in aria-owns cannot hold spaces
  const OVERSCAN = 200
  let box: HTMLDivElement
  let top = $state(0)
  let height = $state(0)
  let still = $state(false)
  let scrolledAt = 0

  const tops = $derived.by(() => {
    const out = new Array<number>(items.length + 1)
    out[0] = 0
    for (let i = 0; i < items.length; i++) out[i + 1] = out[i] + items[i].height
    return out
  })
  const total = $derived(tops[items.length])

  function indexAt(y: number) {
    let lo = 0
    let hi = items.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      if (tops[mid + 1] <= y) lo = mid + 1
      else hi = mid
    }
    return lo
  }

  const visible = $derived.by(() => {
    const from = indexAt(Math.max(0, top - OVERSCAN))
    const to = Math.min(items.length, indexAt(top + height + OVERSCAN) + 1)
    return items.slice(from, to).map((item, i) => ({ item, y: tops[from + i] }))
  })
  // Moving an element in the DOM cancels its transition, so elements stay in key
  // order, whatever order they are shown in. aria-owns gives the real order.
  const placed = $derived([...visible].sort((a, b) => (a.item.key < b.item.key ? -1 : 1)))
  const selectedIndex = $derived(items.findIndex((i) => i.key === selected))

  let place: { key: string; offset: number } | null = null
  $effect(() => {
    void items
    untrack(() => {
      if (anchored && place && box.scrollTop > 0) {
        const i = items.findIndex((it) => it.key === place!.key)
        const want = i < 0 ? box.scrollTop : tops[i] + place.offset
        if (Math.abs(want - box.scrollTop) > 1) {
          still = true
          void tick().then(() => {
            box.scrollTop = want
            requestAnimationFrame(() => requestAnimationFrame(() => (still = false)))
          })
        }
      }
    })
  })

  function onscroll() {
    top = box.scrollTop
    scrolledAt = performance.now()
    const i = indexAt(top)
    place = items[i] ? { key: items[i].key, offset: top - tops[i] } : null
    if (top + height > total - 600) onend?.()
  }

  // Rows that scroll into view are not new, so they should not fade in.
  const fade = () => ({ duration: performance.now() - scrolledAt < 150 ? 0 : 160 })

  export function move(delta: number) {
    let i = selectedIndex
    do i += delta
    while (items[i]?.header)
    if (selectedIndex < 0) i = items.findIndex((it) => !it.header)
    if (!items[i]) return
    onselect(items[i])
    reveal(i)
  }

  export function activate() {
    if (items[selectedIndex]) onactivate?.(items[selectedIndex])
  }

  /** Scrolls to a row, unless it can be seen already. */
  export function show(key: string) {
    const i = items.findIndex((it) => it.key === key)
    if (i < 0 || (tops[i] >= box.scrollTop && tops[i + 1] <= box.scrollTop + box.clientHeight)) return
    box.scrollTo({ top: tops[i] - box.clientHeight / 3, behavior: ms(1) ? 'smooth' : 'auto' })
  }

  function reveal(i: number) {
    const before = i > 0 && items[i - 1].header ? tops[i - 1] : tops[i]
    if (before < box.scrollTop) box.scrollTop = before
    else if (tops[i + 1] > box.scrollTop + height) box.scrollTop = tops[i + 1] - height
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.target !== box) return
    setRapid(e.repeat)
    if (e.key === 'ArrowDown') move(1)
    else if (e.key === 'ArrowUp') move(-1)
    else if (e.key === 'Enter' || e.key === ' ') activate()
    else return
    e.preventDefault()
  }
</script>

<div class={["box", { still }]} bind:this={box} bind:clientHeight={height} {onscroll} {onkeydown}
  onkeyup={() => setRapid(false)} onblur={() => setRapid(false)}
  role="listbox" aria-label={label} tabindex={focusable ? 0 : -1}
  aria-activedescendant={selectedIndex >= 0 ? rowId(selected!) : undefined}>
  <div class="content" role="presentation" aria-owns={visible.map((v) => rowId(v.item.key)).join(' ')} style:height="{total}px">
    {#if selectedIndex >= 0}
      <div class="highlight" transition:appear style:height="{items[selectedIndex].height}px"
        style:transform="translateY({tops[selectedIndex]}px)"></div>
    {/if}
    {#each placed as { item, y } (item.key)}
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <div class="row" id={rowId(item.key)} transition:appear={fade()}
        style:height="{item.height}px" style:transform="translateY({y}px)"
        role={item.header ? 'presentation' : 'option'} aria-selected={item.header ? undefined : item.key === selected}
        tabindex="-1" onclick={() => !item.header && onselect(item)}>
        {@render row(item, item.key === selected)}
      </div>
    {/each}
  </div>
</div>

<style>
  .box { height: 100%; overflow: hidden auto; overflow-anchor: none; outline: none; }
  .content { position: relative; }
  .row, .highlight { position: absolute; inset: 0 0 auto; transition: transform var(--move) var(--ease); }
  .highlight {
    left: 6px; right: 6px; border-radius: 7px;
    background: color-mix(in srgb, var(--text), transparent 91%);
    transition: transform var(--move) var(--ease), background var(--quick);
  }
  .box:focus .highlight, .box:focus-within .highlight { background: var(--accent-soft); }
  .box:focus-visible .highlight { box-shadow: inset 0 0 0 1px var(--accent); }
  .row { outline: none; }
  .still .row, .still .highlight { transition: none; }
</style>
