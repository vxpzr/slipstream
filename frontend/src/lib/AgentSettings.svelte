<!-- Letting AI apps such as Claude work through Slipstream. -->
<script lang="ts">
  import { slide } from 'svelte/transition'
  import { AgentService as api } from '../../bindings/github.com/vxpzr/slipstream'
  import type { AgentApp, AgentSetup } from '../../bindings/github.com/vxpzr/slipstream'
  import Command from './Command.svelte'
  import Icon from './Icon.svelte'
  import Tabs from './Tabs.svelte'
  import { agents } from './agents.svelte'
  import { MOVE, ms } from './motion'
  import { settings } from './settings.svelte'
  import { store } from './store.svelte'
  import { ago } from './time'

  let setup = $state.raw<AgentSetup | null>(null)
  let apps = $state.raw<AgentApp[]>([])
  let other = $state(false)
  let busy = $state('') // an app's ID, or all
  void api.Setup().then((s) => (setup = s), (e) => store.fail(e))
  void api.Apps().then((a) => (apps = a ?? []), (e) => store.fail(e))
  void agents.load()

  const may = $derived(settings.values.agents)
  const words: Record<string, string> = { looked: '', done: 'Done', refused: 'You said no', failed: "Didn't work" }

  const list = new Intl.ListFormat('en')

  /** Adds Slipstream to one AI app or takes it out. Without an ID, it does every one that is here. */
  async function change(add: boolean, id = '') {
    if (busy) return
    busy = id || 'all'
    const before = new Set(apps.filter((a) => a.connected).map((a) => a.id))
    try {
      apps = (await (add ? api.ConnectApps(id) : api.DisconnectApps(id))) ?? []
      const moved = apps.filter((a) => a.connected === add && before.has(a.id) !== add).map((a) => a.name)
      if (moved.length) store.toast(add ? `Added to ${list.format(moved)}` : `Removed from ${list.format(moved)}`)
    } catch (e) {
      store.fail(e)
    }
    busy = ''
  }

  function choose(next: string) {
    const [was, on] = [may !== 'off', next !== 'off']
    settings.set({ agents: next })
    if (was !== on) void change(on)
  }
</script>

<div class="row">
  <div><strong>Let AI apps use Slipstream</strong>
    <p>Apps such as Claude can work with the repositories in your list. They never get your GitHub sign-in, but what they read goes to the company behind them. Turning this on adds Slipstream to the AI apps on this computer.</p></div>
  <Tabs label="Let AI apps use Slipstream" value={may} onchange={choose}
    options={[{ key: 'off', label: 'Off' }, { key: 'read', label: 'Look only' }, { key: 'ask', label: 'Ask me first' }]} />
</div>
{#if may !== 'off'}
  <div class="on" transition:slide={{ duration: ms(MOVE) }}>
    <p>{may === 'read' ? 'AI apps can read status, changes, history, pull requests and builds. They can’t change anything.'
      : 'AI apps can also commit, merge, resolve conflicts, tidy commits, push, handle pull requests and run builds again. Slipstream shows you each one first.'}
      If Slipstream is closed when they need it, it opens.</p>
    {#if agents.problem}<p class="problem" role="alert">{agents.problem}</p>{/if}
    {#if setup?.problem}
      <p class="problem">{setup.problem}</p>
    {:else if setup}
      <h2>AI apps on this computer</h2>
      {#each apps as app (app.id)}
        <div class="app">
          <div class="name"><strong>{app.name}</strong>
            {#if app.problem}<span class="problem">{app.problem}</span>
            {:else if app.connected}<span class="muted">{app.restart ? 'Restart it if it was open when you added this' : 'Ready in new chats'}</span>{/if}</div>
          <button class="btn" disabled={!!busy} onclick={() => change(!app.connected, app.id)}>
            {busy === app.id || busy === 'all' ? 'Working' : app.connected ? 'Remove' : 'Add'}</button>
        </div>
      {:else}<p class="gap">None were found. Slipstream can add itself to Claude Code, Claude Desktop, Cursor and VS Code.</p>{/each}
      <button class="other" aria-expanded={other} onclick={() => (other = !other)}><span class={{ open: other }}><Icon name="chevron" size={14} /></span>Set up another app yourself</button>
      {#if other}
        <div transition:slide={{ duration: ms(MOVE) }}>
          <p class="gap">Add this to the app's MCP settings, then restart the app.</p>
          <Command text={setup.config} label="settings for other apps" />
          <p class="gap below">For Claude Code, you can paste this into {setup.shell} instead.</p>
          <Command text={setup.command} label="command for Claude Code" />
        </div>
      {/if}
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
  .app { min-height: 52px; padding: 8px 0; display: flex; align-items: center; justify-content: space-between; gap: 20px; border-bottom: 1px solid var(--line); }
  .app .btn { flex: none; width: 88px; }
  .name { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .other { height: 32px; margin: 10px 0 4px; display: flex; align-items: center; gap: 6px; color: var(--muted); transition: color var(--quick); }
  .other:hover { color: var(--text); }
  .other span { transform: rotate(-90deg); transition: transform var(--move) var(--ease); }
  .other .open { transform: none; }
  .below { margin-top: 14px; }
  .event { height: 38px; display: flex; align-items: center; gap: 14px; border-bottom: 1px solid var(--line); }
  .event .truncate { flex: 1; min-width: 0; }
  .client { font-weight: 500; }
  .bad { color: var(--warn); }
  .time { flex: none; }
</style>
