<!-- An AI app wants to change something. Nothing happens until the user allows it. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import type { AgentAsk } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Dialog from './Dialog.svelte'
  import { agents } from './agents.svelte'

  let { ask, more }: { ask: AgentAsk; more: number } = $props()
  let always = $state(false)
  // This opens by itself, so a click meant for something else must not allow it.
  let ready = $state(false)
  onMount(() => {
    const timer = setTimeout(() => (ready = true), 700)
    return () => clearTimeout(timer)
  })
</script>

<Dialog title="{ask.client} wants to {ask.wants}" width={520} onclose={() => agents.answer(ask, false)}>
  <dl>
    <dt>Repository</dt><dd title={ask.path}>{ask.repo}</dd>
    {#each ask.facts ?? [] as f}<dt>{f.name}</dt><dd>{f.text}</dd>{/each}
  </dl>
  {#if ask.text}<pre>{ask.text}</pre>{/if}
  {#if ask.items?.length}
    <ul>{#each ask.items as item}<li>{item}</li>{/each}</ul>
  {/if}
  {#if ask.local}
    <label class="always"><input type="checkbox" bind:checked={always} />Don't ask again for {ask.repo} until Slipstream closes. Anything that reaches GitHub still asks.</label>
  {/if}
  <div class="acts">
    {#if more}<span class="muted more">{more} more waiting</span>{/if}
    <button class="btn" onclick={() => agents.answer(ask, false)}>Don't allow</button>
    <button class="btn primary" disabled={!ready} onclick={() => agents.answer(ask, true, always)}>{ask.label}</button>
  </div>
</Dialog>

<style>
  dl { display: grid; grid-template-columns: auto 1fr; gap: 6px 16px; margin: 16px 0 0; }
  dt { color: var(--muted); }
  dd { margin: 0; overflow-wrap: anywhere; }
  pre { max-height: 26vh; margin: 16px 0 0; padding: 10px 12px; overflow: auto; border-radius: 8px; background: var(--bg); border: 1px solid var(--line); font: inherit; line-height: 1.5; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  ul { max-height: 26vh; margin: 14px 0 0; padding: 0; overflow: auto; list-style: none; border: 1px solid var(--line); border-radius: 8px; }
  li { padding: 8px 12px; overflow-wrap: anywhere; }
  li + li { border-top: 1px solid var(--line); }
  .always { display: flex; align-items: flex-start; gap: 9px; margin-top: 16px; line-height: 1.45; color: var(--muted); }
  .always input { flex: none; margin: 2px 0 0; accent-color: var(--accent); }
  .acts { display: flex; align-items: center; justify-content: flex-end; gap: 8px; margin-top: 20px; }
  .more { margin-right: auto; }
</style>
