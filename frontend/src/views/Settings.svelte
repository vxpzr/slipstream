<script lang="ts" module>
  // Kept while the app is open, so coming back lands in the same place.
  let section = $state<'appearance' | 'general' | 'agents' | 'keyboard' | 'account' | 'about'>('appearance')
</script>

<script lang="ts">
  import { slide } from 'svelte/transition'
  import { AboutService, PullService } from '../../bindings/github.com/vxpzr/slipstream'
  import type { Diff } from '../lib/store.svelte'
  import AgentSettings from '../lib/AgentSettings.svelte'
  import Avatar from '../lib/Avatar.svelte'
  import Dialog from '../lib/Dialog.svelte'
  import DiffView from '../lib/DiffView.svelte'
  import Progress from '../lib/Progress.svelte'
  import Swap from '../lib/Swap.svelte'
  import Tabs from '../lib/Tabs.svelte'
  import { chord, commands, keys } from '../lib/keys.svelte'
  import { MOVE, appear, ms } from '../lib/motion'
  import { settings } from '../lib/settings.svelte'
  import { store } from '../lib/store.svelte'
  import { updates } from '../lib/updates.svelte'

  const sections = [
    { key: 'appearance', label: 'Appearance' }, { key: 'general', label: 'Git and GitHub' },
    { key: 'agents', label: 'AI apps' }, { key: 'keyboard', label: 'Keyboard' }, { key: 'account', label: 'Account' },
    { key: 'about', label: 'About' },
  ] as const
  const groups = [...new Set(commands.map((c) => c.group))]
  const fixed = [
    ['Move through a list', '↑ ↓'], ['Stage or unstage the selected file', 'Space or Enter'], ['Close a menu or dialog', 'Esc'],
  ]
  const v = $derived(settings.values)
  let issue = $state({ id: '', text: '' })
  let about = $state({ version: '', installed: false, updates: false })
  let removing = $state(false)
  let leaving = $state(false)
  void AboutService.Get().then((a) => (about = a)).catch(() => {})

  const sample = {
    lines: [
      { k: ' ', o: 1, n: 1, t: 'function total(items) {' },
      { k: '-', o: 2, n: 0, t: '\treturn items.reduce((sum, i) => sum + i.price, 0)' },
      { k: '+', o: 0, n: 2, t: '\tconst paid = items.filter((i) => i.status !== "refunded")' },
      { k: '+', o: 0, n: 3, t: '\treturn paid.reduce((sum, i) => sum + i.price, 0)' },
      { k: ' ', o: 3, n: 4, t: '}' },
    ],
  } as Diff

  function record(e: KeyboardEvent, id: string) {
    if (keys.recording !== id || (e.key === 'Tab' && !e.ctrlKey)) return
    e.preventDefault()
    e.stopPropagation()
    if (e.key === 'Escape') return void (keys.recording = null)
    if (e.key === 'Backspace' || e.key === 'Delete') {
      keys.set(id, '')
      return void (keys.recording = null)
    }
    const pressed = chord(e)
    if (!pressed) return
    const text = keys.problem(id, pressed)
    issue = { id, text }
    if (text) return
    keys.set(id, pressed)
    keys.recording = null
  }

  async function uninstall() {
    leaving = true
    await AboutService.Uninstall().catch((e) => {
      store.fail(e)
      removing = leaving = false
    })
  }

  function listen(id: string) {
    issue = { id: '', text: '' }
    keys.recording = keys.recording === id ? null : id
  }
</script>

