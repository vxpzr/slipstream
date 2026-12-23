import { Events } from '@wailsio/runtime'
import { ReleaseService as api, RepoService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { BuildPlan } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Release } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
import { builds } from './builds.svelte'
import { releases } from './releases.svelte'
import { store } from './store.svelte'

export type { BuildPlan }
type Step = { name: string; command: boolean; state: string; started: number; finished: number }
type State = { release: number; tag: string; system: string; state: string; error: string; steps: Step[]; percent: number; ready: boolean }

const KEPT = 2000 // lines of each step
export const systemName = (system: string) => ({ windows: 'Windows', mac: 'Mac', linux: 'Linux' })[system] ?? system

/** Building the files of a release on this computer. */
class Making {
  state = $state.raw<State | null>(null)
  logs = $state.raw<Record<number, string[]>>({})
  /** Steps the user opened or closed. The rest follow what is happening. */
  open = $state.raw<Record<number, boolean>>({})
  plan = $state.raw<{ id: string; plan: BuildPlan } | null>(null)
  asking = $state.raw<{ release: Release; plan: BuildPlan } | null>(null)
  busy = $state(false)
  #planId = 0

  constructor() {
    Events.On('release-build', (e: { data: State }) => this.#changed(e.data))
    Events.On('release-output', (e: { data: { release: number; step: number; lines: string[] } }) => {
      const { step, lines } = e.data
      this.logs = { ...this.logs, [step]: [...(this.logs[step] ?? []), ...lines].slice(-KEPT) }
    })
  }

  #changed(now: State) {
    this.state = now
    if (now.state === 'running') return
    void releases.refresh()
    if (now.state === 'stopped') return
    const ok = now.state === 'passed'
    if (!ok && store.view === 'releases') return // the page says so
    store.toast(ok ? `Added the ${systemName(now.system)} build to ${now.tag}` : `The ${systemName(now.system)} build of ${now.tag} failed`,
      store.view === 'releases' ? undefined : { label: 'Show', run: () => { releases.picked = now.release; store.view = 'releases' } }, !ok)
  }

  of(r: Release) {
    return this.state?.release === r.id ? this.state : null
  }

  isOpen(step: number) {
    const state = this.state?.steps[step]?.state
    return this.open[step] ?? (state === 'running' || state === 'failed')
  }

  toggle(step: number) {
    this.open = { ...this.open, [step]: !this.isOpen(step) }
  }

  idOf = (r: Release) => `${releases.key}|${r.id}|${r.commit}`

  /** Looks at how a draft can be built. It keeps the last answer until there is a new one. */
  async look(r: Release) {
    const id = ++this.#planId
    const repo = store.repo?.path
    if (!repo || !builds.slug) return
    try {
      const plan = await api.Plan(repo, builds.slug, r.commit)
      if (id === this.#planId && plan) this.plan = { id: this.idOf(r), plan }
    } catch (e) {
      if (id === this.#planId) store.fail(e)
    }
  }

  async #run(what: () => Promise<unknown>) {
    if (this.busy) return
    this.busy = true
    try {
      await what()
      return true
    } catch (e) {
      store.fail(e)
    } finally {
      this.busy = false
    }
  }

  /** Builds a draft, after asking if these commands haven't been allowed before. */
  async start(r: Release, plan: BuildPlan, sure = false) {
    const repo = store.repo?.path
    const { slug } = builds
    if (!repo || !slug) return
    if (!plan.allowed && !sure) {
      this.asking = { release: r, plan }
      return
    }
    await this.#run(async () => {
      const again = this.of(r)?.ready
      const before = this.logs
      const last = (this.state?.steps.length ?? 1) - 1
      this.open = {}
      this.logs = again ? { ...before, [last]: [] } : {}
      try {
        await api.Build(repo, slug, r.id, plan.key)
      } catch (e) {
        this.logs = before
        void this.look(r)
        throw e
      }
      if (this.plan?.plan === plan) this.plan = { id: this.plan.id, plan: { ...plan, allowed: true } }
    })
    this.asking = null
  }

  stop() {
    void api.StopBuild()
  }

  /** Writes a first release file, and opens it if there is an editor. */
  async setUp(r: Release) {
    const repo = store.repo?.path
    if (!repo) return
    await this.#run(async () => {
      const file = await api.WriteRecipe(repo)
      await this.look(r)
      if (await RepoService.Editor()) await RepoService.OpenIn(repo, file, false)
      else await RepoService.ShowFile(repo, file)
    })
  }

  /** Makes a draft be about the newest commit on GitHub. */
  async move(r: Release, commit: string) {
    const { slug } = builds
    if (!slug) return
    if (await this.#run(async () => void (await api.Move(slug, r.id, commit)))) store.toast(`${r.tag} is for the newest commit now`)
    await releases.refresh()
  }
}

export const making = new Making()
