<script lang="ts">
  import { untrack } from 'svelte'
  import Dialog from './Dialog.svelte'
  import Tabs from './Tabs.svelte'
  import type { Pulls } from './pulls.svelte'
  import { settings } from './settings.svelte'

  let { pulls, number }: { pulls: Pulls; number: number } = $props()

  // What the user is agreeing to, held still while the page behind refreshes.
  const pull = untrack(() => pulls.details[number])
  const names: Record<string, { tab: string; action: string; about: string }> = {
    merge: { tab: 'Merge', action: 'Create merge commit', about: 'Keeps every commit and adds one that joins the branches.' },
    squash: { tab: 'Squash', action: 'Squash and merge', about: 'Combines every commit into one.' },
    rebase: { tab: 'Rebase', action: 'Rebase and merge', about: 'Adds each commit on top of the base, with no merge commit.' },
  }
  const methods = pull.merge.methods ?? []
  const preferred = [settings.values.mergeMethod, pull.merge.default, methods[0]]
  let method = $state(preferred.find((m) => methods.includes(m)) ?? '')
  const warnings = [
    pull.checks === 'failed' && 'Some checks have failed.',
    pull.checks === 'running' && 'Some checks are still running.',
    pull.review === 'changes' && 'A reviewer has asked for changes.',
  ].filter(Boolean)
  const close = () => { if (!pulls.busy) pulls.merging = null }
</script>

<Dialog title="Merge #{number}" onclose={close}>
  <p class="title">{pull.title}</p>
  <p class="muted"><code>{pull.head}</code> into <code>{pull.base}</code></p>
  {#if methods.length > 1}
    <div class="methods"><Tabs label="How to merge" value={method} onchange={(m) => (method = m)} options={methods.map((m) => ({ key: m, label: names[m].tab }))} /></div>
  {/if}
  <p class="muted about">{names[method]?.about ?? 'This repository does not allow merging.'}</p>
  {#if warnings.length}<p class="warn">{warnings.join(' ')}</p>{/if}
  <button class="btn primary" disabled={!method || pulls.busy} onclick={() => pulls.merge(number, pull.headSha, method)}>
    {pulls.busy ? 'Merging' : (names[method]?.action ?? 'Merge')}
  </button>
</Dialog>

<style>
  p { margin: 0; overflow-wrap: anywhere; }
  .title { margin: 12px 0 4px; font-weight: 500; }
  code { font: 12px var(--mono); color: var(--text); }
  .methods { margin-top: 18px; }
  /* Room for two lines, so choosing another method never moves the button. */
  .about { margin-top: 12px; min-height: 38px; }
  .warn { margin-top: 8px; padding: 9px 12px; border-radius: 8px; color: var(--warn); background: color-mix(in srgb, var(--warn), transparent 88%); }
  .btn { width: 100%; margin-top: 16px; }
</style>
