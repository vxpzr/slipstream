<!-- Something outside Slipstream is missing. Offers to put it right, or how to do it by hand. -->
<script lang="ts">
  import { untrack } from 'svelte'
  import { slide } from 'svelte/transition'
  import { FixService as api, PullService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { Fix } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Command from './Command.svelte'
  import Dialog from './Dialog.svelte'
  import Progress from './Progress.svelte'
  import { MOVE, ms } from './motion'
  import { store } from './store.svelte'

  let { fix }: { fix: Fix } = $props()
  let step = $state<'ask' | 'running' | 'started' | 'restart'>('ask')
  let problem = $state('')
  let name = $state(untrack(() => fix.name))
  let email = $state('')
  let alive = true
  $effect(() => () => void (alive = false))

  const quote = (s: string) => (fix.shell === 'PowerShell' ? `'${s.replaceAll("'", "''")}'` : `'${s.replaceAll("'", `'\\''`)}'`)
  const command = $derived(fix.identity
    ? `git config --global user.name ${quote(name.trim() || 'Your Name')}\ngit config --global user.email ${quote(email.trim() || 'you@example.com')}` : fix.command)
  const ready = $derived(step !== 'running' && (!fix.identity || (name.trim() !== '' && email.includes('@'))))
  const close = () => (store.fixing = null)
  const said = (e: unknown) => (e instanceof Error ? e.message : String(e))

  async function run() {
    if (!ready) return
    step = 'running'
    problem = ''
    try {
      const how = await api.Run(fix.id, name, email)
      if (!alive) return
      if (how === 'done') return void store.fixed(fix)
      step = how === 'started' || how === 'restart' ? how : 'ask'
    } catch (e) {
      if (!alive) return store.fail(e)
      problem = said(e)
      step = 'ask'
    }
  }

  async function again() {
    if (await api.Fixed(fix.id).catch(() => false)) return store.fixed(fix)
    problem = "That hasn't worked yet. If it is still installing, wait for it to finish."
  }
</script>

<Dialog title={fix.title} width={540} onclose={close}>
  <p>{fix.text}</p>
  {#if fix.identity}
    <form onsubmit={(e) => { e.preventDefault(); void run() }}>
      <label>Name<input class="field" bind:value={name} autocomplete="off" spellcheck="false" /></label>
      <label>Email<input class="field" type="email" bind:value={email} autocomplete="off" spellcheck="false" placeholder="you@example.com" /></label>
      <button hidden aria-label="Save"></button>
    </form>
  {/if}
  <p class="muted">{fix.note}</p>
  {#if command}
    <h2>{fix.run ? `Or paste this into ${fix.shell} yourself` : `Paste this into ${fix.shell}`}</h2>
    <Command text={command} label="command" />
  {/if}
  {#if step === 'running'}
    <div class="wait" transition:slide={{ duration: ms(MOVE) }}><Progress percent={0} waiting label="Running" /><span class="muted">Running. This can take a few minutes.</span></div>
  {:else if step === 'started'}
    <p transition:slide={{ duration: ms(MOVE) }}>Finish in the window that opened, then choose {fix.id.startsWith('tool-') ? 'Look again' : 'Try again'}.</p>
  {:else if step === 'restart'}
    <p transition:slide={{ duration: ms(MOVE) }}>It’s on. Restart your computer when it suits you, and it’s ready to use.</p>
  {/if}
  {#if problem}<p class="problem" role="alert" transition:slide={{ duration: ms(MOVE) }}>{problem}</p>{/if}
  <div class="acts">
    {#if fix.link}<button class="btn link" onclick={() => store.browse(fix.link)}>{fix.page}</button>{/if}
    {#if step === 'restart'}<button class="btn primary" onclick={close}>Done</button>
    {:else if !fix.identity && fix.id !== 'sandbox'}<button class={['btn', { primary: !fix.run || step === 'started' }]} disabled={step === 'running'} onclick={again}>{fix.id.startsWith('tool-') ? 'Look again' : 'Try again'}</button>{/if}
    {#if fix.run && step !== 'started' && step !== 'restart'}<button class="btn primary" disabled={!ready} onclick={run}>{fix.label}</button>{/if}
  </div>
</Dialog>

<style>
  p { margin: 12px 0 0; line-height: 1.5; overflow-wrap: anywhere; }
  h2 { margin: 18px 0 8px; font-size: 12px; font-weight: 500; color: var(--muted); }
  form { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin-top: 16px; }
  label { display: grid; gap: 6px; font-size: 12px; color: var(--muted); }
  .problem { color: var(--warn); white-space: pre-line; }
  .wait { padding-top: 16px; display: grid; gap: 8px; font-size: 12px; }
  .acts { display: flex; justify-content: flex-end; gap: 8px; margin-top: 22px; }
  .link { margin-right: auto; }
</style>
