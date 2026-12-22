import { AboutService, PullService, UpdateService as api } from '../../bindings/github.com/vxpzr/slipstream'
import type { UpdateState } from '../../bindings/github.com/vxpzr/slipstream'
import { pulls, shared } from './pulls.svelte'
import { settings } from './settings.svelte'
import { store, type View } from './store.svelte'

/** What comes back after a restart, besides the repository and the window's place. */
type Page = { view: View; summary: string; body: string; drafts: typeof shared.drafts; unsent: typeof pulls.unsent }

const releases = 'https://github.com/vxpzr/slipstream/releases'

class Updates {
  state = $state.raw<UpdateState>({ step: '', version: '', percent: 0 })
  restarting = $state(false)
  busy = $derived(['checking', 'downloading', 'installing'].includes(this.state.step))
  /** Not while something is running that a restart would cut short. */
  canRestart = $derived(!this.restarting && !store.syncing && !store.committing && !store.joining && !store.makingFork && !store.cloning.busy && !pulls.busy)
  words = $derived.by(() => {
    const { step, version, percent } = this.state
    switch (step) {
      case 'checking': return 'Checking'
      case 'current': return 'You have the latest version.'
      case 'available': return `Version ${version} is out. This copy wasn't installed, so it can't update itself.`
      case 'downloading': return `Downloading version ${version}: ${percent}%`
      case 'installing': return `Installing version ${version}`
      case 'ready': return `Version ${version} is ready. Restart to use it.`
      case 'problem': return version ? `Version ${version} couldn't be installed. Try again.` : "Couldn't check for updates. Are you online?"
      default: return 'New versions come from GitHub.'
    }
  })
  #touched = false

  /** Runs once, as the app opens. */
  async start() {
    const touch = () => (this.#touched = true)
    for (const event of ['pointerdown', 'keydown', 'wheel']) window.addEventListener(event, touch, { capture: true, once: true })

    const back = await api.Resumed().catch(() => null)
    if (back) {
      this.#resume(back.page)
      const { version } = await AboutService.Get()
      store.toast(`Updated to version ${version}`, { label: "What's new", run: () => this.notes(version) })
      return // it has only just updated
    }
    if (settings.values.autoUpdate) void this.#quietly()
  }

  #resume(page: string) {
    try {
      const { view, summary, body, drafts, unsent } = JSON.parse(page) as Page
      store.view = view
      store.summary = summary
      store.body = body
      shared.drafts = drafts
      pulls.unsent = unsent
    } catch (e) {
      console.error(e) // nothing to bring back
    }
  }

  async #quietly() {
    if (!(await AboutService.Get()).installed) return
    await this.check()
    if (this.state.step === 'problem') this.state = { step: '', version: '', percent: 0 }
    // Nobody has started using it yet, so finish now. Otherwise the button waits.
    if (this.state.step === 'ready' && !this.#touched && this.canRestart) await this.restart()
  }

  async check() {
    if (this.busy) return
    this.state = { step: 'checking', version: '', percent: 0 }
    const timer = setInterval(() => void api.State().then((s) => { if (this.busy && s.step) this.state = s }), 150)
    try {
      this.state = await api.Check()
    } catch (e) {
      console.error(e)
      this.state = { step: 'problem', version: '', percent: 0 }
    } finally {
      clearInterval(timer)
    }
  }

  async restart() {
    if (!this.canRestart) return
    this.restarting = true
    const page: Page = { view: store.view, summary: store.summary, body: store.body, drafts: shared.drafts, unsent: pulls.unsent }
    try {
      await api.Restart({ repo: store.repo?.path ?? '', page: JSON.stringify(page), x: 0, y: 0, width: 0, height: 0, maximised: false })
    } catch (e) {
      this.restarting = false
      store.fail(e)
    }
  }

  notes(version = this.state.version) {
    void PullService.OpenLink(version ? `${releases}/tag/v${version}` : releases).catch((e) => store.fail(e))
  }
}

export const updates = new Updates()
