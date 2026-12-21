<!-- Minimise, maximise and close, for systems where the app draws its own window frame. -->
<script lang="ts" module>
  /** macOS keeps its own traffic lights, which float over the sidebar. */
  export const isMac = navigator.userAgent.includes('Macintosh')
</script>

<script lang="ts">
  import { onMount } from 'svelte'
  import { Events, Window } from '@wailsio/runtime'

  let maximised = $state(false)

  onMount(() => {
    const check = () => void Window.IsMaximised().then((m) => (maximised = m)).catch(() => {})
    check()
    const { WindowMaximise, WindowUnMaximise, WindowRestore } = Events.Types.Common
    const stops = [WindowMaximise, WindowUnMaximise, WindowRestore].map((name) => Events.On(name, check))
    return () => stops.forEach((stop) => stop())
  })

  /** Double-clicking empty space in the top row maximises, like a normal title bar. */
  function ondblclick(e: MouseEvent) {
    const target = e.target as Element
    if (getComputedStyle(target).getPropertyValue('--wails-draggable').trim() === 'drag') void Window.ToggleMaximise()
  }
</script>

<svelte:window {ondblclick} />

<div class="controls">
  <button aria-label="Minimise" title="Minimise" onclick={() => void Window.Minimise()}>
    <span><svg viewBox="0 0 10 10"><path d="M0 5.500h10" /></svg></span>
  </button>
  <button aria-label={maximised ? 'Restore' : 'Maximise'} title={maximised ? 'Restore' : 'Maximise'} onclick={() => void Window.ToggleMaximise()}>
    <span><svg viewBox="0 0 10 10"><path d={maximised ? 'M.5 2.500h7v7h-7zM2.500 2.500v-2h7v7h-2' : 'M.5.5h9v9h-9z'} /></svg></span>
  </button>
  <button class="close" aria-label="Close" title="Close" onclick={() => void Window.Close()}>
    <span><svg viewBox="0 0 10 10"><path d="M.5.5l9 9M9.500.5l-9 9" /></svg></span>
  </button>
</div>

<style>
  /* Above menus and dialogs, so the window can always be closed. */
  .controls { position: fixed; z-index: 60; top: 0; right: 0; height: 52px; display: flex; padding-right: 6px; --wails-draggable: no-drag; }
  /* The whole height is clickable, right into the corner. Only the inner part lights up. */
  button { width: 40px; display: grid; place-items: center; color: var(--muted); outline: none; }
  .close { margin-right: -6px; padding-right: 6px; width: 46px; }
  span { width: 34px; height: 32px; display: grid; place-items: center; border-radius: 7px; transition: background var(--quick), color var(--quick); }
  button:hover span { background: var(--raised); color: var(--text); }
  .close:hover span { background: #c0463c; color: #fff; }
  button:focus-visible span { outline: 2px solid var(--accent); outline-offset: -2px; }
  svg { width: 10px; height: 10px; fill: none; stroke: currentColor; }
</style>
