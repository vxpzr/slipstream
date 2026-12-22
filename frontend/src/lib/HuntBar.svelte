<!-- Asks whether the commit being tested works, and shows the culprit once it is found. -->
<script lang="ts">
  import Icon from './Icon.svelte'
  import Swap from './Swap.svelte'
  import { count, hunt, tests } from './hunt.svelte'
  import { store } from './store.svelte'
  import { ago } from './time'

  const b = $derived(hunt.now)
  const more = $derived(b?.left ? Math.max(1, tests(b.left)) : 0)
  const done = $derived(!b ? 0 : hunt.over ? 100 : (b.answers / Math.max(1, b.answers + more)) * 100)
  const home = $derived(/^[0-9a-f]{40,64}$/.test(b?.from ?? '') ? b!.from.slice(0, 7) : (b?.from ?? ''))
</script>

{#if b}
  <div class="row">
    <div class="words" role="status">
      <Swap value={b} id={(v) => v.found?.hash ?? v.testing?.hash ?? 'suspects'} y={6}>
        {#snippet children(v)}
          {#if v.found}
            <div class="line"><strong>Found it</strong><button class="link truncate" onclick={() => store.showCommit(v.found!.hash)}>{v.found.subject}</button></div>
            <div class="muted truncate">{v.found.author} committed it {ago(v.found.time)}. Everything before it worked.</div>
          {:else if v.suspects?.length}
            <div class="line"><strong>It’s one of {v.left} commits</strong></div>
            <div class="muted truncate">The ones between them couldn’t be tested. They are the bright ones in History.</div>
          {:else if v.testing}
            <div class="line"><strong>Does it work here?</strong><button class="link truncate" onclick={() => store.showCommit(v.testing!.hash)}>{v.testing.subject}</button></div>
            <div class="muted truncate">Your files are as they were {ago(v.testing.time)}. {v.left ? `${count(v.left, 'commit')} left, about ${count(Math.max(1, tests(v.left)), 'more test')}.` : 'Say so for one that works and one that doesn’t.'}</div>
          {/if}
        {/snippet}
      </Swap>
    </div>
    {#if b.answers}<button class="back" aria-label="Take back the last answer" title="Take back the last answer" disabled={hunt.busy} onclick={() => hunt.undo()}><Icon name="undo" /></button>{/if}
    {#if hunt.over}
      {#if b.found}<button class="btn" disabled={hunt.busy} onclick={() => hunt.finish(b.found)}>Go back and revert it</button>
      {:else if store.view !== 'history'}<button class="btn" onclick={() => { store.tab = 'commits'; store.view = 'history' }}>Show them</button>{/if}
      <button class="btn primary" disabled={hunt.busy} onclick={() => hunt.finish()}><span class="truncate home">Go back to {home}</span></button>
    {:else}
      <button class="btn" disabled={hunt.busy} onclick={() => (b.answers ? (store.stopping = true) : hunt.finish())}>Stop</button>
      <button class="btn" disabled={hunt.busy} title="Skip this commit, for example because it doesn’t build" onclick={() => hunt.answer('skip')}>Can’t tell</button>
      <button class="btn bad" disabled={hunt.busy} onclick={() => hunt.answer('bad')}>It’s broken</button>
      <button class="btn good" disabled={hunt.busy} onclick={() => hunt.answer('good')}>It works</button>
    {/if}
  </div>
  <div class="track"><div style:transform="scaleX({done / 100})"></div></div>
{/if}

<style>
  .row { height: 62px; padding: 0 12px 0 16px; display: flex; align-items: center; gap: 8px; white-space: nowrap; }
  .words { flex: 1; min-width: 0; height: 42px; margin-right: 8px; line-height: 21px; }
  .line { display: flex; gap: 10px; }
  strong { flex: none; font-weight: 600; }
  .link { min-width: 0; color: var(--accent); }
  .link:hover { text-decoration: underline; }
  .back { flex: none; width: 32px; height: 32px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .back:hover:not(:disabled) { background: var(--accent-soft); color: var(--text); }
  .btn { flex: none; }
  .home { max-width: 210px; }
  .good { color: var(--add); }
  .bad { color: var(--del); }
  .track { height: 2px; background: var(--line); }
  .track div { height: 100%; background: var(--accent); transform-origin: 0 0; transition: transform 320ms var(--ease); }
</style>
