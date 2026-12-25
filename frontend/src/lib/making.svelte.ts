import { Events } from '@wailsio/runtime'
import { ReleaseService as api, FixService, RepoService } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { BuildPlan } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Release } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
import { builds } from './builds.svelte'
import { releases } from './releases.svelte'
import { store } from './store.svelte'

export type { BuildPlan }
type Step = { name: string; command: boolean; percent: number; state: string; started: number; finished: number }
export type Job = { release: number; tag: string; system: string; computer: string; github: boolean; state: string; error: string; asking: boolean; steps: Step[]; ready: boolean; sandbox: '' | 'hidden' | 'shown' }
/** A build that this computer does for a paired one. */
export type Guest = { id: string; computer: string; repo: string; tag: string; state: string; step: string; asking: boolean; commands: string[]; clean: string[]; network: boolean; lacks: string[] }

const KEPT = 2000 // lines of each step
export const systemName = (system: string) => ({ windows: 'Windows', mac: 'Mac', linux: 'Linux' })[system] ?? system

export const listOf = (names: string[]) => names.join(', ').replace(/, ([^,]*)$/, ' and $1')

/** Building the files of a release, on this computer or on a paired one. */
class Making {
  /** The last build for each system. */
  jobs = $state.raw<Record<string, Job>>({})
  logs = $state.raw<Record<string, string[]>>({})
  /** Steps the user opened or closed. The rest follow what is happening. */
  open = $state.raw<Record<string, boolean>>({})
  plan = $state.raw<{ id: string; plan: BuildPlan } | null>(null)
  asking = $state.raw<{ release: Release; plan: BuildPlan } | null>(null)
  guest = $state.raw<Guest | null>(null)
  busy = $state(false)
  #planId = 0

  constructor() {
    Events.On('release-build', (e: { data: Job }) => this.#changed(e.data))
    Events.On('release-output', (e: { data: { system: string; step: number; lines: string[] } }) => {
      const { system, step, lines } = e.data
      const key = `${system}|${step}`
      this.logs = { ...this.logs, [key]: [...(this.logs[key] ?? []), ...lines].slice(-KEPT) }
    })
    Events.On('guest-build', (e: { data: Guest }) => {
      const g = e.data
      this.guest = g.state === 'running' ? g : null
      if (g.state === 'passed') store.toast(`Built ${g.repo} ${g.tag} for ${g.computer}`)
      if (g.state === 'failed' && g.lacks?.length) store.toast(`To build ${g.repo} for ${g.computer}, this computer needs ${listOf(g.lacks)} first.`, { label: 'Set up', run: store.showTools }, true)
    })
  }

  #changed(now: Job) {
    this.jobs = { ...this.jobs, [now.system]: now }
    if (now.state === 'running') return
    void releases.refresh()
    if (now.state === 'stopped') return
    const ok = now.state === 'passed'
    if (!ok && store.view === 'releases') return // the page says so
    store.toast(ok ? `Added the ${systemName(now.system)} build to ${now.tag}` : `The ${systemName(now.system)} build of ${now.tag} failed`,
      store.view === 'releases' ? undefined : { label: 'Show', run: () => { releases.picked = now.release; store.view = 'releases' } }, !ok)
  }

  of(r: Release, system: string) {
    const job = this.jobs[system]
    return job?.release === r.id ? job : null
  }

  going(r: Release) {
    return Object.values(this.jobs).some((j) => j.release === r.id && j.state === 'running')
  }

  isOpen(job: Job, step: number) {
    const state = job.steps[step]?.state
    return this.open[`${job.system}|${step}`] ?? (state === 'running' || state === 'failed')
  }

  toggle(job: Job, step: number) {
    this.open = { ...this.open, [`${job.system}|${step}`]: !this.isOpen(job, step) }
  }

  /** Leaves out what belongs to a system's last build, except for its first `keep` steps. */
  #without<T>(all: Record<string, T>, system: string, keep = 0) {
    return Object.fromEntries(Object.entries(all).filter(([key]) => {
      const [of, step] = key.split('|')
      return of !== system || Number(step) < keep
    }))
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

  /** Builds a draft for a system. For this computer's own, it asks first if these commands
   *  haven't been allowed before. A paired computer asks there, and GitHub doesn't need to. */
  async start(r: Release, plan: BuildPlan, system: string, sure = false, github = false) {
    const repo = store.repo?.path
    const { slug } = builds
    if (!repo || !slug) return
    const last = this.of(r, system)
    if (last?.ready) github = last.github // only the sending is left
    const here = !github && plan.systems?.find((s) => s.system === system)?.here
    if (here && !plan.allowed && !sure) {
      this.asking = { release: r, plan }
      return
    }
    await this.#run(async () => {
      const before = this.logs
      this.open = this.#without(this.open, system)
      this.logs = this.#without(before, system, last?.ready ? last.steps.length - 1 : 0)
      try {
        if (github) await api.BuildOnGitHub(repo, slug, r.id, system)
        else await api.Build(repo, slug, r.id, system, here ? plan.key : '')
      } catch (e) {
        this.logs = before
        void this.look(r)
        throw e
      }
      if (here && this.plan?.plan === plan) this.plan = { id: this.plan.id, plan: { ...plan, allowed: true } }
    })
    this.asking = null
  }

  /** Offers to turn on Windows Sandbox. */
  async sandbox() {
    store.fixing ??= await FixService.Sandbox()
  }

  /** Shows the Sandbox that a build is tested in, or hides it again. */
  showSandbox(show: boolean) {
    void api.ShowSandbox(show)
  }

  stop(system: string) {
    void api.StopBuild(system)
  }

  answer(yes: boolean) {
    const { guest } = this
    if (!guest) return
    this.guest = { ...guest, asking: false }
    void api.AnswerGuest(guest.id, yes)
  }

  stopGuest() {
    if (this.guest) void api.StopGuest(this.guest.id)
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
