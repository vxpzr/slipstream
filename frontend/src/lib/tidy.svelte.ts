import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { TidyGroup, TidyProblem } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import { store, type Commit } from './store.svelte'

/** One commit to end up with, made of one or more that are there now, oldest first. */
export type Group = { id: string; commits: Commit[]; summary: string; body: string }

const alone = (c: Commit): Group => ({ id: c.hash, commits: [c], summary: c.subject, body: c.body })

/** A new arrangement of commits that have not been pushed. Nothing is real until it is saved. */
class Tidy {
  repo = $state('')
  head = $state('')
  others = $state.raw<string[]>([])
  /** As they are now, newest first. */
  commits = $state.raw<Commit[]>([])
  /** As they will be, newest first. */
  groups = $state.raw<Group[]>([])
  picked = $state('')
  problem = $state.raw<TidyProblem | null>(null)
  checking = $state(false)
  saving = $state(false)
  /** Earlier arrangements, to go back through. */
  past = $state.raw<{ groups: Group[]; picked: string }[]>([])
  #check = 0

  group = $derived(this.groups.find((g) => g.id === this.picked) ?? null)
  moved = $derived(this.groups.length !== this.commits.length || this.groups.some((g, i) => g.id !== this.commits[i].hash))
  changed = $derived(this.moved || this.groups.some((g) => this.#renamed(g)))
  unnamed = $derived(this.groups.some((g) => !g.summary.trim()))
  canSave = $derived(this.changed && !this.unnamed && !this.problem && !this.checking && !this.saving && this.head === store.status?.head)

  /** Looks at the branch again, and starts afresh if it has moved. */
  async load() {
    const repo = store.repo
    if (!repo) return
    try {
      const list = await api.Tidyable(repo.path)
      if (repo !== store.repo || !list) return
      this.others = list.others ?? []
      if (this.repo === repo.path && this.head === list.head && this.commits.length === (list.commits?.length ?? 0)) return
      this.repo = repo.path
      this.head = list.head
      this.commits = list.commits ?? []
      this.#start()
    } catch (e) {
      if (repo === store.repo) store.fail(e)
    }
  }

  #start() {
    this.#check++
    this.checking = false
    this.problem = null
    this.past = []
    this.groups = this.commits.map(alone)
    if (!this.group) this.picked = this.groups[0]?.id ?? ''
  }

  #renamed(g: Group) {
    return g.commits.length > 1 || g.summary.trim() !== g.commits[0].subject || g.body.trim() !== g.commits[0].body
  }

  #arrange(groups: Group[], picked = this.picked) {
    if (this.saving) return
    this.past = [...this.past, { groups: this.groups, picked: this.picked }]
    this.groups = groups
    this.picked = picked
    void this.#look()
  }

  /** Takes back the last move, combining or separating. */
  undo() {
    const last = this.past.at(-1)
    if (!last || this.saving) return
    this.past = this.past.slice(0, -1)
    this.groups = last.groups
    this.picked = last.picked
    void this.#look()
  }

  reset() {
    this.#arrange(this.commits.map(alone), this.commits.some((c) => c.hash === this.picked) ? this.picked : (this.commits[0]?.hash ?? ''))
  }

  /** Puts a commit before the one that is now at a place in the list. */
  move(id: string, to: number) {
    const from = this.groups.findIndex((g) => g.id === id)
    if (from < 0 || to < 0 || to > this.groups.length || to === from || to === from + 1) return
    const rest = this.groups.toSpliced(from, 1)
    this.#arrange(rest.toSpliced(to > from ? to - 1 : to, 0, this.groups[from]))
  }

  /** Makes one commit of two. It goes where the second one is, with that one's message. */
  combine(id: string, onto: string) {
    const from = this.groups.find((g) => g.id === id)
    const to = this.groups.find((g) => g.id === onto)
    if (!from || !to || from === to) return
    const age = new Map(this.commits.map((c, i) => [c.hash, -i]))
    const commits = [...from.commits, ...to.commits].sort((a, b) => age.get(a.hash)! - age.get(b.hash)!)
    this.#arrange(this.groups.filter((g) => g !== from).map((g) => (g === to ? { ...to, commits } : g)), onto)
  }

  /** Makes a combined commit into separate ones again. */
  takeApart(id: string) {
    this.#arrange(this.groups.flatMap((g) => (g.id === id ? g.commits.toReversed().map(alone) : [g])))
  }

  /** Takes one commit out of a combined one, and puts it next to that. */
  takeOut(id: string, hash: string) {
    const g = this.groups.find((o) => o.id === id)
    const out = g?.commits.find((c) => c.hash === hash)
    if (!g || !out || g.commits.length < 2) return
    const commits = g.commits.filter((c) => c !== out)
    let rest: Group = { ...g, commits }
    if (g.id === hash) {
      // The one that gave its message is leaving, so the newest that stays takes over.
      const heir = alone(commits.at(-1)!)
      const own = g.summary === out.subject && g.body === out.body
      rest = own ? { ...heir, commits } : { ...rest, id: heir.id }
    }
    const newer = g.commits.indexOf(out) > g.commits.findIndex((c) => c.hash === rest.id)
    const pair = newer ? [alone(out), rest] : [rest, alone(out)]
    this.#arrange(this.groups.flatMap((o) => (o === g ? pair : [o])), rest.id)
  }

  rename(id: string, change: { summary?: string; body?: string }) {
    if (!this.saving) this.groups = this.groups.map((g) => (g.id === id ? { ...g, ...change } : g))
  }

  /** For Git, which wants the oldest first, and no message where it stays the same. */
  #plan(): TidyGroup[] {
    return this.groups.toReversed().map((g) => ({
      commits: g.commits.map((c) => c.hash),
      summary: this.#renamed(g) ? g.summary.trim() || 'No name yet' : '',
      body: this.#renamed(g) ? g.body : '',
    }))
  }

  async #look() {
    const id = ++this.#check
    this.problem = null
    this.checking = this.moved
    if (!this.moved) return
    try {
      const problem = await api.CheckTidy(this.repo, this.head, this.#plan())
      if (id === this.#check) this.problem = problem
    } catch (e) {
      if (id === this.#check) store.fail(e)
    } finally {
      if (id === this.#check) this.checking = false
    }
  }

  async save() {
    if (!this.canSave) return
    this.saving = true
    await store.tidy(this.head, this.#plan())
    this.saving = false
    await this.load()
  }
}

export const tidy = new Tidy()
