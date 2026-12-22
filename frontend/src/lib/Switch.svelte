<script lang="ts">
  let { label, on, onchange, disabled = false }: { label: string; on: boolean; onchange: (on: boolean) => void; disabled?: boolean } = $props()
</script>

<button class={{ on }} role="switch" aria-checked={on} aria-label={label} {disabled} onclick={() => onchange(!on)}><span></span></button>

<style>
  button { flex: none; width: 38px; height: 22px; padding: 3px; border-radius: 11px; background: color-mix(in srgb, var(--text), transparent 80%); transition: background var(--move), opacity var(--quick); }
  button:disabled { opacity: 0.6; }
  button:focus-visible { outline-offset: 2px; }
  span { display: block; width: 16px; height: 16px; border-radius: 50%; background: var(--text); transition: transform var(--move) var(--ease), background var(--move); }
  .on { background: var(--accent); }
  .on span { transform: translateX(16px); background: var(--on-accent); }
</style>
