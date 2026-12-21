<!-- A row of choices with a highlight that glides between them. -->
<script lang="ts" generics="K extends string">
  let { options, value, label, onchange }:
    { options: { key: K; label: string; count?: number }[]; value: K; label: string; onchange: (key: K) => void } = $props()
  const at = $derived(options.findIndex((o) => o.key === value))
</script>

<div class="tabs" role="group" aria-label={label} style:--n={options.length}>
  <div class="thumb" style:transform="translateX({at * 100}%)"></div>
  {#each options as o (o.key)}
    <button aria-pressed={o.key === value} onclick={() => onchange(o.key)}>
      {o.label}{#if o.count !== undefined}<span class="count">{o.count.toLocaleString()}</span>{/if}
    </button>
  {/each}
</div>

<style>
  .tabs { position: relative; display: grid; grid-template-columns: repeat(var(--n), 1fr); height: 30px; padding: 2px; border-radius: 8px; background: color-mix(in srgb, var(--text), transparent 94%); }
  .thumb { position: absolute; top: 2px; bottom: 2px; left: 2px; width: calc((100% - 4px) / var(--n)); border-radius: 6px; background: color-mix(in srgb, var(--raised), var(--text) 8%); transition: transform var(--move) var(--ease); }
  button { position: relative; padding: 0 14px; border-radius: 6px; color: var(--muted); white-space: nowrap; transition: color var(--quick); }
  button:hover, button[aria-pressed="true"] { color: var(--text); }
  .count { margin-left: 6px; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
</style>
