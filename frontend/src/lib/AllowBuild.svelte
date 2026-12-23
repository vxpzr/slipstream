<!-- Shows what a release file wants to run, before it may. -->
<script lang="ts">
  import Dialog from './Dialog.svelte'
  import { making, type BuildPlan } from './making.svelte'
  import type { Release } from './releases.svelte'

  let { release, plan }: { release: Release; plan: BuildPlan } = $props()
  const here = $derived(plan.systems?.find((s) => s.here))
  const close = () => { if (!making.busy) making.asking = null }
</script>

<Dialog title="Run these on your computer?" width={540} onclose={close}>
  <p>To build {release.tag}, this repository's release file runs:</p>
  <pre>{#each [...(here?.build ?? []), ...(here?.test ?? [])] as command, i (i)}<span>{command}
</span>{/each}</pre>
  {#if here?.clean?.length}
    <p>{here.sandbox === 'ready' ? 'Then it tests the files in Windows Sandbox, away from the rest of your computer:' : 'It also has a test for Windows Sandbox, which is skipped because that isn’t turned on:'}</p>
    <pre>{#each here.clean as command, i (i)}<span>{command}
</span>{/each}</pre>
    <p>{#if here.network}<b>This test can use the internet and your own network</b>, and it can read the code and the files.{:else}This test has no internet, and can’t reach your own network.{/if}</p>
  {/if}
  <p>{here?.clean?.length ? 'Everything outside Sandbox' : 'They'} can do anything you can do in a terminal, and so can the scripts they start. Only go on if you trust this repository. Slipstream asks again if the commands change.</p>
  <div class="acts">
    <button class="btn" disabled={making.busy} onclick={close}>Cancel</button>
    <button class="btn primary" disabled={making.busy} onclick={() => making.start(release, plan, here?.system ?? '', true)}>{making.busy ? 'Starting' : 'Allow and build'}</button>
  </div>
</Dialog>

<style>
  p { margin: 12px 0; line-height: 1.5; color: var(--muted); }
  b { font-weight: 500; color: var(--text); }
  pre { margin: 0; max-height: 240px; padding: 12px 14px; overflow: auto; border-radius: 8px; background: var(--panel); font: 12px/1.7 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .acts { margin-top: 18px; display: flex; justify-content: flex-end; gap: 8px; }
</style>
