import { PullService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Slug } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import type { Build, Job, JobStep, StepLog } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
import { store } from './store.svelte'

export type { Build, Job, JobStep, StepLog }

const LIVE_MS = 8_000
const IDLE_MS = 120_000

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
export const going = (state: string) => state === 'running' || state === 'waiting'

/** GitHub Actions for the open repository. */
class Builds {
  /** undefined until known, null when the repository is not on GitHub. */
  slug = $state.raw<Slug | null | undefined>(undefined)
  list = $state.raw<Build[] | null>(null)
  error = $state('')
  loading = $state(false)
  /** Whether to list builds of every branch. */
  every = $state(false)
  picked = $state<number | null>(null)
  jobs = $state.raw<Record<number, Job[]>>({})
  logs = $state.raw<Record<string, StepLog | string>>({})
  /** Jobs and steps the user opened or closed. The rest follow what went wrong. */
  open = $state.raw<Record<string, boolean>>({})
  asked = $state(false)
  /** A build that was asked for by a link, which the list may not have. */
  #linked = $state.raw<Build | null>(null)

  #key = ''
  #branch = ''
  #session = 0
  #listId = 0
  #loadedAt = 0

  constructor() {
    setInterval(() => {
      if (document.visibilityState !== 'visible' || !navigator.onLine) return
      const age = Date.now() - this.#loadedAt
      if (age > (this.list?.some((b) => going(b.state)) || (this.build && going(this.build.state)) ? LIVE_MS : IDLE_MS)) void this.refresh()
    }, 2_000)
    window.addEventListener('focus', () => { if (Date.now() - this.#loadedAt > 30_000) void this.refresh() })
  }

  build = $derived(this.list?.find((b) => b.id === this.picked) ?? (this.#linked?.id === this.picked ? this.#linked : null) ?? this.list?.[0] ?? null)

  /** How the latest commit that was built on this branch is doing. */
  state = $derived.by(() => {
    const mine = (this.list ?? []).filter((b) => b.branch === store.status?.branch)
    const states = mine.filter((b) => b.sha === mine[0].sha).map((b) => b.state)
    return states.includes('failed') ? 'failed' : states.some(going) ? 'running' : states.includes('passed') ? 'passed' : ''
  })

  /** Starts over, for a repository whose place on GitHub changed. */
  restart() {
    this.#key = ''
    return this.start(store.repo?.path ?? '', store.account?.login ?? '', store.status?.branch ?? '')
  }

  /** Called whenever the repository, account or branch changes. */
  async start(repo: string, login: string, branch: string) {
    const key = `${login}|${repo}`
    if (key === this.#key) {
      if (branch === this.#branch) return
      this.#branch = branch
      if (this.every) return
      this.list = null
      this.picked = null
      return this.refresh()
    }
    this.#key = key
    this.#branch = branch
    const session = ++this.#session
    this.slug = undefined
    this.list = null
    this.picked = null
    this.error = ''
    this.jobs = {}
    this.logs = {}
    this.open = {}
    if (!login || !repo) return
    try {
      const slug = await api.Slug(repo)
      if (session !== this.#session) return
      this.slug = slug
      await this.refresh()
    } catch (e) {
      if (session === this.#session) this.error = message(e)
    }
  }

  async refresh() {
    const { slug } = this
    if (!slug) return
    const session = this.#session
    const id = ++this.#listId
    const branch = this.every ? '' : this.#branch
    this.#loadedAt = Date.now()
    this.loading = true
    try {
      const list = (!this.every && !branch ? [] : await api.Builds(slug, branch)) ?? []
      if (session !== this.#session || id !== this.#listId) return
      const before = this.list ?? []
      this.error = ''
      if (!same(list, this.list)) this.list = list
      this.#announce(before, list)
      const linked = this.#linked
      if (linked && this.build === linked && going(linked.state)) this.#linked = await api.Build(slug, linked.id)
      if (store.view === 'builds' && this.build) await this.loadJobs(this.build)
    } catch (e) {
      if (session === this.#session && id === this.#listId) this.error = message(e)
    } finally {
      if (id === this.#listId) this.loading = false
    }
  }

  #announce(before: Build[], now: Build[]) {
    if (store.view === 'builds') return
    for (const b of now) {
      if (b.branch !== this.#branch || !['passed', 'failed'].includes(b.state) || !before.some((o) => o.id === b.id && going(o.state))) continue
      store.toast(`${b.name} ${b.state} on ${b.branch}`, { label: 'Show', run: () => { this.picked = b.id; store.view = 'builds' } }, b.state === 'failed')
    }
  }

  /** Goes to one build, wherever it ran. */
  async show(id: number) {
    const { slug } = this
    if (!slug) return
    try {
      if (!this.list?.some((b) => b.id === id)) this.#linked = await api.Build(slug, id)
      if (slug !== this.slug) return
      this.picked = id
      store.view = 'builds'
    } catch (e) {
      store.fail(e)
    }
  }

  setEvery(every: boolean) {
    this.every = every
    this.list = null
    this.picked = null
    void this.refresh()
  }

  async loadJobs(b: Build) {
    const { slug } = this
    if (!slug) return
    const session = this.#session
    try {
      const jobs = (await api.Jobs(slug, b.id)) ?? []
      if (session !== this.#session) return
      if (!same(jobs, this.jobs[b.id])) this.jobs = { ...this.jobs, [b.id]: jobs }
      for (const j of jobs) for (const s of j.steps ?? []) if (this.isOpen(j, s) && !going(s.state)) void this.loadLog(j, s)
    } catch (e) {
      if (session === this.#session) this.error = message(e)
    }
  }

  keyOf = (j: Job, s?: JobStep) => (s ? `${j.id}:${s.number}` : `${j.id}`)

  isOpen(j: Job, s?: JobStep) {
    return this.open[this.keyOf(j, s)] ?? (s ? s.state === 'failed' : j.state === 'failed' || j.state === 'running')
  }

  toggle(j: Job, s?: JobStep) {
    const open = !this.isOpen(j, s)
    this.open = { ...this.open, [this.keyOf(j, s)]: open }
    if (open && s) void this.loadLog(j, s)
  }

  async loadLog(j: Job, s: JobStep) {
    const { slug } = this
    const key = this.keyOf(j, s)
    // GitHub only has a job's log once the whole job is done.
    if (!slug || going(j.state) || typeof this.logs[key] === 'object') return
    const session = this.#session
    const log = await api.StepLog(slug, j.id, s).then((l) => l ?? 'There is no log.', message)
    if (session === this.#session) this.logs = { ...this.logs, [key]: log }
  }

  async #act(b: Build, run: (slug: Slug) => PromiseLike<void>, said: string, state: string) {
    const { slug } = this
    if (!slug || this.asked) return
    const session = this.#session
    this.asked = true
    try {
      await run(slug)
      if (session !== this.#session) return
      store.toast(said)
      this.#listId++ // an answer that is on its way is out of date
      this.list = (this.list ?? []).map((o) => (o.id === b.id ? { ...o, state } : o))
      this.#loadedAt = Date.now() - LIVE_MS + 3_000 // GitHub takes a moment to notice
    } catch (e) {
      store.fail(e)
    } finally {
      this.asked = false
    }
  }

  rerun(b: Build, failed: boolean) {
    return this.#act(b, (slug) => api.Rerun(slug, b.id, failed), 'Started it again', 'waiting')
  }

  stop(b: Build) {
    return this.#act(b, (slug) => api.StopBuild(slug, b.id), 'Asked GitHub to stop it', 'running')
  }
}

export const builds = new Builds()
