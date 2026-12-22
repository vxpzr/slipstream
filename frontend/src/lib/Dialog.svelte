<!-- A panel over the app. It keeps the keyboard inside until it closes, then gives it back. -->
<script lang="ts">
  import { onMount, type Snippet } from 'svelte'
  import Icon from './Icon.svelte'
  import { appear, grow } from './motion'

  let { title, onclose, children, width = 400 }: { title: string; onclose: () => void; children: Snippet; width?: number } = $props()
  const uid = $props.id()
  let panel: HTMLDivElement

  onMount(() => {
    const before = document.activeElement as HTMLElement | null
    panel.focus()
    return () => before?.focus()
  })

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onclose()
    } else if (e.key === 'Tab') {
      const stops = [...panel.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), textarea, select:not(:disabled)')]
      const at = stops.indexOf(document.activeElement as HTMLElement)
      const next = at < 0 ? (e.shiftKey ? stops.length - 1 : 0) : (at + (e.shiftKey ? -1 : 1) + stops.length) % stops.length
      e.preventDefault()
      stops[next]?.focus()
    }
  }
</script>

<div class="backdrop" transition:appear={{ duration: 140 }} role="presentation" {onkeydown}>
  <div class="strip"></div>
  <div class="panel" bind:this={panel} role="dialog" aria-modal="true" aria-labelledby="{uid}-title" tabindex="-1" style:width="{width}px" transition:grow>
    <h1 id="{uid}-title">{title}</h1>
    {@render children()}
    <button class="close" aria-label="Cancel" title="Cancel" onclick={onclose}><Icon name="close" /></button>
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; display: grid; place-items: center; background: rgb(0 0 0 / 0.4); }
  /* The top of the window still moves it while something is open over the app. */
  .strip { position: absolute; top: 0; left: 0; width: 100%; height: 52px; --wails-draggable: drag; }
  .panel { position: relative; max-width: 94vw; padding: 24px; background: var(--raised); border: 1px solid var(--line); border-radius: 12px; box-shadow: var(--shadow); outline: none; }
  h1 { margin: 0 30px 0 0; font-size: 16px; font-weight: 600; }
  .close { position: absolute; top: 18px; right: 18px; width: 28px; height: 28px; display: grid; place-items: center; border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick); }
  .close:hover { background: var(--line); color: var(--text); }
</style>
