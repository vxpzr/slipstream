<!-- Appears once a new version is in place and only needs a restart. -->
<script lang="ts">
  import { slide } from 'svelte/transition'
  import Icon from './Icon.svelte'
  import { MOVE, ms } from './motion'
  import { updates } from './updates.svelte'
</script>

{#if updates.state.step === 'ready'}
  <div transition:slide={{ duration: ms(MOVE) }}>
    <button disabled={!updates.canRestart} title="Version {updates.state.version} is ready. It takes a second or two." onclick={() => updates.restart()}>
      <Icon name="fetch" />{updates.restarting ? 'Restarting' : 'Restart to update'}
    </button>
  </div>
{/if}

<style>
  div { flex: none; }
  button { width: 100%; height: 36px; margin: 5px 0; padding: 0 11px; display: flex; align-items: center; gap: 10px; border-radius: 8px; background: var(--accent-soft); color: var(--accent); font-weight: 500; transition: background var(--quick), opacity var(--quick); }
  button:hover:not(:disabled) { background: color-mix(in srgb, var(--accent), transparent 78%); }
  button:disabled { opacity: 0.6; }
</style>
