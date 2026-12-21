<!-- A file with conflicts. The user picks a side for each one, or both in the order they are clicked. -->
<script lang="ts">
  import Code from './Code.svelte'
  import { highlight, type Colours } from './highlight'
  import Icon from './Icon.svelte'
  import { appear } from './motion'
  import { store, type Conflict, type Side } from './store.svelte'

  let { path, conflict }: { path: string; conflict: Conflict } = $props()

  const names = $derived.by(() => {
    const s = store.status
    const label = conflict.theirsLabel
    if (s?.operation === 'rebase') return { ours: 'Already there', theirs: `Your commit${label ? `: ${label.replace(/^\w+ \((.*)\)$/, '$1')}` : ''}` }
    if (!s?.operation) return { ours: 'Your files', theirs: label === 'Stashed changes' ? 'The stash' : label || 'The other version' }
    return { ours: s.branch || 'This branch', theirs: s.merging || label || 'The other branch' }
  })
  const choices = $derived(store.choicesFor(path, conflict))
  const chosen = $derived(choices.filter((c) => c.length).length)
  const ready = $derived(!conflict.whole && chosen === conflict.open)
  const blocks = $derived.by(() => {
    let n = 0
    let at = 0 // each block's place among the lines sent to be coloured
    return (conflict.blocks ?? []).map((block) => {
      const start = at
      at += block.conflict ? (block.ours?.length ?? 0) + (block.theirs?.length ?? 0) : (block.before?.length ?? 0) + (block.after?.length ?? 0) + (block.hidden ? 1 : 0)
      return { block, start, n: block.conflict ? n++ : -1 }
    })
  })

  // The same shape as a diff, so that each side is read as whole code.
  const flat = $derived((conflict.blocks ?? []).flatMap((b) => {
    const as = (k: string, list: string[] | null) => (list ?? []).map((t) => ({ k, t }))
    return b.conflict ? [...as('-', b.ours), ...as('+', b.theirs)] : [...as(' ', b.before), ...(b.hidden ? [{ k: '@', t: '' }] : []), ...as(' ', b.after)]
  }))
  let colours = $state.raw<Colours>(null)
  $effect(() => {
    let current = true
    void highlight(path, flat).then((found) => { if (current) colours = found })
    return () => (current = false)
  })

  function toggle(n: number, side: Side) {
    const now = choices[n]
    store.choose(path, conflict, choices.map((c, i) => (i !== n ? c : now.includes(side) ? now.filter((s) => s !== side) : [...now, side])))
  }
  const all = (side: Side) => store.choose(path, conflict, choices.map(() => [side]))
</script>

