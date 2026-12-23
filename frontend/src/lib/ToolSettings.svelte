<!-- The programs that Slipstream and builds use, with a way to get the ones that are missing. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import { FixService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Tool } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Icon from './Icon.svelte'
  import { appear } from './motion'
  import { store } from './store.svelte'

  let list = $state.raw<Tool[] | null>(null)
  let looking = $state(false)
  let last = 0

  async function look() {
    const id = ++last
    looking = true
    try {
      const found = await api.Tools()
      if (id === last) list = found ?? []
    } catch (e) {
      store.fail(e)
    } finally {
      if (id === last) looking = false
    }
  }

  // Again after each install, and when somebody comes back from doing it themselves.
  $effect(() => {
    if (!store.fixing) untrack(() => void look())
  })

  async function get(t: Tool) {
    store.fixing ??= await api.Tool(t.id)
  }
</script>

<svelte:window onfocus={() => { if (!store.fixing) void look() }} />

<div class="row">
  <div><strong>Tools</strong>
    <p>Slipstream itself only needs Git. The rest is for building releases on this computer, and which ones you need depends on the project.</p></div>
  <button class="btn" disabled={looking} onclick={look}>{looking && list ? 'Looking' : 'Look again'}</button>
</div>

{#each list ?? [] as t (t.id)}
  <div class="row" in:appear>
    <div><strong>{t.name}</strong><p>{t.about}{t.after ? ` Install ${t.after} first.` : ''}</p></div>
    {#if t.found}<span class="there"><Icon name="check" />{t.version || 'Ready'}</span>
    {:else}<button class="btn" disabled={!!t.after} aria-label="{t.label}: {t.name}" onclick={() => get(t)}>{t.label}</button>{/if}
  </div>
{/each}

<style>
  .row { min-height: 68px; padding: 14px 0; display: flex; align-items: center; justify-content: space-between; gap: 28px; border-bottom: 1px solid var(--line); }
  .row > :last-child { flex: none; }
  strong { font-weight: 500; }
  p { margin: 2px 0 0; line-height: 1.5; color: var(--muted); }
  .there { display: flex; align-items: center; gap: 8px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .there :global(svg) { color: var(--add); }
</style>
