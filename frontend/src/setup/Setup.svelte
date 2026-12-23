<!-- The window people see when they install, update or remove Slipstream on Windows. -->
<script lang="ts">
  import { onMount } from 'svelte'
  import { Window } from '@wailsio/runtime'
  import { SetupService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import type { SetupInfo } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
  import Icon from '../lib/Icon.svelte'
  import Swap from '../lib/Swap.svelte'
  import Mark from './Mark.svelte'

  type Step = 'ready' | 'working' | 'done' | 'problem'

  const root = document.documentElement
  root.dataset.theme = 'dark'
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches
  if (calm) root.dataset.motion = 'reduced'

  let info = $state<SetupInfo>()
  let step = $state<Step>('ready')
  let folder = $state('')
  let shortcut = $state(false)
  let problem = $state('')
  let git = $state(true)
  let tools = $state(false)
  let adding = $state('') // the name of a tool
  let failed = $state.raw<string[]>([])
  let drawn = $state(0)
  let landed = $state(false)
  let time = $state(calm ? 0 : 800)

  const lacks = $derived(info?.lacks ?? [])
  const noGit = $derived(lacks.some((t) => t.id === 'git'))
  const others = $derived(lacks.filter((t) => t.id !== 'git'))
  const listOf = (names: string[]) => names.join(', ').replace(/, ([^,]*)$/, ' and $1')

  const removing = $derived(info?.mode === 'remove')
  const words = $derived({
    install: { title: 'Install Slipstream', about: 'A fast, modern Git and GitHub client.', go: 'Install', busy: 'Installing', done: 'Slipstream is ready' },
    update: { title: 'Update Slipstream', about: 'Your settings and sign-in stay as they are.', go: 'Update', busy: 'Updating', done: 'Slipstream is up to date' },
    remove: { title: 'Uninstall Slipstream?', about: 'Your repositories and settings stay on this computer.', go: 'Uninstall', busy: 'Removing', done: 'Slipstream is removed' },
  }[info?.mode ?? 'install']!)

  const wait = (ms: number) => new Promise((done) => setTimeout(done, calm ? 0 : ms))

  /** Moves the logo's line. The dot leaves before the line does, and lands after it. */
  async function draw(to: number, over: number) {
    time = calm ? 0 : over
    if (to < 1) landed = false
    drawn = to
    await wait(over)
    if (to === 1) landed = true
  }

  onMount(async () => {
    const found = await SetupService.Info()
    folder = found.folder
    if (found.now) step = 'working'
    info = found
    await wait(180)
    if (!found.now) return void draw(1, 800)
    await draw(1, 600)
    await wait(250)
    await run()
  })

  async function run() {
    step = 'working'
    if (!removing) await draw(0, 380)
    // It is over in a second or two, so the line heads for the end and waits there.
    const moving = draw(removing ? 0.12 : 0.88, 1300)
    problem = await SetupService.Run(folder, shortcut).catch(() => 'Something went wrong. Try again.')
    if (problem) {
      step = 'problem'
      return
    }
    await moving
    failed = []
    for (const t of lacks) {
      if (!(t.id === 'git' ? git : tools)) continue
      adding = t.name
      await SetupService.Add(t.id).catch(() => (failed = [...failed, t.name]))
    }
    adding = ''
    await draw(removing ? 0 : 1, 360)
    step = 'done'
  }

  function again() {
    step = 'ready'
    void draw(1, 500)
  }

  async function choose() {
    const picked = await SetupService.ChooseFolder(folder).catch(() => '')
    if (picked) folder = picked
  }

  async function open() {
    await SetupService.Open().catch(() => {})
    close()
  }

  const close = () => void Window.Close()

  let keyboard = $state(false)

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Tab') keyboard = true
    if (e.key === 'Escape' && (step !== 'working' || adding)) close()
  }

  /** The main button of each screen takes the focus, so Enter always moves on. */
  function focus(node: HTMLElement) {
    node.focus({ preventScroll: true })
  }
</script>

<svelte:window {onkeydown} />

