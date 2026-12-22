<!-- Shows an update as it arrives, then a button for the restart that finishes it. -->
<script lang="ts">
  import { slide } from 'svelte/transition'
  import Icon from './Icon.svelte'
  import Progress from './Progress.svelte'
  import Swap from './Swap.svelte'
  import { MOVE, ms } from './motion'
  import { updates } from './updates.svelte'

  const step = $derived(updates.state.step)
  const shown = $derived(updates.arriving ? 'card' : step === 'ready' || step === 'available' ? step : '')
</script>

{#if shown}
  <div class="update" transition:slide={{ duration: ms(MOVE) }}>
    <Swap value={shown} id={(s) => s}>
      {#snippet children(s)}
        {#if s === 'card'}
          <div class="card">
            <div class="line"><strong>{updates.doing}</strong><span class="muted">{step === 'downloading' ? `${updates.state.percent}%` : ''}</span></div>
            <Progress percent={updates.state.percent} waiting={step !== 'downloading'} label={updates.doing} />
          </div>
        {:else if s === 'ready'}
          <button disabled={!updates.canRestart} title="Version {updates.state.version} is ready. It takes a second or two." onclick={() => updates.restart()}>
            <Icon name="fetch" />Restart to update
          </button>
        {:else}
          <button title="See version {updates.state.version} on GitHub" onclick={() => updates.notes()}><Icon name="external" />Version {updates.state.version} is out</button>
        {/if}
      {/snippet}
    </Swap>
  </div>
{/if}

<style>
  .update { flex: none; height: 46px; padding: 4px 0; }
  .card { height: 38px; padding: 4px 11px 0; }
  .line { display: flex; justify-content: space-between; margin-bottom: 7px; font-size: 12px; font-variant-numeric: tabular-nums; }
  strong { font-weight: 500; }
  button { width: 100%; height: 38px; padding: 0 11px; display: flex; align-items: center; gap: 10px; border-radius: 8px; background: var(--accent-soft); color: var(--accent); font-weight: 500; transition: background var(--quick), opacity var(--quick); }
  button:hover:not(:disabled) { background: color-mix(in srgb, var(--accent), transparent 78%); }
  button:disabled { opacity: 0.6; }
</style>
