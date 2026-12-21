<!-- The conversation about one line of a pull request, with a box to add to it. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import Avatar from './Avatar.svelte'
  import Prose from './Prose.svelte'
  import { keys } from './keys.svelte'
  import { MOVE, appear } from './motion'
  import type { Pulls, Spot } from './pulls.svelte'
  import { ago } from './time'

  let { pulls, number, spot, onclose }: { pulls: Pulls; number: number; spot: Spot; onclose: () => void } = $props()

  let box: HTMLTextAreaElement
  const key = $derived(pulls.spotKey(number, spot))
  const threads = $derived(pulls.threadsAt(number, spot))
  const text = $derived(pulls.draft(key).text)
  const ready = $derived(!pulls.busy && text.trim() !== '')
  const label = $derived(threads.length ? 'Reply' : 'Comment')

  onMount(() => box.focus({ preventScroll: true }))

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onclose()
    } else if (keys.matches(e, 'submit')) {
      e.preventDefault()
      if (ready) void pulls.sendLine(number, spot)
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="thread" aria-label="Line {spot.line}" {onkeydown}>
  {#if threads.length}
    <div class="past">
      {#each threads as t (t.id)}
        {#if t.resolved}<span class="muted">Resolved</span>{/if}
        {#each t.comments ?? [] as c, i (i)}
          <div in:appear={{ duration: MOVE }}>
            <div class="who"><Avatar login={c.author.login} src={c.author.avatar} size={20} /><strong>{c.author.login}</strong><span class="muted">{ago(String(c.time))}</span></div>
            <Prose html={c.body} />
          </div>
        {/each}
      {/each}
    </div>
  {/if}
  <textarea class="field" rows="3" bind:this={box} value={text} readonly={pulls.busy} placeholder="{label} on line {spot.line}" aria-label="{label} on line {spot.line}"
    oninput={(e) => pulls.setDraft(key, { text: e.currentTarget.value })}></textarea>
  <div class="foot">
    <button class="btn" onclick={onclose}>Close</button>
    <button class="btn primary" disabled={!ready} title={keys.label('submit')} onclick={() => pulls.sendLine(number, spot)}>{pulls.busy ? 'Sending' : label}</button>
  </div>
</section>

<style>
  .thread { padding: 12px; border: 1px solid var(--line); border-radius: 10px; background: var(--raised); box-shadow: var(--shadow); font: 13px/1.45 var(--sans); font-variant-ligatures: normal; }
  .past { max-height: 260px; margin-bottom: 10px; overflow: auto; display: flex; flex-direction: column; gap: 12px; }
  .who { display: flex; align-items: center; gap: 8px; margin-bottom: 4px; }
  strong { font-weight: 600; }
  textarea { display: block; resize: none; }
  .foot { margin-top: 10px; display: flex; justify-content: flex-end; gap: 8px; }
</style>
