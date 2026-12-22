<!-- Letting AI apps such as Claude work through Slipstream. -->
<script lang="ts">
  import { slide } from 'svelte/transition'
  import { AgentService as api } from '../../bindings/github.com/vxpzr/slipstream'
  import type { AgentSetup } from '../../bindings/github.com/vxpzr/slipstream'
  import Command from './Command.svelte'
  import Tabs from './Tabs.svelte'
  import { agents } from './agents.svelte'
  import { MOVE, ms } from './motion'
  import { settings } from './settings.svelte'
  import { store } from './store.svelte'
  import { ago } from './time'

  let setup = $state.raw<AgentSetup | null>(null)
  let adding = $state(false)
  void api.Setup().then((s) => (setup = s), (e) => store.fail(e))
  void agents.load()

  const may = $derived(settings.values.agents)
  const words: Record<string, string> = { looked: '', done: 'Done', refused: 'You said no', failed: "Didn't work" }

  async function add() {
    adding = true
    try {
      await api.ConnectClaude()
      store.toast('Added to Claude Code. Start a new Claude Code session to use it.')
    } catch (e) {
      store.fail(e)
    }
    adding = false
  }
</script>

<div class="row">
  <div><strong>Let AI apps use Slipstream</strong>
    <p>Apps such as Claude can work with the repositories in your list. They never get your GitHub sign-in, but what they read goes to the company behind them.</p></div>
  <Tabs label="Let AI apps use Slipstream" value={may} onchange={(key) => settings.set({ agents: key })}
    options={[{ key: 'off', label: 'Off' }, { key: 'read', label: 'Look only' }, { key: 'ask', label: 'Ask me first' }]} />
</div>
{#if may !== 'off'}
  <div class="on" transition:slide={{ duration: ms(MOVE) }}>
    <p>{may === 'read' ? 'AI apps can read status, changes, history, pull requests and builds. They can’t change anything.'
      : 'AI apps can also commit, merge, resolve conflicts, tidy commits, push, handle pull requests and run builds again. Slipstream shows you each one first.'}
      Slipstream has to be open.</p>
    {#if agents.problem}<p class="problem" role="alert">{agents.problem}</p>{/if}
    {#if setup?.problem}
      <p class="problem">{setup.problem}</p>
    {:else if setup}
      <h2>Claude Code</h2>
      {#if setup.claude}
        <div class="offer"><p>Slipstream can add itself, or you can paste this into {setup.shell}.</p>
          <button class="btn primary" disabled={adding} onclick={add}>{adding ? 'Adding' : 'Add to Claude Code'}</button></div>
      {:else}<p class="gap">Once Claude Code is installed, paste this into {setup.shell}.</p>{/if}
      <Command text={setup.command} label="command for Claude Code" />
      <h2>Claude Desktop and other AI apps</h2>
      <p class="gap">Add this to the app's MCP settings, then restart the app. In Claude Desktop, that is Settings, Developer, Edit Config.</p>
      <Command text={setup.config} label="settings for other apps" />
    {/if}
    <h2>Recent activity</h2>
    {#each agents.activity as e}
      <div class="event">
        <span class="truncate"><span class="client">{e.client}</span> {e.text}</span>
        <span class={['muted', { bad: e.state === 'failed' || e.state === 'refused' }]}>{words[e.state] ?? ''}</span>
        <span class="muted time">{ago(e.time)}</span>
      </div>
    {:else}<p class="gap">Nothing since Slipstream opened.</p>{/each}
  </div>
{/if}

<style>
  .row { min-height: 68px; padding: 14px 0; display: flex; align-items: center; justify-content: space-between; gap: 28px; border-bottom: 1px solid var(--line); }
  .row > :global(:last-child) { flex: none; }
  strong { font-weight: 500; }
  .row p { margin-top: 2px; }
  p { margin: 14px 0 0; line-height: 1.5; color: var(--muted); }
  .gap { margin: 0 0 10px; }
  .problem { color: var(--warn); }
  h2 { margin: 26px 0 8px; font-size: 13px; font-weight: 600; }
  .offer { display: flex; align-items: center; justify-content: space-between; gap: 20px; margin-bottom: 12px; }
  .offer p { margin: 0; }
  .offer .btn { flex: none; }
  .event { height: 38px; display: flex; align-items: center; gap: 14px; border-bottom: 1px solid var(--line); }
  .event .truncate { flex: 1; min-width: 0; }
  .client { font-weight: 500; }
  .bad { color: var(--warn); }
  .time { flex: none; }
</style>
