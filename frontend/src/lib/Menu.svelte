<!-- A button with a panel that grows out of it. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import { grow } from './motion'

  let { icon: name, title, label, children }:
    { icon: IconName; title: string; label: string; children: Snippet<[() => void]> } = $props()
  let open = $state(false)
  let root: HTMLDivElement
  let trigger: HTMLButtonElement

  function close() {
    if (root.contains(document.activeElement)) trigger.focus()
    open = false
  }
</script>

<svelte:window onpointerdown={(e) => { if (open && !root.contains(e.target as Node)) open = false }} />

<div class="menu" bind:this={root} role="presentation"
  onkeydown={(e) => { if (open && e.key === 'Escape') { e.stopPropagation(); close() } }}>
  <button class={["trigger", { open }]} bind:this={trigger} onclick={() => (open = !open)} aria-expanded={open} aria-label="{title}: {label}">
    <Icon {name} />
    <span class="truncate">{label}</span>
    <span class="chevron"><Icon name="chevron" size={14} /></span>
  </button>
  {#if open}
    <div class="panel" transition:grow>{@render children(close)}</div>
  {/if}
</div>

<style>
  .menu { position: relative; min-width: 0; max-width: 280px; }
  .trigger {
    display: flex; align-items: center; gap: 8px; height: 32px; max-width: 100%; padding: 0 10px; border-radius: 7px;
    transition: background var(--quick);
  }
  .trigger:hover, .trigger.open { background: var(--raised); }
  .chevron { color: var(--muted); transition: transform var(--move) var(--ease); }
  .open .chevron { transform: rotate(180deg); }
  .panel {
    position: absolute; z-index: 20; top: 38px; left: 0; width: 320px; transform-origin: 20px 0;
    background: var(--raised); border: 1px solid var(--line); border-radius: 10px; box-shadow: var(--shadow); overflow: hidden;
  }
</style>
