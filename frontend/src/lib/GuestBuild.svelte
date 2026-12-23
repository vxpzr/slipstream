<!-- A paired computer has something built here. It asks the first time, and always shows it. -->
<script lang="ts">
  import Dialog from './Dialog.svelte'
  import Mark from './Mark.svelte'
  import { making, type Guest } from './making.svelte'
  import { grow } from './motion'

  let { guest: g }: { guest: Guest } = $props()
</script>

{#if g.asking}
  <Dialog title="Build for {g.computer}?" width={540} onclose={() => making.answer(false)}>
    <p>{g.computer} wants this computer to build <b>{g.repo}</b> {g.tag}. Its release file runs:</p>
    <pre>{#each g.commands as command, i (i)}<span>{command}
</span>{/each}</pre>
    {#if g.clean?.length}
      <p>Then, in Windows Sandbox if it is turned on here:</p>
      <pre>{#each g.clean as command, i (i)}<span>{command}
</span>{/each}</pre>
      <p>{#if g.network}<b>This test can use the internet and your own network</b>, and it can read the code and the files.{:else}This test has no internet, and can’t reach your own network.{/if}</p>
    {/if}
    <p>{g.clean?.length ? 'Everything outside Sandbox' : 'They'} can do anything you can do in a terminal, and so can the scripts they start. Only allow this if you started it. After this, {g.computer} can build this repository here without asking, until the commands change.</p>
    <div class="acts">
      <button class="btn" onclick={() => making.answer(false)}>Don't allow</button>
      <button class="btn primary" onclick={() => making.answer(true)}>Allow and build</button>
    </div>
  </Dialog>
{:else}
  <div class="pill" role="status" transition:grow>
    <Mark state="running" />
    <div class="text"><div class="truncate">Building {g.repo} {g.tag} for {g.computer}</div><div class="muted truncate">{g.step || 'Getting ready'}</div></div>
    <button class="btn" onclick={() => making.stopGuest()}>Stop</button>
  </div>
{/if}

<style>
  p { margin: 12px 0; line-height: 1.5; color: var(--muted); overflow-wrap: anywhere; }
  b { font-weight: 500; color: var(--text); }
  pre { margin: 0; max-height: 240px; padding: 12px 14px; overflow: auto; border-radius: 8px; background: var(--panel); font: 12px/1.7 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .acts { margin-top: 18px; display: flex; justify-content: flex-end; gap: 8px; }
  .pill { position: fixed; left: 50%; bottom: 16px; z-index: 15; width: 440px; margin-left: -220px; padding: 10px 10px 10px 16px; display: flex; align-items: center; gap: 14px; border-radius: 10px; background: var(--raised); box-shadow: 0 0 0 1px var(--line), 0 8px 28px rgb(0 0 0 / 0.3); }
  .text { flex: 1; min-width: 0; line-height: 1.45; }
  .muted { font-size: 12px; }
</style>
