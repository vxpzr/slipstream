<!-- Text to paste somewhere else, such as a command, with a button that copies it. -->
<script lang="ts">
  import Icon from './Icon.svelte'
  import { store } from './store.svelte'

  let { text, label }: { text: string; label: string } = $props()
  let copied = $state(false)
  let timer = 0

  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      copied = true
      clearTimeout(timer)
      timer = window.setTimeout(() => (copied = false), 1800)
    } catch (e) {
      store.fail(e)
    }
  }
</script>

<div class="command">
  <pre aria-label={label}>{text}</pre>
  <button class="btn" onclick={copy} aria-label="Copy {label}">
    <span class={['face', { off: copied }]}><Icon name="copy" />Copy</span>
    <span class={['face', 'over', { off: !copied }]} aria-live="polite">{#if copied}<Icon name="check" />Copied{/if}</span>
  </button>
</div>

<style>
  .command { display: flex; align-items: flex-start; gap: 10px; padding: 8px 8px 8px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--bg); }
  pre { flex: 1; min-width: 0; margin: 6px 0; font-family: var(--mono); font-size: 12px; line-height: 1.5; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .btn { position: relative; flex: none; width: 92px; padding: 0; }
  .face { display: inline-flex; align-items: center; gap: 7px; transition: opacity var(--move), transform var(--move) var(--ease); }
  .over { position: absolute; inset: 0; justify-content: center; }
  .off { opacity: 0; transform: scale(0.92); }
</style>