{#snippet lines(list: string[] | null, at: number)}{#each list ?? [] as text, i}<div class="text"><Code text={text || ' '} painted={text ? colours?.[at + i] : null} /></div>{/each}{/snippet}

{#snippet side(n: number, which: Side, list: string[] | null, at: number)}
  {const place = $derived(choices[n].indexOf(which))}
  <button class={['side', which, { on: place >= 0, off: place < 0 && choices[n].length > 0 }]} aria-pressed={place >= 0} onclick={() => toggle(n, which)}>
    <span class="name"><span class="tick">{#if place >= 0}{#if choices[n].length > 1}{place + 1}{:else}<Icon name="check" size={12} />{/if}{/if}</span><span class="truncate">{names[which]}</span></span>
    <span class="code">{#if list?.length}{@render lines(list, at)}{:else}<span class="none">Nothing here</span>{/if}</span>
  </button>
{/snippet}

<div class="pane">
  <header>
    <span class="truncate path">{path}</span>
    {#if !conflict.whole && conflict.open}
      <span class="muted" transition:appear>{chosen} of {conflict.open} chosen</span>
      <button class="btn small" title="Choose this side everywhere: {names.ours}" onclick={() => all('ours')}>All top</button>
      <button class="btn small" title="Choose this side everywhere: {names.theirs}" onclick={() => all('theirs')}>All bottom</button>
    {/if}
    {#if !conflict.whole}<button class="btn primary small" disabled={!ready} onclick={() => store.resolve(path, conflict)}>Mark as resolved</button>{/if}
  </header>
  {#if conflict.whole}
    <div class="empty">
      <strong>{conflict.oursDeleted && conflict.theirsDeleted ? 'Both sides removed this file' : conflict.oursDeleted ? `${names.ours} deleted this file, ${names.theirs} changed it`
        : conflict.theirsDeleted ? `${names.theirs} deleted this file, ${names.ours} changed it` : 'Both sides changed this file'}</strong>
      {conflict.oursDeleted || conflict.theirsDeleted ? 'Choose what should happen to it.' : "It isn't text, so choose which version to keep."}
      <div class="acts">
        {#if conflict.oursDeleted || conflict.theirsDeleted}
          <button class="btn" onclick={() => store.resolveWhole(path, conflict.theirsDeleted)}>Delete it</button>
          {#if !(conflict.oursDeleted && conflict.theirsDeleted)}<button class="btn primary" onclick={() => store.resolveWhole(path, conflict.oursDeleted)}>Keep it</button>{/if}
        {:else}
          <button class="btn" onclick={() => store.resolveWhole(path, false)}>Keep {names.ours}</button>
          <button class="btn" onclick={() => store.resolveWhole(path, true)}>Keep {names.theirs}</button>
        {/if}
      </div>
    </div>
  {:else if !conflict.open}
    <div class="empty"><strong>No conflicts left in this file</strong>Mark it as resolved to carry on.</div>
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="scroll" role="region" aria-label="Conflicts" tabindex="0">
      {#each blocks as { block, start, n } (block.line + '|' + n)}
        {#if block.conflict}
          <div class="conflict" role="group" aria-label="Conflict {n + 1}">{@render side(n, 'ours', block.ours, start)}{@render side(n, 'theirs', block.theirs, start + (block.ours?.length ?? 0))}</div>
        {:else}
          <div class="same">{@render lines(block.before, start)}{#if block.hidden}<div class="gap">{block.hidden.toLocaleString()} more lines</div>{/if}{@render lines(block.after, start + (block.before?.length ?? 0) + (block.hidden ? 1 : 0))}</div>
        {/if}
      {/each}
    </div>
  {/if}
</div>

<style>
  .pane { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; height: 40px; padding: 0 8px 0 16px; display: flex; align-items: center; gap: 8px; border-bottom: 1px solid var(--line); }
  .path { flex: 1; user-select: text; }
  .small { height: 28px; padding: 0 11px; }
  .scroll { flex: 1; min-height: 0; padding: 12px 16px 24px; overflow: auto; outline: none; font: var(--code-size)/var(--code-line) var(--mono); font-variant-ligatures: var(--ligatures); }
  .text { white-space: pre-wrap; overflow-wrap: anywhere; tab-size: var(--tab); min-height: var(--code-line); }
  .same { padding: 6px 12px; color: var(--muted); }
  .gap { margin: 4px 0; font: 12px/2 var(--sans); opacity: 0.8; }
  .conflict { margin: 4px 0; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
  .side { display: block; width: 100%; padding: 8px 12px 10px; text-align: left; font: inherit; transition: background var(--quick), opacity var(--move), box-shadow var(--quick); }
  .side + .side { border-top: 1px solid var(--line); }
  .side:hover { background: color-mix(in srgb, var(--text), transparent 95%); }
  .on, .on:hover { background: var(--accent-soft); box-shadow: inset 3px 0 var(--accent); }
  .off { opacity: 0.45; }
  .off:hover { opacity: 0.8; }
  .name { margin-bottom: 4px; display: flex; align-items: center; gap: 8px; font: 500 13px/1.5 var(--sans); }
  .tick { flex: none; width: 17px; height: 17px; display: grid; place-items: center; border-radius: 5px; font-size: 11px; box-shadow: inset 0 0 0 1.5px var(--muted); transition: background var(--quick), box-shadow var(--quick); }
  .on .tick { background: var(--accent); color: var(--on-accent); box-shadow: none; }
  .code { display: block; padding-left: 25px; }
  .none { font: italic 13px var(--sans); color: var(--muted); }
  .acts { margin-top: 16px; display: flex; gap: 8px; }
</style>