{#snippet toggle(label: string, on: boolean, change: (on: boolean) => void)}
  <button class={['switch', { on }]} role="switch" aria-checked={on} aria-label={label} onclick={() => change(!on)}><span></span></button>
{/snippet}

<div class="view">
  <nav aria-label="Settings">
    <h1>Settings</h1>
    <div class="sections">
      <div class="highlight" style:transform="translateY({sections.findIndex((s) => s.key === section) * 36}px)"></div>
      {#each sections as s}
        <button class={{ on: section === s.key }} aria-current={section === s.key ? 'page' : undefined} onclick={() => (section = s.key)}>{s.label}</button>
      {/each}
    </div>
  </nav>
  <div class="page">
    <Swap value={section} id={(s) => s} y={8}>
      {#snippet children(s)}
        <div class="scroll"><div class="column">
          {#if s === 'appearance'}
            <div class="row">
              <div><strong>Theme</strong><p>System follows your computer's setting.</p></div>
              <Tabs label="Theme" value={v.theme} onchange={(theme) => settings.set({ theme })}
                options={[{ key: 'system', label: 'System' }, { key: 'dark', label: 'Dark' }, { key: 'light', label: 'Light' }]} />
            </div>
            <div class="row">
              <div><strong>Reduce motion</strong><p>Turns animations off. This is always on if your computer asks for it.</p></div>
              {@render toggle('Reduce motion', v.motion === 'reduced', (on) => settings.set({ motion: on ? 'reduced' : 'system' }))}
            </div>
            <div class="row">
              <div><strong>Code size</strong></div>
              <Tabs label="Code size" value={String(v.codeSize)} onchange={(n) => settings.set({ codeSize: Number(n) })}
                options={['11', '12', '13', '14', '16'].map((key) => ({ key, label: key }))} />
            </div>
            <div class="row">
              <div><strong>Tab width</strong><p>How many spaces a tab takes up.</p></div>
              <Tabs label="Tab width" value={String(v.tabSize)} onchange={(n) => settings.set({ tabSize: Number(n) })}
                options={['2', '4', '8'].map((key) => ({ key, label: key }))} />
            </div>
            <div class="row">
              <div><strong>Join code symbols</strong><p>Draws pairs such as =&gt; and !== as one sign. Turn it off to see exactly what was typed.</p></div>
              {@render toggle('Join code symbols', v.ligatures, (ligatures) => settings.set({ ligatures }))}
            </div>
            <div class="sample" style:height="{settings.lineHeight * 5 + 38}px"><DiffView diff={sample} path="sample.js" /></div>
          {:else if s === 'general'}
            <div class="row">
              <div><strong>Open the last repository at launch</strong></div>
              {@render toggle('Open the last repository at launch', v.reopenLast, (reopenLast) => settings.set({ reopenLast }))}
            </div>
            <div class="row">
              <div><strong>Check commits for secrets</strong><p>Asks before you commit something that looks like a password or key, or a file too large for GitHub. Nothing leaves your computer.</p></div>
              {@render toggle('Check commits for secrets', v.checkCommit, (checkCommit) => settings.set({ checkCommit }))}
            </div>
            <div class="row">
              <div><strong>Fetch in the background</strong><p>Checks the open repository for new commits. It never changes your files.</p></div>
              <Tabs label="Fetch in the background" value={String(v.autoFetch)} onchange={(n) => settings.set({ autoFetch: Number(n) })}
                options={[{ key: '0', label: 'Off' }, { key: '5', label: '5 min' }, { key: '15', label: '15 min' }, { key: '60', label: '1 hour' }]} />
            </div>
            <div class="row">
              <div><strong>Merge pull requests with</strong><p>The first choice when you merge. Repository uses each project's own default.</p></div>
              <Tabs label="Merge pull requests with" value={v.mergeMethod} onchange={(mergeMethod) => settings.set({ mergeMethod })}
                options={[{ key: 'repo', label: 'Repository' }, { key: 'merge', label: 'Merge' }, { key: 'squash', label: 'Squash' }, { key: 'rebase', label: 'Rebase' }]} />
            </div>
          {:else if s === 'agents'}
            <AgentSettings />
          {:else if s === 'keyboard'}
            <div class="intro">
              <p>Click a shortcut, then press the new keys. Backspace removes it, and Esc cancels.</p>
              <button class="btn" disabled={!Object.keys(v.keys ?? {}).length} onclick={() => { keys.reset(); issue = { id: '', text: '' } }}>Reset all</button>
            </div>
            {#each groups as group}
              <h2>{group}</h2>
              {#each commands.filter((c) => c.group === group) as c (c.id)}
                <div class="key">
                  <span class="name">{c.label}</span>
                  {#if issue.id === c.id && issue.text}<span class="issue" role="alert" transition:appear>{issue.text}</span>{/if}
                  {#if keys.changed(c.id)}
                    <button class="reset" transition:appear aria-label="Reset {c.label}" onclick={() => (issue = { id: c.id, text: keys.reset(c.id) })}>Reset</button>
                  {/if}
                  <button class={['chord', { live: keys.recording === c.id, none: !keys.binding(c.id) }]} aria-label="{c.label}: {keys.label(c.id) || 'no shortcut'}"
                    onclick={() => listen(c.id)} onkeydown={(e) => record(e, c.id)} onblur={() => { if (keys.recording === c.id) keys.recording = null }}>
                    {keys.recording === c.id ? 'Press keys' : keys.label(c.id) || 'None'}
                  </button>
                </div>
              {/each}
            {/each}
            <h2>Always the same</h2>
            {#each fixed as [name, press]}<div class="key"><span class="name">{name}</span><span class="muted">{press}</span></div>{/each}
          {:else if s === 'about'}
            <div class="row">
              <div><strong>Slipstream {about.version}</strong><p>Free and open source, under the MIT licence.</p></div>
              <button class="btn" onclick={() => PullService.OpenLink('https://github.com/vxpzr/slipstream').catch((e) => store.fail(e))}>View on GitHub</button>
            </div>
            <div class="row">
              <div class="updates"><strong>Updates</strong><p>{updates.words}</p>
                {#if updates.arriving}
                  <div class="bar" transition:slide={{ duration: ms(MOVE) }}><Progress percent={updates.state.percent} waiting={updates.state.step !== 'downloading'} label={updates.doing} /></div>
                {/if}
              </div>
              {#if updates.state.step === 'ready'}
                <button class="btn primary" disabled={!updates.canRestart} onclick={() => updates.restart()}>Restart now</button>
              {:else if updates.state.step === 'available'}
                <button class="btn" onclick={() => updates.notes()}>See it on GitHub</button>
              {:else}
                <button class="btn" disabled={updates.busy} onclick={() => updates.check()}>Check for updates</button>
              {/if}
            </div>
            <div class="row">
              <div><strong>{about.updates ? 'Update automatically' : 'Look for updates'}</strong><p>Checks GitHub each time Slipstream opens{about.updates ? ', and installs new versions' : ''}.</p></div>
              {@render toggle(about.updates ? 'Update automatically' : 'Look for updates', v.autoUpdate, (autoUpdate) => settings.set({ autoUpdate }))}
            </div>
            {#if about.installed}
              <div class="row">
                <div><strong>Uninstall</strong><p>Removes Slipstream from this computer. Your repositories and settings stay.</p></div>
                <button class="btn" onclick={() => (removing = true)}>Uninstall</button>
              </div>
            {/if}
          {:else if store.account}
            <div class="row">
              <div class="who"><Avatar login={store.account.login} src={store.account.avatar} size={36} />
                <div><strong>{store.account.name || store.account.login}</strong><p>{store.account.login} on GitHub</p></div></div>
              <button class="btn" onclick={() => store.signOut()}>Sign out</button>
            </div>
            <div class="row">
              <div><strong>Access to your account</strong><p>Signing out removes the sign-in from this computer. To withdraw Slipstream's access completely, do it on GitHub.</p></div>
              <button class="btn" onclick={() => PullService.OpenLink('https://github.com/settings/applications').catch((e) => store.fail(e))}>Manage on GitHub</button>
            </div>
          {:else}
            <div class="row">
              <div><strong>Not signed in</strong><p>Sign in to read, review and merge pull requests.</p></div>
              <button class="btn primary" onclick={() => (store.signingIn = true)}>Sign in to GitHub</button>
            </div>
          {/if}
        </div></div>
      {/snippet}
    </Swap>
  </div>
</div>

{#if removing}
  <Dialog title="Uninstall Slipstream?" width={440} onclose={() => (removing = false)}>
    <p class="ask">Slipstream will close and be removed from this computer. Your repositories and settings stay.</p>
    <div class="buttons">
      <button class="btn" onclick={() => (removing = false)}>Cancel</button>
      <button class="btn danger" disabled={leaving} onclick={uninstall}>{leaving ? 'Closing Slipstream' : 'Uninstall'}</button>
    </div>
  </Dialog>
{/if}

<style>
  .view { height: 100%; display: flex; }
  nav { flex: none; width: 200px; padding: 16px 8px; border-right: 1px solid var(--line); }
  h1 { margin: 0 11px 14px; font-size: 16px; font-weight: 600; }
  .sections { position: relative; }
  .highlight { position: absolute; inset: 0 0 auto; height: 36px; border-radius: 8px; background: var(--accent-soft); transition: transform var(--move) var(--ease); }
  nav button { position: relative; width: 100%; height: 36px; padding: 0 11px; border-radius: 8px; text-align: left; color: var(--muted); transition: color var(--quick); }
  nav button:hover, nav .on { color: var(--text); }
  .page { flex: 1; min-width: 0; }
  .scroll { height: 100%; overflow: auto; }
  .column { max-width: 760px; padding: 10px 28px 40px; }
  .row { min-height: 68px; padding: 14px 0; display: flex; align-items: center; justify-content: space-between; gap: 28px; border-bottom: 1px solid var(--line); }
  .row > :global(:last-child) { flex: none; }
  strong { font-weight: 500; }
  p { margin: 2px 0 0; color: var(--muted); }
  .switch { width: 38px; height: 22px; padding: 3px; border-radius: 11px; background: color-mix(in srgb, var(--text), transparent 80%); transition: background var(--move); }
  .switch span { display: block; width: 16px; height: 16px; border-radius: 50%; background: var(--text); transition: transform var(--move) var(--ease), background var(--move); }
  .switch.on { background: var(--accent); }
  .switch.on span { transform: translateX(16px); background: var(--on-accent); }
  .switch:focus-visible { outline-offset: 2px; }
  .sample { margin-top: 20px; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
  .intro { padding: 14px 0 0; display: flex; align-items: center; justify-content: space-between; gap: 20px; }
  h2 { margin: 24px 0 6px; font-size: 13px; font-weight: 600; }
  .key { height: 40px; display: flex; align-items: center; gap: 12px; border-bottom: 1px solid var(--line); }
  .name { flex: 1; white-space: nowrap; }
  .issue { color: var(--warn); font-size: 12px; text-align: right; }
  .reset { color: var(--muted); font-size: 12px; transition: color var(--quick); }
  .reset:hover { color: var(--text); }
  .chord { flex: none; min-width: 112px; height: 28px; padding: 0 12px; border-radius: 7px; background: var(--raised); box-shadow: inset 0 0 0 1px var(--line); font-size: 12px; transition: background var(--quick), box-shadow var(--quick); }
  .chord:hover { background: var(--line); }
  .none { color: var(--muted); }
  .live { background: var(--accent-soft); box-shadow: inset 0 0 0 1.5px var(--accent); }
  .updates { flex: 1; max-width: 420px; }
  .bar { padding-top: 9px; }
  .ask { margin: 10px 0 0; line-height: 1.5; }
  .buttons { display: flex; justify-content: flex-end; gap: 8px; margin-top: 20px; }
  .danger { background: #b5473d; color: #fff; box-shadow: none; font-weight: 600; }
  .danger:hover:not(:disabled) { background: #c4544a; }
  .who { display: flex; align-items: center; gap: 12px; }
</style>
