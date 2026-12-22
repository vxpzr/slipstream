<!-- One row's piece of the branch graph. The rows above and below carry the lines on. -->
<script lang="ts" module>
  const STEP = 12
  const MOST = 8 // columns; any further ones share the last, so that the words keep their room
</script>

<script lang="ts">
  import type { Spot } from './graph'

  let { spot, height }: { spot: Spot; height: number } = $props()
  const x = (lane: number) => Math.min(lane, MOST - 1) * STEP + STEP / 2 + 1
  const middle = $derived(height / 2)
  const width = $derived(Math.min(spot.width, MOST) * STEP + 2)

  function path(part: string, from: number, to: number) {
    const [a, b] = [x(from), x(to)]
    if (part === 'past') return `M${a} 0V${height}`
    const [top, end] = part === 'in' ? [0, middle] : [middle, height]
    const bend = (top + end) / 2
    return a === b ? `M${a} ${top}V${end}` : `M${a} ${top}C${a} ${bend} ${b} ${bend} ${b} ${end}`
  }
</script>

<svg {width} {height} viewBox="0 0 {width} {height}" aria-hidden="true">
  {#each spot.lines as l}<path d={path(l.part, l.from, l.to)} class="g{l.color % 7}" />{/each}
  {#if spot.head}<circle class="ring g{spot.color % 7}" cx={x(spot.lane)} cy={middle} r="6" />{/if}
  <circle class={['dot', `g${spot.color % 7}`, { merge: spot.merge }]} cx={x(spot.lane)} cy={middle} r={spot.merge ? 3 : 3.5} />
</svg>

<style>
  svg { flex: none; display: block; }
  path { fill: none; stroke: var(--c); stroke-width: 1.75; }
  circle { stroke: var(--c); }
  .dot { fill: var(--c); stroke-width: 1.75; }
  .merge { fill: var(--bg); }
  .ring { fill: var(--bg); stroke-width: 1.5; }
</style>
