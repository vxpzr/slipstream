<script lang="ts">
  import { flip } from 'svelte/animate'
  import Icon from './Icon.svelte'
  import { MOVE, appear, drift, ms } from './motion'
  import { store } from './store.svelte'
</script>

<div class="toasts" role="status" aria-live="polite">
  {#each store.toasts as t (t.id)}
    <div class={["toast", { error: t.error }]} in:drift={{ y: 16 }} out:appear={{ duration: 140 }} animate:flip={{ duration: ms(MOVE) }}>
      <span class="text">{t.text}</span>
      {#if t.action}
        <button class="action" onclick={() => { store.dismiss(t.id); t.action!.run() }}>{t.action.label}</button>
      {/if}
      <button class="x" aria-label="Dismiss" onclick={() => store.dismiss(t.id)}><Icon name="close" size={14} /></button>
    </div>
  {/each}
</div>

<style>
  .toasts { position: fixed; z-index: 50; right: 16px; bottom: 16px; width: 360px; display: flex; flex-direction: column; gap: 8px; pointer-events: none; }
  .toast { pointer-events: auto; display: flex; align-items: flex-start; gap: 12px; padding: 11px 12px 11px 14px; background: var(--raised); border: 1px solid var(--line); border-radius: 9px; box-shadow: var(--shadow); }
  .error { border-color: color-mix(in srgb, var(--del), transparent 45%); }
  .text { flex: 1; min-width: 0; max-height: 160px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .action { color: var(--accent); font-weight: 600; }
  .x { color: var(--muted); margin-top: 2px; }
</style>