<main class={{ keyboard }}>
  <button class="close" aria-label="Close" title="Close" disabled={step === 'working' && !adding} onclick={close}>
    <svg viewBox="0 0 10 10"><path d="M.5.5l9 9M9.500.5l-9 9" /></svg>
  </button>

  <div class="mark"><Mark {drawn} {landed} {time} /></div>

  {#if info}
    <div class="screen" aria-live="polite">
      <Swap value={step} id={(s) => s} y={8} duration={320}>
        {#snippet children(s)}
          <div class="words">
            {#if s === 'ready'}
              <h1>{words.title}</h1>
              <p>{words.about}</p>
              {#if info?.mode === 'install'}
                <div class="where">
                  <Icon name="folder" size={15} />
                  <span class="path" title={folder}><bdi>{folder}</bdi></span>
                  <button class="change" onclick={choose}>Change</button>
                </div>
                <label>
                  <input type="checkbox" bind:checked={shortcut} />
                  <span class="box"><Icon name="check" size={12} /></span>
                  Add a desktop shortcut
                </label>
                {#if noGit}
                  <label>
                    <input type="checkbox" bind:checked={git} />
                    <span class="box"><Icon name="check" size={12} /></span>
                    Install Git, which Slipstream needs
                  </label>
                {/if}
                {#if others.length}
                  <label title={listOf(others.map((t) => t.name))}>
                    <input type="checkbox" bind:checked={tools} />
                    <span class="box"><Icon name="check" size={12} /></span>
                    Add tools for building releases
                  </label>
                {/if}
                {#if noGit || others.length}
                  <p class="small">{(noGit && git) || tools
                    ? `Downloads ${listOf([...(noGit && git ? ['Git'] : []), ...(tools ? others.map((t) => t.name) : [])])} and accepts the makers' terms. Windows may ask for permission.`
                    : 'You can add these later in Settings, under Tools.'}</p>
                {/if}
              {/if}
              <div class="actions">
                {#if removing}<button class="btn" onclick={close}>Keep it</button>{/if}
                <button class="btn primary" {@attach focus} onclick={run}>{words.go}</button>
              </div>
            {:else if s === 'working'}
              <h1>{adding ? `Adding ${adding}` : words.busy}<span class="dots"><i>.</i><i>.</i><i>.</i></span></h1>
              <p>{adding ? 'This can take a few minutes. Slipstream itself is ready.' : 'This only takes a moment.'}</p>
            {:else if s === 'done'}
              <h1>{words.done}</h1>
              <p>{removing ? 'Thanks for trying it.' : failed.length ? `${listOf(failed)} couldn't be added. You can try again in Settings, under Tools.` : 'You can find it in the Start menu.'}</p>
              <div class="actions">
                {#if removing}
                  <button class="btn primary" {@attach focus} onclick={close}>Close</button>
                {:else}
                  <button class="btn" onclick={close}>Close</button>
                  <button class="btn primary" {@attach focus} onclick={open}>Open Slipstream</button>
                {/if}
              </div>
            {:else}
              <h1>That didn't work</h1>
              <p>{problem}</p>
              <div class="actions">
                <button class="btn" onclick={close}>Close</button>
                <button class="btn primary" {@attach focus} onclick={again}>Try again</button>
              </div>
            {/if}
          </div>
        {/snippet}
      </Swap>
    </div>
    {#if info.version}<footer>Version {info.version}</footer>{/if}
  {/if}
</main>

<style>
  main {
    height: 100%; display: flex; flex-direction: column; align-items: center; position: relative;
    background: radial-gradient(380px 260px at 50% 118px, rgb(203 196 184 / 0.07), transparent), var(--bg);
    box-shadow: inset 0 0 0 1px var(--line); --wails-draggable: drag;
  }
  button, label { --wails-draggable: no-drag; }
  .mark { margin-top: 60px; }
  .screen { width: 100%; flex: 1; margin-top: 26px; }
  .words { height: 100%; display: flex; flex-direction: column; align-items: center; text-align: center; padding: 0 56px; }
  h1 { margin: 0; font-size: 22px; line-height: 1.3; font-weight: 600; letter-spacing: -0.01em; }
  p { margin: 5px 0 0; color: var(--muted); font-size: 13.500px; }

  .where {
    display: flex; align-items: center; gap: 9px; width: 100%; margin-top: 20px; height: 36px;
    padding: 0 5px 0 11px; border-radius: 8px; background: var(--panel); box-shadow: inset 0 0 0 1px var(--line); color: var(--muted);
  }
  /* A long path loses its start, not its end. */
  .path { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; direction: rtl; text-align: left; font-size: 12.500px; }
  .change { height: 26px; padding: 0 10px; border-radius: 6px; color: var(--text); transition: background var(--quick); }
  .change:hover { background: var(--raised); }

  label { display: flex; align-items: center; gap: 8px; margin-top: 12px; align-self: flex-start; cursor: pointer; }
  input { position: absolute; opacity: 0; }
  .box {
    width: 17px; height: 17px; display: grid; place-items: center; border-radius: 5px; color: var(--on-accent);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--muted), transparent 40%); transition: background var(--quick), box-shadow var(--quick);
  }
  .box :global(svg) { transform: scale(0); stroke-width: 3; transition: transform var(--move) var(--ease); }
  input:checked + .box { background: var(--accent); box-shadow: none; }
  input:checked + .box :global(svg) { transform: scale(1); }
  input:focus-visible + .box { outline: 2px solid var(--accent); outline-offset: 2px; }

  .small { align-self: flex-start; min-height: 36px; margin-top: 10px; font-size: 12px; line-height: 1.5; text-align: left; }

  .actions { display: flex; gap: 8px; margin-top: 22px; }
  .actions .btn { height: 36px; min-width: 116px; padding: 0 20px; border-radius: 8px; }
  /* The main button always has the focus, so only outline it for keyboard users. */
  .btn:focus-visible { outline-offset: 2px; }
  main:not(.keyboard) .btn:focus-visible { outline: none; }

  .dots i { font-style: normal; animation: blink 1.2s infinite both; }
  .dots i:nth-child(2) { animation-delay: 160ms; }
  .dots i:nth-child(3) { animation-delay: 320ms; }
  @keyframes blink { 0%, 80%, 100% { opacity: 0.2; } 40% { opacity: 1; } }

  .close {
    position: absolute; z-index: 1; top: 8px; right: 8px; width: 34px; height: 32px; display: grid; place-items: center;
    border-radius: 7px; color: var(--muted); transition: background var(--quick), color var(--quick), opacity var(--move);
  }
  .close:hover:not(:disabled) { background: #c0463c; color: #fff; }
  .close:disabled { opacity: 0; }
  .close svg { width: 10px; height: 10px; fill: none; stroke: currentColor; }
  footer { position: absolute; left: 18px; bottom: 13px; font-size: 11.500px; color: var(--muted); }
</style>
