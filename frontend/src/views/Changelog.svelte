<!-- What changed in each version. It opens by itself after every update. -->
<script lang="ts">
  import { onDestroy } from 'svelte'
  import { AboutService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Changes } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import { appear } from '../lib/motion'
  import { store } from '../lib/store.svelte'
  import { updates } from '../lib/updates.svelte'

  let all = $state.raw<Changes[]>([])
  const updated = updates.updatedFrom
  const coming = $derived(updates.coming)
  /** Whether a newer version is waiting. */
  const out = $derived(updates.state.step === 'ready' || updates.state.step === 'available')
  const isNew = (v: Changes) => !!updated && v.version.localeCompare(updated, undefined, { numeric: true }) > 0
  const day = (date: string) => new Date(`${date}T12:00`).toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' })

  void AboutService.Changes().then((c) => (all = c ?? []), (e) => store.fail(e))
  onDestroy(() => updates.seen())
</script>

{#snippet words(text: string)}
  {#each text.split(/(`[^`]+`|\*\*[^*]+\*\*)/) as part}
    {#if part.startsWith('`')}<code>{part.slice(1, -1)}</code>{:else if part.startsWith('**')}<strong>{part.slice(2, -2)}</strong>{:else}{part}{/if}
  {/each}
{/snippet}

{#snippet version(v: Changes, tag: string)}
  <section aria-label="Version {v.version}">
    <div class="side">
      <h2>{v.version}{#if tag}<span class="tag">{tag}</span>{/if}</h2>
      {#if v.date}<time datetime={v.date}>{day(v.date)}</time>{/if}
    </div>
    <div class="groups">
      {#each v.groups ?? [] as g}
        <h3 class={g.name.toLowerCase()}>{g.name}</h3>
        <ul>{#each g.notes ?? [] as note}<li>{@render words(note)}</li>{/each}</ul>
      {/each}
    </div>
  </section>
{/snippet}

<div class="view">
  <header>
    <div>
      <h1>{updated ? `Slipstream is now version ${all[0]?.version ?? ''}` : 'Changelog'}</h1>
      <p>{updated ? "Here's what changed." : out ? updates.words : 'What changed in each version of Slipstream.'}</p>
    </div>
    <div class="acts">
      {#if updates.state.step === 'ready'}<button class="btn primary" disabled={!updates.canRestart} onclick={() => updates.restart()}>Restart to update</button>
      {:else if out}<button class="btn primary" onclick={() => store.browse(updates.page)}>Download from GitHub</button>{/if}
      {#if store.repo}<button class={['btn', { primary: !out }]} onclick={() => updates.leave()}>Done</button>{/if}
    </div>
  </header>
  {#if all.length}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="scroll" role="region" aria-label="Versions" tabindex="0" in:appear>
      <div class="column">
        {#each coming as v (v.version)}{@render version(v, 'Not installed yet')}{/each}
        {#each all as v (v.version)}{@render version(v, isNew(v) ? 'New' : '')}{/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .view { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; padding: 20px 32px; display: flex; align-items: center; justify-content: space-between; gap: 24px; border-bottom: 1px solid var(--line); }
  h1 { margin: 0; font-size: 18px; font-weight: 600; }
  p { margin: 3px 0 0; color: var(--muted); }
  .acts { flex: none; display: flex; gap: 8px; }
  .scroll { flex: 1; min-height: 0; overflow: auto; outline: none; }
  .column { max-width: 900px; padding: 0 32px 48px; user-select: text; }
  section { display: grid; grid-template-columns: 170px minmax(0, 1fr); gap: 32px; padding: 32px 0; }
  section + section { border-top: 1px solid var(--line); }
  .side { position: sticky; top: 32px; align-self: start; }
  h2 { margin: 0; font-size: 22px; line-height: 1.2; font-weight: 600; font-variant-numeric: tabular-nums; }
  .tag { display: inline-block; margin-left: 10px; padding: 2px 9px; border-radius: 10px; font-size: 12px; line-height: 1.4; font-weight: 500; vertical-align: 4px; white-space: nowrap; color: var(--accent); background: var(--accent-soft); }
  time { display: block; margin-top: 5px; color: var(--muted); }
  h3 { margin: 28px 0 10px; font-size: 13px; font-weight: 600; color: var(--muted); }
  h3:first-child { margin-top: 4px; }
  .added { color: var(--add); }
  .changed { color: var(--warn); }
  .fixed { color: var(--c-f); }
  .removed { color: var(--del); }
  ul { margin: 0; padding: 0 0 0 18px; display: grid; gap: 9px; }
  li { padding-left: 4px; font-size: 14px; line-height: 1.5; }
  li::marker { color: var(--muted); }
  strong { font-weight: 600; }
  code { padding: 1px 5px; border-radius: 4px; font: 12.5px var(--mono); background: color-mix(in srgb, var(--text), transparent 90%); }
</style>
