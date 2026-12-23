import { AboutService, UpdateService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Changes, UpdateState } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import { pulls, shared } from './pulls.svelte'
import { settings } from './settings.svelte'
import { store, type View } from './store.svelte'
import { isMac } from './WindowControls.svelte'

/** What comes back after a restart, besides the repository and the window's place. */
type Page = { view: View; summary: string; body: string; drafts: typeof shared.drafts; unsent: typeof pulls.unsent }

const releases = 'https://github.com/vxpzr/slipstream/releases'

class Updates {
  state = $state.raw<UpdateState>({ step: '', version: '', percent: 0 })
  restarting = $state(false)
  /** What the version that isn't running yet brings. */
  coming = $state.raw<Changes[]>([])
  /** The version before this one, from an update until its changelog has been seen. */
  updatedFrom = $state('')
  #from: View = 'changes'
  #version = ''
  busy = $derived(['checking', 'downloading', 'installing'].includes(this.state.step))
  /** From the first byte of a new version until the app closes for it. */
  arriving = $derived(this.restarting || this.state.step === 'downloading' || this.state.step === 'installing')
  doing = $derived(this.restarting ? 'Restarting' : this.state.step === 'installing' ? 'Installing update' : 'Downloading update')
  /** Not while something is running that a restart would cut short. */
  canRestart = $derived(!this.restarting && !store.syncing && !store.committing && !store.joining && !store.makingFork && !store.cloning.busy && !pulls.busy)
  words = $derived.by(() => {
    if (this.restarting) return 'Restarting to finish the update'
    const { step, version, percent } = this.state
    switch (step) {
      case 'checking': return 'Checking'
      case 'current': return 'You have the latest version.'
      case 'available': return `Version ${version} is out. This copy can't update itself, so download it from GitHub.`
      case 'downloading': return `Downloading version ${version}: ${percent}%`
      case 'installing': return `Installing version ${version}`
      case 'ready': return `Version ${version} is ready. Restart to use it.`
      case 'problem': return version ? `Version ${version} couldn't be installed. Try again.` : "Couldn't check for updates. Are you online?"
      default: return 'New versions come from GitHub.'
    }
  })
  /** Runs once, as the app opens. */
  async start() {
    const back = await api.Resumed().catch(() => null)
    if (back) this.#resume(back.page)
    await this.#welcome(!!back)
    if (back) return // it has only just updated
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

  /** Gets a new version ready. Only the person using the app restarts it. */
  async #quietly() {
    await this.check()
    if (this.state.step === 'problem') {
      const { version } = this.state
      this.state = { step: '', version: '', percent: 0 }
      if (version) store.toast(`Version ${version} couldn't be installed. Slipstream will try again next time it opens.`)
    }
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
    const page: Page = { view: store.view === 'changelog' ? this.#from : store.view, summary: store.summary, body: store.body, drafts: shared.drafts, unsent: pulls.unsent }
    try {
      await api.Restart({ repo: store.repo?.path ?? '', page: JSON.stringify(page), x: 0, y: 0, width: 0, height: 0, maximised: false })
    } catch (e) {
      this.restarting = false
      store.fail(e)
    }
  }

  /** After an update, opens the changelog. It does so again next time if nobody left that page. */
  async #welcome(restarted: boolean) {
    const version = await AboutService.Get().then((a) => a.version, () => '')
    if (!version) return
    this.#version = version
    // Version 0.1.1 and older kept no note of what they were.
    const last = localStorage.getItem('version') ?? (restarted || store.recents.length ? '0.1.1' : version)
    if (version.localeCompare(last, undefined, { numeric: true }) > 0) {
      this.updatedFrom = last
      this.changelog()
    } else {
      // The Windows installer has asked by now. A Mac has none.
      if (isMac && !localStorage.getItem('version')) store.toast('Do you build releases? Slipstream can set up the tools for that.', { label: 'Look', run: store.showTools })
      localStorage.setItem('version', version)
    }
  }

  /** Called when the changelog closes. */
  seen() {
    this.updatedFrom = ''
    if (this.#version) localStorage.setItem('version', this.#version)
  }

  changelog() {
    if (store.view !== 'changelog') this.#from = store.view
    store.view = 'changelog'
    if (this.state.step !== 'ready' && this.state.step !== 'available') return
    const { version } = this.state
    if (this.coming[0]?.version !== version) void api.Coming().then((c) => (this.coming = c ?? []), (e) => console.warn(e))
  }

  /** Goes back to where the changelog was opened from. */
  leave() {
    store.view = this.#from
  }

  get page() { return `${releases}/tag/v${this.state.version}` }
}

export const updates = new Updates()
