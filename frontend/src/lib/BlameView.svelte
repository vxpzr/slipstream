<!-- A file with the commit that each line comes from. Lines from newer commits have a brighter bar. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Blame, BlameCommit } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
  import Code from './Code.svelte'
  import Swap from './Swap.svelte'
  import { highlight, type Colours } from './highlight'
  import { MOVE, ms } from './motion'
  import { settings } from './settings.svelte'
  import { store } from './store.svelte'
  import { ago } from './time'

  /** The file as it was at a commit or, with no commit, as it is now. */
  type Spot = { hash: string; path: string; before?: string }
  type Shown = { spot: Spot; blame: Blame; lines: { k: string; t: string }[]; colours: Colours }

  let { hash, path, onclose }: { hash: string; path: string; onclose: () => void } = $props()

  const OVERSCAN = 12
  const LINE = $derived(settings.lineHeight)
  let trail = $state.raw<Spot[]>(untrack(() => [{ hash, path }]))
  let shown = $state.raw<Shown | null>(null)
  let error = $state('')
  let picked = $state(-1) // a commit, by its place in the list
  let top = $state(0)
  let height = $state(0)
  let asked = 0

  const spot = $derived(trail[trail.length - 1])

  $effect(() => {
    const at = spot
    untrack(() => void load(at))
  })

  async function load(at: Spot) {
    const id = ++asked
    error = ''
    try {
      const blame = await api.Blame(store.repo!.path, at.hash, at.path)
      if (id !== asked || !blame) return
      const lines = (blame.lines ?? []).map((t) => ({ k: ' ', t }))
      picked = -1
      top = 0
      shown = { spot: at, blame, lines, colours: null }
      const colours = await highlight(at.path, lines)
      if (id === asked) shown = { spot: at, blame, lines, colours }
    } catch (e) {
      if (id === asked) error = e instanceof Error ? e.message : String(e)
    }
  }

  const ages = $derived.by(() => {
    const times = (shown?.blame.commits ?? []).filter((c) => c.hash).map((c) => c.time)
    const order = [...new Set(times)].sort((a, b) => a - b)
    return new Map(order.map((t, i) => [t, order.length < 2 ? 1 : i / (order.length - 1)]))
  })
  const visible = $derived.by(() => {
    const from = Math.max(0, Math.floor(top / LINE) - OVERSCAN)
    return { from, to: Math.ceil((top + height) / LINE) + OVERSCAN }
  })
  const strength = (c: BlameCommit) => (c.hash ? 12 + 88 * (ages.get(c.time) ?? 0) : 100)
</script>

