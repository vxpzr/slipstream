<!-- Commits that have not been pushed, to drag into a better order, combine and rename. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import Icon from './Icon.svelte'
  import Swap from './Swap.svelte'
  import { MOVE, appear, ms } from './motion'
  import { store } from './store.svelte'
  import { tidy, type Group } from './tidy.svelte'
  import { ago } from './time'

  const ROW = 54
  const uid = $props.id()
  let box = $state<HTMLDivElement | null>(null)
  /** The commit being dragged, and what letting go would do. */
  let drag = $state.raw<{ group: Group; y: number; grip: number; to: { at: number } | { onto: string } | null } | null>(null)
  let press: { id: string; x: number; y: number; grip: number } | null = null

  $effect(() => {
    void store.repo
    void store.status
    untrack(() => void tidy.load())
  })

  const index = $derived(tidy.groups.findIndex((g) => g.id === tidy.picked))
  // In a steady order, because moving an element in the page would cut its glide short.
  const rows = $derived(tidy.groups.map((group, i) => ({ group, i })).sort((a, b) => (a.group.id < b.group.id ? -1 : 1)))
  const count = (n: number) => `${n} commits`

  function down(e: PointerEvent, g: Group, i: number) {
    if (e.button !== 0 || tidy.saving) return
    tidy.picked = g.id
    press = { id: g.id, x: e.clientX, y: e.clientY, grip: place(e) - i * ROW }
    box!.setPointerCapture(e.pointerId)
  }

  const place = (e: PointerEvent) => e.clientY - box!.getBoundingClientRect().top + box!.scrollTop

  function move(e: PointerEvent) {
    if (!press || (!drag && Math.hypot(e.clientX - press.x, e.clientY - press.y) < 5)) return
    const group = tidy.groups.find((g) => g.id === press!.id)
    if (!group) return cancel()
    const { top, bottom } = box!.getBoundingClientRect()
    if (e.clientY < top + 30) box!.scrollTop -= 10
    else if (e.clientY > bottom - 30) box!.scrollTop += 10

    const y = place(e)
    const from = tidy.groups.indexOf(group)
    const row = Math.min(Math.max(Math.floor(y / ROW), 0), tidy.groups.length - 1)
    const part = y / ROW - row
    // The edges of a row mean "between", and its middle means "onto".
    const at = part < 0.28 ? row : part > 0.72 ? row + 1 : -1
    let to: NonNullable<typeof drag>['to'] = null
    if (at < 0) to = row === from ? null : { onto: tidy.groups[row].id }
    else if (at !== from && at !== from + 1) to = { at }
    drag = { group, y: Math.min(Math.max(y - press.grip, -10), tidy.groups.length * ROW - ROW + 10), grip: press.grip, to }
  }

  function up() {
    const done = drag
    cancel()
    if (!done?.to) return
    if ('at' in done.to) tidy.move(done.group.id, done.to.at)
    else tidy.combine(done.group.id, done.to.onto)
  }

  function cancel() {
    press = drag = null
  }

  function onkeydown(e: KeyboardEvent) {
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (e.key === 'Escape' && press) cancel()
    else if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'z') tidy.undo()
    else if (step && e.altKey) shift(step)
    else if (step && tidy.groups[index + step]) {
      tidy.picked = tidy.groups[index + step].id
      show(index)
    } else return
    e.preventDefault()
    e.stopPropagation()
  }

  function shift(step: number) {
    if (!tidy.groups[index + step]) return
    tidy.move(tidy.picked, step > 0 ? index + 2 : index - 1)
    show(index)
  }

  function show(i: number) {
    if (!box) return
    if (i * ROW < box.scrollTop) box.scrollTop = i * ROW
    else if ((i + 1) * ROW > box.scrollTop + box.clientHeight) box.scrollTop = (i + 1) * ROW - box.clientHeight
  }

  const aim = $derived.by(() => {
    if (!drag) return ''
    if (!drag.to) return 'Drag it somewhere else'
    if ('at' in drag.to) return 'Move it here'
    const { onto } = drag.to
    return `Combine with “${tidy.groups.find((g) => g.id === onto)?.summary}”`
  })

  const status = $derived.by(() => {
    const { problem } = tidy
    if (problem) {
      const subject = tidy.commits.find((c) => c.hash === problem.commit)?.subject ?? ''
      const [file, ...more] = problem.files ?? []
      return file
        ? `“${subject}” doesn't fit there. It changes the same part of ${file}${more.length ? ` and ${more.length} more` : ''} as another commit.`
        : 'That order would leave you with different files.'
    }
    if (tidy.saving) return 'Saving…'
    if (tidy.unnamed) return 'Every commit needs a summary.'
    if (tidy.changed) return 'Nothing changes until you save.'
    return 'Drag a commit to move it, or drop it onto another to combine them.'
  })
