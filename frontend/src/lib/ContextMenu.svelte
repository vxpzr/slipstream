<!-- The menu for a right-click. It opens at the pointer and stays inside the window. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import Icon from './Icon.svelte'
  import type { MenuItem } from './menu'
  import { grow } from './motion'

  let { x, y, label, items, onclose }: { x: number; y: number; label: string; items: MenuItem[]; onclose: () => void } = $props()
  const width = 232
  const height = $derived(items.length * 32 + items.filter((i) => i.apart).length * 9 + 12)
  const left = $derived(Math.max(8, Math.min(x, window.innerWidth - width - 8)))
  const below = $derived(y + height + 8 <= window.innerHeight)
  const top = $derived(below ? y : Math.max(8, y - height))
  let panel: HTMLDivElement

  onMount(() => {
    const before = document.activeElement as HTMLElement | null
    panel.focus()
    return () => { if (!document.activeElement || document.activeElement === document.body || panel?.contains(document.activeElement)) before?.focus() }
  })

  function onkeydown(e: KeyboardEvent) {
    const stops = [...panel.querySelectorAll<HTMLElement>('button:not(:disabled)')]
    const at = stops.indexOf(document.activeElement as HTMLElement)
    const next = { ArrowDown: at + 1, ArrowUp: at < 0 ? stops.length - 1 : at - 1, Home: 0, End: stops.length - 1 }[e.key]
    if (e.key === 'Escape' || e.key === 'Tab') onclose()
    else if (next !== undefined) stops[(next + stops.length) % stops.length]?.focus()
    else if (e.key !== 'Enter' && e.key !== ' ') return
    else return e.stopPropagation()
    e.preventDefault()
    e.stopPropagation()
  }
</script>

<svelte:window onpointerdown={(e) => { if (!panel.contains(e.target as Node)) onclose() }} onblur={onclose} onresize={onclose} />

<div class="panel" bind:this={panel} role="menu" aria-label={label} tabindex="-1" {onkeydown} oncontextmenu={(e) => e.preventDefault()}
  style:left="{left}px" style:top="{top}px" style:width="{width}px" style:transform-origin="{x - left}px {below ? 0 : height}px" transition:grow>
  {#each items as item}
    {#if item.apart}<div class="line"></div>{/if}
    <button role="menuitem" disabled={item.disabled} onclick={() => { onclose(); item.run() }}><Icon name={item.icon} /><span class="truncate">{item.label}</span></button>
  {/each}
</div>

<style>
  .panel { position: fixed; z-index: 45; padding: 5px; background: var(--raised); border: 1px solid var(--line); border-radius: 10px; box-shadow: var(--shadow); outline: none; }
  button { width: 100%; height: 32px; padding: 0 10px; display: flex; align-items: center; gap: 10px; border-radius: 6px; text-align: left; transition: background var(--quick), opacity var(--quick); }
  button :global(svg) { color: var(--muted); }
  button:hover:not(:disabled), button:focus-visible { background: var(--line); outline: none; }
  button:disabled { opacity: 0.45; }
  .line { height: 1px; margin: 4px 0; background: var(--line); }
</style>
