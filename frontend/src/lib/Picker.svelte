<!-- A filter box over a list, used by the branch menu, repo menu and command palette. -->
<script lang="ts" module>
  export type Choice = { key: string; label: string; hint?: string; icon?: IconName; current?: boolean; run: () => void; /** Opens a menu of more to do with it. */ more?: (at: { x: number; y: number }) => void }
</script>

<script lang="ts">
  import { onMount } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import MotionList from './MotionList.svelte'
  import { place } from './menu'
  import { setRapid } from './motion'

  let { choices, placeholder, extra, onpick, height = 260 }: {
    choices: Choice[]
    placeholder: string
    /** An extra choice built from what was typed, such as "Create branch". */
    extra?: (query: string) => Choice | null
    onpick: () => void
    height?: number
  } = $props()

  const ROW = 34
  let query = $state('')
  let wanted = $state<string | null>(null)
  let input: HTMLInputElement
  let list: ReturnType<typeof MotionList>

  const rows = $derived.by(() => {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean)
    const hits = choices.filter((c) => words.every((w) => c.label.toLowerCase().includes(w)))
    const added = query.trim() ? extra?.(query.trim()) : null
    return [...hits, ...(added ? [added] : [])].map((choice) => ({ key: choice.key, height: ROW, choice }))
  })
  const selected = $derived(rows.some((r) => r.key === wanted) ? wanted : (rows[0]?.key ?? null))

  onMount(() => input.focus())

  function pick(choice: Choice) {
    onpick()
    choice.run()
  }

  function onkeydown(e: KeyboardEvent) {
    setRapid(e.repeat)
    if (e.key === 'ArrowDown') list.move(1)
    else if (e.key === 'ArrowUp') list.move(-1)
    else if (e.key === 'Enter') list.activate()
    else if (e.key !== 'Tab') return
    e.preventDefault()
  }
</script>

<div class="picker">
  <div class="search">
    <input class="field" bind:this={input} bind:value={query} {placeholder} aria-label={placeholder} spellcheck="false"
      {onkeydown} onkeyup={() => setRapid(false)} oninput={() => (wanted = null)} />
  </div>
  <div class="list" style:height="{Math.min(height, Math.max(1, rows.length) * ROW)}px">
    {#if rows.length === 0}<div class="none muted">Nothing matches</div>{/if}
    <MotionList bind:this={list} items={rows} {selected} label={placeholder} focusable={false}
      onselect={(r) => (wanted = r.key)} onactivate={(r) => pick(r.choice)}>
      {#snippet row({ choice })}
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="choice" onclick={() => pick(choice)} oncontextmenu={(e) => choice.more?.(place(e))}>
          {#if choice.icon}<Icon name={choice.icon} />{/if}
          <span class="truncate label">{choice.label}</span>
          {#if choice.hint}<span class="muted truncate hint">{choice.hint}</span>{/if}
          {#if choice.current}<Icon name="check" />{/if}
          {#if choice.more}<button class="more" aria-label="More for {choice.label}" title="More" onclick={(e) => { e.stopPropagation(); choice.more!(place(e)) }}><Icon name="more" /></button>{/if}
        </div>
      {/snippet}
    </MotionList>
  </div>
</div>

<style>
  .search { padding: 8px; }
  .list { position: relative; margin-bottom: 6px; transition: height var(--move) var(--ease); }
  .none { position: absolute; inset: 0; display: grid; place-items: center; }
  .choice { height: 100%; padding: 0 16px; display: flex; align-items: center; gap: 9px; cursor: pointer; }
  .more { flex: none; width: 26px; height: 26px; margin-right: -8px; display: grid; place-items: center; border-radius: 6px; color: var(--muted); opacity: 0; transition: opacity var(--quick), background var(--quick), color var(--quick); }
  .choice:hover .more, .more:focus-visible { opacity: 1; }
  .more:hover { background: var(--line); color: var(--text); }
  .label { flex: 1; }
  .hint { max-width: 45%; font-size: 12px; }
</style>