</script>

{#snippet words(g: Group, hint = '')}
  <span class="grip"><Icon name="grip" /></span>
  <div class="text">
    <div class="truncate title">{g.summary || 'No summary'}</div>
    <div class="muted truncate">{hint ? hint : g.commits.length > 1 ? `${count(g.commits.length)} combined` : `${g.commits[0].author}, ${ago(g.commits[0].time)}`}</div>
  </div>
  {#if g.commits.length > 1 && !hint}
    <button class="apart" tabindex="-1" transition:appear aria-label="Separate {g.summary}" title="Separate these commits again" disabled={tidy.saving}
      onpointerdown={(e) => e.stopPropagation()} onclick={() => tidy.takeApart(g.id)}><Icon name="split" /></button>
  {/if}
{/snippet}

{#if tidy.repo !== store.repo?.path}
  <div></div>
{:else if !tidy.groups.length}
  <div class="empty"><strong>Nothing to tidy</strong>Commits you haven't pushed show up here, so you can reorder, combine and rename them.</div>
{:else}
  <div class="view">
    <section class="side">
      <div class={['box', { dragging: drag }]} bind:this={box} role="listbox" aria-label="Commits to tidy" tabindex="0" aria-activedescendant="{uid}-{tidy.picked}"
        {onkeydown} onpointermove={move} onpointerup={up} onpointercancel={cancel}>
        <div class="content" style:height="{tidy.groups.length * ROW}px">
          {#if index >= 0}<div class="highlight" style:transform="translateY({index * ROW}px)"></div>{/if}
          {#each rows as { group, i } (group.id)}
            <div class={['row', { lifted: drag?.group.id === group.id, onto: drag?.to && 'onto' in drag.to && drag.to.onto === group.id, clash: group.commits.some((c) => c.hash === tidy.problem?.commit) }]}
              id="{uid}-{group.id}" role="option" aria-selected={group.id === tidy.picked} tabindex="-1" transition:appear={{ duration: 160 }}
              style:transform="translateY({i * ROW}px)" onpointerdown={(e) => down(e, group, i)}>{@render words(group)}</div>
          {/each}
          {#if drag?.to && 'at' in drag.to}<div class="gap" transition:appear style:transform="translateY({drag.to.at * ROW}px)"></div>{/if}
          {#if drag}<div class="row ghost" out:appear={{ duration: 160 }} style:transform="translateY({drag.y}px)">{@render words(drag.group, aim)}</div>{/if}
        </div>
      </div>
      <div class="foot">
        <p class={{ bad: tidy.problem }} role="status">{status}</p>
        <div class="acts">
          <button class="btn" aria-label="Undo the last step" title="Undo the last step" disabled={!tidy.past.length || tidy.saving} onclick={() => tidy.undo()}><Icon name="undo" /></button>
          <button class="btn" disabled={!tidy.changed || tidy.saving} onclick={() => tidy.reset()}>Start over</button>
          <button class="btn primary" disabled={!tidy.canSave} onclick={() => tidy.save()}>Save</button>
        </div>
      </div>
    </section>
    <section class="detail">
      <Swap value={tidy.group} id={(g) => g?.id ?? ''} duration={140}>
        {#snippet children(g)}
          {#if g}
            <div class="scroll"><div class="column">
              <label for="{uid}-s">Summary</label>
              <input id="{uid}-s" class="field" value={g.summary} disabled={tidy.saving} oninput={(e) => tidy.rename(g.id, { summary: e.currentTarget.value })} />
              <label for="{uid}-b">Description</label>
              <textarea id="{uid}-b" class="field" rows="6" placeholder="Optional" value={g.body} disabled={tidy.saving} oninput={(e) => tidy.rename(g.id, { body: e.currentTarget.value })}></textarea>
              <div class="tools">
                <button class="btn" disabled={index <= 0} title="Alt+↑" onclick={() => shift(-1)}>Move up</button>
                <button class="btn" disabled={index < 0 || index >= tidy.groups.length - 1} title="Alt+↓" onclick={() => shift(1)}>Move down</button>
                <button class="btn" disabled={index < 0 || index >= tidy.groups.length - 1} onclick={() => tidy.combine(g.id, tidy.groups[index + 1].id)}>Combine with the one below</button>
              </div>
              {#if g.commits.length > 1}
                <div transition:slide={{ duration: ms(MOVE) }}>
                  <h2>Combined from</h2>
                  <ul>{#each g.commits.toReversed() as c (c.hash)}<li><span class="hash">{c.hash.slice(0, 7)}</span><span class="truncate">{c.subject}</span>
                    <button disabled={tidy.saving} aria-label="Take out {c.subject}" onclick={() => tidy.takeOut(g.id, c.hash)}>Take out</button></li>{/each}</ul>
                  {#if g.commits.length > 2}<button class="btn" disabled={tidy.saving} onclick={() => tidy.takeApart(g.id)}>Separate them all</button>{/if}
                </div>
              {/if}
              <p class="muted note">Only commits you haven't pushed are here. Your files stay exactly as they are, and you can undo this in the timeline.
                {#if tidy.others.length}{tidy.others.length === 1 ? `${tidy.others[0]} also has some of these commits, and keeps` : `${tidy.others.length} other branches also have some of these commits, and keep`} the old ones.{/if}</p>
            </div></div>
          {/if}
        {/snippet}
      </Swap>
    </section>
  </div>
{/if}

<style>
  .view { height: 100%; display: flex; }
  .side { width: 330px; flex: none; padding-top: 46px; display: flex; flex-direction: column; border-right: 1px solid var(--line); } /* below the tabs */
  .box { flex: 1; min-height: 0; overflow: hidden auto; outline: none; touch-action: none; }
  .content { position: relative; }
  .row, .highlight, .gap { position: absolute; inset: 0 0 auto; }
  .row { height: 54px; padding: 0 16px 0 14px; display: flex; align-items: center; gap: 12px; cursor: grab; transition: transform var(--move) var(--ease), opacity var(--quick); }
  .row::before { content: ""; position: absolute; inset: 2px 6px; border-radius: 7px; pointer-events: none; transition: box-shadow var(--quick), background var(--quick); }
  .onto::before { background: var(--accent-soft); box-shadow: inset 0 0 0 1.5px var(--accent); }
  .clash .title { color: var(--del); }
  .lifted { opacity: 0.35; }
  .dragging, .dragging .row { cursor: grabbing; }
  /* Off to one side, so the place it is going to still shows. */
  .ghost { z-index: 2; left: 44px; right: 6px; padding: 0 10px 0 8px; border-radius: 8px; background: var(--raised); box-shadow: var(--shadow), inset 0 0 0 1px var(--line); pointer-events: none; transition: none; }
  .gap { z-index: 3; height: 2px; margin: -1px 10px 0; border-radius: 1px; background: var(--accent); transition: transform var(--quick) var(--ease); }
  .highlight { left: 6px; right: 6px; height: 54px; border-radius: 7px; background: color-mix(in srgb, var(--text), transparent 91%); transition: transform var(--move) var(--ease), background var(--quick); }
  .box:focus .highlight { background: var(--accent-soft); }
  .grip { color: var(--muted); }
  .text { flex: 1; min-width: 0; }
  .title { font-weight: 500; transition: color var(--quick); }
  .foot { flex: none; padding: 12px; border-top: 1px solid var(--line); }
  .foot p { min-height: 54px; margin: 0 4px 10px; font-size: 12px; line-height: 18px; color: var(--muted); overflow-wrap: anywhere; transition: color var(--quick); }
  .foot .bad { color: var(--del); }
  .acts { display: grid; grid-template-columns: 40px 1fr 1fr; gap: 8px; }
  .acts .btn:first-child { padding: 0; }
  .apart { position: relative; flex: none; width: 28px; height: 28px; margin-right: -6px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .apart:hover { background: var(--line); color: var(--text); }
  .detail { flex: 1; min-width: 0; }
  .scroll { height: 100%; overflow: auto; }
  .column { max-width: 620px; padding: 20px 28px; }
  label, h2 { display: block; margin: 0 0 6px; font-size: 12px; font-weight: 500; color: var(--muted); }
  .field { width: 100%; margin-bottom: 16px; }
  textarea { resize: vertical; }
  .tools { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 22px; }
  ul { margin: 0 0 14px; padding: 0; list-style: none; }
  li { height: 30px; display: flex; align-items: center; gap: 12px; border-bottom: 1px solid var(--line); }
  li .truncate { flex: 1; }
  li button { flex: none; font-size: 12px; color: var(--muted); transition: color var(--quick); }
  li button:hover { color: var(--text); }
  .hash { font-family: var(--mono); font-size: 12px; color: var(--muted); }
  .note { margin: 22px 0 0; line-height: 1.55; }
</style>