<div class="pane">
  <header>
    <span class="truncate path">{spot.path}<span class="muted">{spot.before ? `, before “${spot.before}”` : ''}</span></span>
    {#if trail.length > 1}<button class="btn small" onclick={() => (trail = trail.slice(0, -1))}>Go forward</button>{/if}
    <button class="btn small" onclick={onclose}>Show changes</button>
  </header>
  <div class="body">
    <Swap value={{ error, shown }} id={(v) => v.error || (v.shown ? `${v.shown.spot.hash}|${v.shown.spot.path}` : '')} duration={140}>
      {#snippet children({ error, shown })}
        {#if error}<div class="empty">{error}</div>
        {:else if shown?.blame.binary}<div class="empty"><strong>Binary file</strong>It has no lines to show.</div>
        {:else if shown && !shown.lines.length}<div class="empty">This file is empty.</div>
        {:else if shown}
          {const { blame, lines, colours } = $derived(shown)}
          {const digits = $derived(String(lines.length).length)}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <div class="scroll" bind:clientHeight={height} onscroll={(e) => (top = e.currentTarget.scrollTop)} role="region" aria-label="Line history" tabindex="0">
            <div class="content" style:height="{lines.length * LINE + 24}px">
              <div class="window" style:transform="translateY({visible.from * LINE}px)">
                {#each lines.slice(visible.from, visible.to).map((line, i) => ({ line, n: visible.from + i })) as { line, n } (n)}
                  {const at = $derived(blame.from![n])}
                  {const c = $derived(blame.commits![at])}
                  {const first = $derived(n === 0 || blame.from![n - 1] !== at)}
                  <div class={['line', { on: at === picked, first }]}>
                    <button class="who" tabindex={first ? 0 : -1} style:--age="{strength(c)}%" title={c.hash ? c.subject : 'Not committed yet'} onclick={() => (picked = picked === at ? -1 : at)}>
                      {#if first || n === visible.from}<span class="truncate name">{c.hash ? c.subject : 'Not committed yet'}</span>{#if c.hash}<span class="when">{ago(c.time)}</span>{/if}{/if}
                    </button>
                    <span class="num" style:width="{digits + 2}ch">{n + 1}</span><span class="text"><Code text={line.t} painted={colours?.[n]} /></span>
                  </div>
                {/each}
              </div>
            </div>
          </div>
        {/if}
      {/snippet}
    </Swap>
  </div>
  {#if shown && picked >= 0}
    {const c = $derived(shown.blame.commits![picked])}
    <div class="about" transition:slide={{ duration: ms(MOVE) }}>
      <div class="row">
        <div class="grow">
          <div class="truncate subject">{c?.hash ? c.subject : 'Not committed yet'}</div>
          <div class="muted truncate">{c?.hash ? `${c.author}, ${new Date(c.time * 1000).toLocaleString()}` : 'These lines are only on your computer.'}</div>
        </div>
        {#if c?.hash}
          <button class="btn" disabled={!c.before} title={c.before ? 'See the file as it was before this commit' : 'This commit created the file'}
            onclick={() => (trail = [...trail, { hash: c.before, path: c.beforePath, before: c.subject }])}>Go to before this</button>
          <button class="btn primary" onclick={() => store.showCommit(c.hash, shown!.spot.path)}>Show commit</button>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .pane { height: 100%; display: flex; flex-direction: column; }
  header { flex: none; height: 40px; padding: 0 8px 0 16px; display: flex; align-items: center; gap: 8px; border-bottom: 1px solid var(--line); }
  .path { flex: 1; user-select: text; }
  .small { height: 28px; padding: 0 11px; }
  .body { flex: 1; min-height: 0; }
  .scroll { height: 100%; overflow: auto; outline: none; font: var(--code-size)/var(--code-line) var(--mono); font-variant-ligatures: var(--ligatures); }
  .content { position: relative; width: max-content; min-width: 100%; }
  .line { display: flex; height: var(--code-line); white-space: pre; tab-size: var(--tab); transition: background var(--quick); }
  .line.on { background: var(--accent-soft); }
  .who { position: sticky; left: 0; flex: none; width: 260px; padding: 0 12px 0 14px; display: flex; gap: 10px; text-align: left; background: var(--bg); color: var(--muted); font: 12px/var(--code-line) var(--sans); box-shadow: inset 3px 0 color-mix(in srgb, var(--accent) var(--age), transparent), inset -1px 0 var(--line); transition: background var(--quick), color var(--quick); }
  .who:hover, .on .who { background: var(--raised); color: var(--text); }
  .first .who { border-top: 1px solid var(--line); }
  .name { flex: 1; }
  .when { flex: none; opacity: 0.8; }
  .num { flex: none; padding-right: 1ch; text-align: right; color: var(--muted); opacity: 0.65; }
  .text { padding: 0 2ch 0 1ch; user-select: text; cursor: text; }
  .about { flex: none; border-top: 1px solid var(--line); background: var(--panel); }
  .row { height: 62px; padding: 0 14px 0 18px; display: flex; align-items: center; gap: 8px; }
  .grow { flex: 1; min-width: 0; }
  .subject { font-weight: 600; }
</style>
