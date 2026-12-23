import { AccountService, FixService, PullService, RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Account, Fix, RepoInfo } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Branch, Commit, Conflict, Diff, DiffLine, File, Finding, Outcome, Return, Slug, Stash, Status, Step, TidyGroup } from '../../bindings/github.com/vxpzr/slipstream/internal/git'

import { builds } from './builds.svelte'
import { pulls } from './pulls.svelte'
import { search } from './search.svelte'
import { settings } from './settings.svelte'
import { updates } from './updates.svelte'

export type { Branch, Commit, Conflict, Diff, DiffLine, File, RepoInfo, Return, Stash, Status, Step }
export type View = 'inbox' | 'changes' | 'history' | 'pulls' | 'builds' | 'releases' | 'settings' | 'changelog'
export type Group = 'conflicted' | 'staged' | 'unstaged'
export type Selection = { path: string; group: Group }
export type Side = 'ours' | 'theirs'
export type Toast = { id: number; text: string; error: boolean; action?: { label: string; run: () => void } }
export type LoadedDiff = { id: string; path: string; diff: Diff }

const PAGE = 200
const POLL_MS = 3000

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

export const stashName = (s: Stash) => s.message || (s.branch ? `Stash from ${s.branch}` : 'Stash')

class Store {
  ready = $state(false)
  repo = $state.raw<RepoInfo | null>(null)
  recents = $state.raw<RepoInfo[]>([])
  view = $state<View>('changes')
  status = $state.raw<Status | null>(null)
  branches = $state.raw<Branch[]>([])

  selected = $state.raw<Selection | null>(null)
  diff = $state.raw<LoadedDiff | null>(null)
  /** The open file, if it has conflicts. */
  conflict = $state.raw<{ id: string; path: string; conflict: Conflict } | null>(null)
  /** Sides picked so far, by file and version, so that looking elsewhere does not lose them. */
  #choices = $state.raw<Record<string, Side[][]>>({})
  joining = $state(false)
  stopping = $state(false)
  combining = $state<null | 'pull' | 'merge' | 'rebase'>(null)
  /** Set before the pull dialog opens. */
  rewrite = $state.raw({ possible: false, others: 0 })
  /** The repository to fork, and whether that is to finish a push. */
  forking = $state.raw<{ from: Slug; push: boolean } | null>(null)
  makingFork = $state(false)
  cloning = $state.raw({ open: false, busy: false })
  /** Open while making a repository, in a folder that was picked or in a new one. */
  creating = $state.raw<{ folder: string } | null>(null)
  /** Whether the window that puts this repository on GitHub is open. */
  publishing = $state(false)

  stashes = $state.raw<Stash[]>([])
  /** The open stash. While there is one, it is shown in place of the selected file. */
  stash = $state.raw<Stash | null>(null)
  stashFiles = $state.raw<{ hash: string; files: File[] } | null>(null)
  stashFile = $state.raw<File | null>(null)
  stashDiff = $state.raw<LoadedDiff | null>(null)
  summary = $state('')
  body = $state('')
  committing = $state(false)
  /** What was found in a commit that is waiting for an answer. */
  guard = $state.raw<Finding[] | null>(null)
  /** Something outside Slipstream that a command can put right. */
  fixing = $state.raw<Fix | null>(null)
  /** The page of Settings. It is kept while the app is open, so coming back lands in the same place. */
  section = $state<'appearance' | 'general' | 'agents' | 'computers' | 'tools' | 'keyboard' | 'account' | 'about'>('appearance')
  /** The code editor on this computer, if there is one. */
  editor = $state('')

  /** What History shows. */
  tab = $state<'commits' | 'timeline' | 'tidy'>('commits')
  /** What happened, newest first, and the repository it happened in. */
  steps = $state.raw<{ repo: string; list: Step[] }>({ repo: '', list: [] })
  goingBack = $state(false)

  commits = $state.raw<Commit[]>([])
  allLoaded = $state(false)
  /** Whether those commits are from every branch. It changes together with them. */
  allBranches = $state(false)
  commit = $state.raw<Commit | null>(null)
  commitFiles = $state.raw<{ hash: string; files: File[] } | null>(null)
  commitFile = $state.raw<File | null>(null)
  commitDiff = $state.raw<LoadedDiff | null>(null)

  account = $state.raw<Account | null>(null)
  signingIn = $state(false)
  palette = $state(false)

  syncing = $state(false)
  toasts = $state.raw<Toast[]>([])

  #returnTo: HTMLElement | null = null
  #fetching: Promise<unknown> = Promise.resolve()
  #fetchedAt = new Map<string, number>()
  #toastId = 0
  #refreshId = 0
  #logId = 0
  #stashId = 0
  #commitId = 0
  #commitDiffId = 0
  #pending = 0 // staging calls that Git has not confirmed yet
  #queue: Promise<unknown> = Promise.resolve()
  #loadingLog = false

  async start() {
    void AccountService.Current().then((a) => (this.account = a), (e) => this.fail(e))
    try {
      const repo = await api.InitialRepo()
      if (repo) await this.#show(repo)
    } catch (e) {
      this.#notOpened(e)
    }
    void api.Editor().then((name) => (this.editor = name), (e) => console.warn(e))
    this.recents = (await api.Recents().catch(() => [])) ?? []
    await updates.start() // it looks at the list to tell an update from a first start
    this.ready = true
    // An unusable Git is only noticed here if there was no repository to open.
    void FixService.Check().then((fix) => { if (fix && !this.fixing) this.fixing = fix }).catch((e) => console.warn(e))
    setInterval(() => {
      if (document.visibilityState === 'visible' && document.hasFocus()) void this.refresh()
    }, POLL_MS)
    setInterval(() => void this.#fetchQuietly(), 30_000)
    window.addEventListener('focus', () => {
      void this.refresh()
      if (this.allBranches) void this.#reloadHistory() // the status only tells of the current branch
    })
  }

  // --- Repositories

  async openRepo(path: string) {
    if (path === this.repo?.path) return
    try {
      const repo = await api.OpenRepo(path)
      if (repo) await this.#show(repo)
    } catch (e) {
      this.#notOpened(e)
    }
  }

  async pickRepo() {
    try {
      const repo = await api.PickRepo()
      if (repo) await this.#show(repo)
    } catch (e) {
      this.#notOpened(e)
    }
  }

  /** A folder that doesn't use Git can start to. */
  #notOpened(e: unknown) {
    const folder = /^(.+) is not a Git repository$/.exec(message(e))?.[1]
    if (folder) this.creating = { folder }
    else this.fail(e)
  }

  /** Whether a repository can be closed right now. */
  canForget(repo: RepoInfo) {
    return repo.path !== this.repo?.path || !(this.syncing || this.committing || this.joining || this.makingFork)
  }

  /** Takes a repository off the list. Its files stay where they are. */
  async forget(repo: RepoInfo) {
    if (!this.canForget(repo)) return
    const open = repo.path === this.repo?.path
    try {
      const at = await api.Forget(repo.path)
      this.recents = (await api.Recents()) ?? []
      if (open) {
        const next = this.recents[0]
        if (next) await this.openRepo(next.path)
        if (repo.path === this.repo?.path) this.#close()
      }
      this.toast(`Removed ${repo.name} from the list. Its files are still on your computer.`, {
        label: 'Undo',
        run: async () => {
          try {
            await api.Remember(repo, at)
            if (open) await this.openRepo(repo.path)
            this.recents = (await api.Recents()) ?? []
          } catch (e) {
            this.fail(e)
          }
        },
      })
    } catch (e) {
      this.fail(e)
    }
  }

  /** Back to the start screen, when there is no repository left to show. */
  #close() {
    this.#refreshId++
    this.#commitId++
    this.#commitDiffId++
    this.#stashId++
    this.view = 'changes'
    this.repo = null
  }

  async #show(repo: RepoInfo) {
    // Load the new repository first, so the old one stays up until there is something to swap in.
    const all = settings.values.allBranches
    const [status, commits, branches, stashes] = await Promise.all([
      api.Status(repo.path), api.Log(repo.path, all, 0, PAGE), api.Branches(repo.path), api.Stashes(repo.path),
    ])
    this.#refreshId++
    this.#commitId++
    this.#commitDiffId++
    if (!this.repo) this.view = 'changes' // settings can be open before any repository is
    this.repo = repo
    search.clear()
    this.status = status
    this.branches = branches ?? []
    this.stashes = stashes ?? []
    this.#stashId++
    this.stash = this.stashFiles = this.stashFile = this.stashDiff = null
    this.commits = commits ?? []
    this.allBranches = all
    this.allLoaded = this.commits.length < PAGE
    this.conflict = null
    this.#choices = {}
    this.selected = this.diff = this.commit = this.commitFiles = this.commitFile = this.commitDiff = null
    this.summary = this.body = ''
    this.#keepSelection([])
    void this.#loadDiff()
    this.recents = (await api.Recents()) ?? []
  }

  async reloadRecents() {
    this.recents = (await api.Recents()) ?? []
  }

  // --- Refreshing

  async refresh() {
    const repo = this.repo
    if (!repo || this.#pending > 0) return
    const id = ++this.#refreshId
    let status: Status | null
    try {
      status = await api.Status(repo.path)
    } catch (e) {
      if (id === this.#refreshId) console.error(e)
      return
    }
    // Drop the answer if a newer request, or the user's own click, has overtaken it.
    if (id !== this.#refreshId || this.#pending > 0 || !status) return
    const before = this.files()
    const moved = status.head !== this.status?.head || status.branch !== this.status?.branch ||
      status.upstream !== this.status?.upstream || status.ahead !== this.status?.ahead || status.behind !== this.status?.behind
    if (status.stashes !== this.status?.stashes) void this.#loadStashes()
    if (!same(status, this.status)) {
      this.status = status
      this.#keepSelection(before)
    }
    await Promise.all([this.#loadDiff(), moved ? this.#reloadHistory() : null])
  }

  async #reloadHistory() {
    const repo = this.repo
    if (!repo) return
    const id = ++this.#logId
    const all = settings.values.allBranches
    try {
      const count = all === this.allBranches ? Math.max(PAGE, this.commits.length) : PAGE
      const [commits, branches] = await Promise.all([api.Log(repo.path, all, 0, count), api.Branches(repo.path)])
      if (repo !== this.repo || id !== this.#logId) return
      this.allBranches = all
      this.branches = branches ?? []
      if (!same(commits, this.commits)) this.commits = commits ?? []
      this.allLoaded = this.commits.length < count
    } catch (e) {
      this.fail(e)
    }
  }

  /** Shows every branch in History, or only the current one. */
  async setAllBranches(allBranches: boolean) {
    settings.set({ allBranches })
    await this.#reloadHistory()
    const [first] = this.commits
    if (first && !this.commits.some((c) => c.hash === this.commit?.hash)) await this.selectCommit(first)
  }

  async loadMoreCommits() {
    const repo = this.repo
    const all = this.allBranches
    const id = this.#logId
    if (!repo || this.allLoaded || this.#loadingLog) return
    this.#loadingLog = true
    try {
      const next = (await api.Log(repo.path, all, this.commits.length, PAGE)) ?? []
      if (repo !== this.repo || id !== this.#logId) return
      const seen = new Set(this.commits.map((c) => c.hash))
      this.commits = [...this.commits, ...next.filter((c) => !seen.has(c.hash))]
      this.allLoaded = next.length < PAGE
    } catch (e) {
      this.fail(e)
    } finally {
      this.#loadingLog = false
    }
  }

  // --- Changes

  files(): (File & { group: Group })[] {
    const s = this.status
    if (!s) return []
    const tag = (group: Group, files: File[] | null) => (files ?? []).map((f) => ({ ...f, group }))
    return [...tag('conflicted', s.conflicted), ...tag('staged', s.staged), ...tag('unstaged', s.unstaged)]
  }

  /** Keeps the same file selected, or moves to its neighbour if it is gone. */
  #keepSelection(before: Selection[]) {
    const now = this.files()
    const sel = this.selected
    if (sel && now.some((f) => f.path === sel.path && f.group === sel.group)) return
    const at = sel ? before.findIndex((f) => f.path === sel.path && f.group === sel.group) : 0
    const next = now.find((f) => f.path === sel?.path) ?? now[Math.min(Math.max(at, 0), now.length - 1)]
    this.selected = next ? { path: next.path, group: next.group } : null
  }

  select(sel: Selection) {
    this.stash = null
    this.selected = sel
    void this.#loadDiff()
  }

  async #loadDiff() {
    const repo = this.repo
    const sel = this.selected
    const file = sel && this.files().find((f) => f.path === sel.path && f.group === sel.group)
    if (!repo || !file) {
      this.diff = this.conflict = null
      return
    }
    try {
      const { path, orig, kind, group } = file
      const id = `${repo.path}|${group}|${path}`
      if (group === 'conflicted') {
        const conflict = await api.Conflict(repo.path, path)
        if (repo !== this.repo || sel !== this.selected || !conflict) return
        if (this.conflict?.id !== id || this.conflict.conflict.tag !== conflict.tag) this.conflict = { id, path, conflict }
        this.diff = null
        return
      }
      const known = this.diff?.id === id ? this.diff.diff.tag : ''
      const diff = await api.Diff(repo.path, { path, orig, kind }, group === 'staged', known)
      if (repo !== this.repo || sel !== this.selected || !diff) return
      this.conflict = null
      if (!diff.unchanged) this.diff = { id, path, diff }
    } catch (e) {
      if (sel === this.selected && repo === this.repo) this.fail(e)
    }
  }

  /** Moves files at once, then tells Git. If Git refuses, the refresh puts them back. */
  async setStaged(files: File[], staged: boolean) {
    const repo = this.repo
    const s = this.status
    if (!repo || !s || files.length === 0) return
    const paths = new Set(files.map((f) => f.path))
    const rest = (list: File[] | null) => (list ?? []).filter((f) => !paths.has(f.path))
    const add = (list: File[] | null) =>
      [...rest(list), ...files.map((f) => ({ path: f.path, orig: f.orig, kind: f.kind === 'untracked' ? 'added' : f.kind }))]
        .sort((a, b) => (a.path < b.path ? -1 : 1))
    this.status = {
      ...s,
      conflicted: rest(s.conflicted),
      staged: staged ? add(s.staged) : rest(s.staged),
      unstaged: staged ? rest(s.unstaged) : add(s.unstaged),
    }
    if (this.selected && paths.has(this.selected.path)) {
      this.selected = { path: this.selected.path, group: staged ? 'staged' : 'unstaged' }
    }

    const args = files.flatMap((f) => (f.orig ? [f.orig, f.path] : [f.path]))
    this.#pending++
    const job = this.#queue.then(() => (staged ? api.Stage(repo.path, args) : api.Unstage(repo.path, args)))
    this.#queue = job.catch(() => {})
    try {
      await job
    } catch (e) {
      this.fail(e)
    } finally {
      this.#pending--
    }
    await this.refresh()
  }

  /** Runs a change to the files after any that are still under way, then looks again. */
  async #change<T>(run: (repo: RepoInfo) => PromiseLike<T>): Promise<{ value: T } | null> {
    const repo = this.repo
    if (!repo) return null
    this.#pending++
    const job = this.#queue.then(() => run(repo))
    this.#queue = job.catch(() => {})
    let done: { value: T } | null = null
    try {
      done = { value: await job }
    } catch (e) {
      this.fail(e)
    } finally {
      this.#pending--
    }
    await this.refresh()
    return done
  }

  /** The selected file and the exact version of its diff that is on screen. */
  #onScreen() {
    const sel = this.selected
    const file = sel && this.files().find((f) => f.path === sel.path && f.group === sel.group)
    if (!file || !this.diff || this.diff.id !== `${this.repo?.path}|${file.group}|${file.path}`) return null
    const { path, orig, kind, group } = file
    return { file: { path, orig, kind }, staged: group === 'staged', tag: this.diff.diff.tag }
  }

  /** Stages lines of the diff on screen or, if it is already staged, unstages them. */
  async stageLines(lines: number[]) {
    const now = this.#onScreen()
    if (now) await this.#change((repo) => api.StageLines(repo.path, now.file, now.staged, now.tag, lines))
  }

  async discardLines(lines: number[]) {
    const now = this.#onScreen()
    if (!now || now.staged) return
    const done = await this.#change((repo) => api.DiscardLines(repo.path, now.file, now.tag, lines))
    if (done) this.#discarded(`Discarded ${lines.length} ${lines.length === 1 ? 'line' : 'lines'}`, done.value)
  }

  async discard(files: File[]) {
    // A repository inside this one is never deleted from here.
    const list = files.filter((f) => !f.path.endsWith('/')).map(({ path, orig, kind }) => ({ path, orig, kind }))
    if (!list.length) return
    const done = await this.#change((repo) => api.Discard(repo.path, list))
    const name = list[0].path.slice(list[0].path.lastIndexOf('/') + 1)
    if (done) this.#discarded(list.length === 1 ? `Discarded changes to ${name}` : `Discarded changes to ${list.length} files`, done.value)
  }

  #discarded(text: string, id: string) {
    const from = this.repo
    this.toast(text, { label: 'Undo', run: () => { if (from === this.repo) void this.undoDiscard(id) } })
  }

  /** Brings back a discard, or the latest one there is. */
  async undoDiscard(id = '') {
    const done = await this.#change((repo) => api.UndoDiscard(repo.path, id))
    if (done) this.toast(done.value === 1 ? 'Brought the changes back' : `Brought back ${done.value} files`)
  }

  // --- Merging and rebasing

  async #askHowToPull() {
    const repo = this.repo
    if (!repo) return
    const found = await api.Rewritten(repo.path).catch(() => null)
    if (repo !== this.repo) return
    this.rewrite = found ?? { possible: false, others: 0 }
    this.combining = 'pull'
  }

  /** Runs something that joins histories, then says how it went. */
  async #join(done: string, run: (repo: RepoInfo) => PromiseLike<Outcome | null>, current = 'Already up to date'): Promise<boolean> {
    if (this.joining) return false
    this.joining = true
    const from = this.repo
    const result = await this.#change(run)
    this.joining = false
    const outcome = result?.value
    if (!outcome) return false
    this.combining = null
    if (from !== this.repo) return true
    if (outcome.state === 'conflicts') {
      this.view = 'changes'
      this.stash = null
      const first = this.status?.conflicted?.[0]
      if (first) this.select({ path: first.path, group: 'conflicted' })
    } else if (outcome.state === 'current') this.toast(current)
    else this.toast(done, { label: 'Undo', run: () => { if (from === this.repo) void this.#undoMove(outcome) } })
    return true
  }

  /** For things done from elsewhere, such as the menus of commits and branches. */
  joinWith = (done: string, run: (repo: RepoInfo) => PromiseLike<Outcome | null>, current?: string) => this.#join(done, run, current)
  change = <T>(run: (repo: RepoInfo) => PromiseLike<T>) => this.#change(run)
  reloadHistory = () => this.#reloadHistory()

  /** Says that something is done, and offers to undo it with the timeline. */
  async undoable(text: string, kind: string) {
    const from = this.repo
    await Promise.all([this.loadSteps(), this.#reloadHistory()])
    if (from !== this.repo) return
    const step = this.steps.list.find((s) => s.kind === kind)
    this.toast(text, step && { label: 'Undo', run: () => { if (from === this.repo) void this.goBack(step) } })
  }

  async #undoMove(outcome: Outcome) {
    if (await this.#change((repo) => api.UndoMove(repo.path, outcome.before, outcome.after))) this.toast('Your branch is back where it was')
  }

  join(how: 'merge' | 'rebase', b: Branch) {
    const run = how === 'merge' ? api.Merge : api.Rebase
    return this.#join(how === 'merge' ? `Merged ${b.name}` : `Rebased onto ${b.name}`, (repo) => run(repo.path, b.name, b.remote))
  }

  pullWith(rebase: boolean) {
    return this.#join(rebase ? 'Pulled, with your commits on top' : 'Pulled and merged', (repo) => api.PullWith(repo.path, rebase))
  }

  async replaceRemote() {
    if (this.joining) return
    const name = this.status?.upstream
    this.joining = true
    const done = await this.#change((repo) => api.ReplaceRemote(repo.path))
    this.joining = false
    if (!done) return
    this.combining = null
    this.toast(`Replaced ${name}`)
  }

  carryOn() {
    const what = this.status?.operation
    return this.#join(what === 'merge' ? 'Merge finished' : what === 'rebase' ? 'Rebase finished' : 'Finished', (repo) => api.Continue(repo.path))
  }

  async abort() {
    this.stopping = false
    if (await this.#change((repo) => api.Abort(repo.path))) this.toast('Stopped. Your branch is back where it was.')
  }

  // --- Timeline

  async loadSteps() {
    const repo = this.repo
    if (!repo) return
    try {
      const list = (await api.Timeline(repo.path)) ?? []
      if (repo !== this.repo || (this.steps.repo === repo.path && same(list, this.steps.list))) return
      this.steps = { repo: repo.path, list }
    } catch (e) {
      if (repo === this.repo) this.fail(e)
    }
  }

  /** What going back to before a step would do. */
  async before(step: Step): Promise<Return | null> {
    try {
      return this.repo && (await api.Before(this.repo.path, step.id))
    } catch (e) {
      console.warn(e) // it may have gone from the timeline just now
      return null
    }
  }

  /** Puts the branches back to how they were before a step. */
  async goBack(step: { id: string }, stash = false) {
    const from = this.repo
    if (!from || this.goingBack || this.syncing || this.committing || this.joining) return
    this.goingBack = true
    let clash = false
    const done = await this.#change(async (repo) => {
      if (stash) await api.StashSave(repo.path, '')
      try {
        return await api.GoBack(repo.path, step.id)
      } catch (e) {
        if (!message(e).includes('would be overwritten')) throw e
        clash = true
        return ''
      }
    })
    this.goingBack = false
    if (from !== this.repo) return
    if (stash) await this.#loadStashes()
    await Promise.all([this.loadSteps(), this.#reloadHistory()])
    if (clash) {
      this.toast('Going back would overwrite changes you haven’t committed.', { label: 'Stash and go back', run: () => { if (from === this.repo) void this.goBack(step, true) } }, true)
    } else if (done) {
      const id = done.value
      const said = this.steps.list.find((s) => s.id === id)?.title ?? 'Went back'
      this.toast(stash ? `${said}. Your changes are in a stash.` : said, { label: 'Undo', run: () => { if (from === this.repo) void this.goBack({ id }) } })
    }
  }

  /** Replaces the commits that aren't pushed with a new arrangement of them. */
  async tidy(head: string, groups: TidyGroup[]) {
    if (this.joining) return
    const from = this.repo
    this.joining = true
    const done = await this.#change((repo) => api.Tidy(repo.path, head, groups))
    this.joining = false
    if (!done || from !== this.repo) return
    await this.undoable('Tidied your commits', 'tidy')
  }

  /** Brings back a discard or a deleted stash from the timeline. */
  async bringBack(step: Step) {
    if (step.stash) {
      await this.#keepStash(step.stash)
      this.toast('The stash is back in Changes')
    } else await this.undoDiscard(step.discard)
    await this.loadSteps()
  }

  choicesFor(path: string, c: Conflict): Side[][] {
    return this.#choices[`${path}|${c.tag}`] ?? Array.from({ length: c.open }, () => [])
  }

  choose(path: string, c: Conflict, choices: Side[][]) {
    this.#choices = { ...this.#choices, [`${path}|${c.tag}`]: choices }
  }

  async resolve(path: string, c: Conflict) {
    const picks = this.choicesFor(path, c).map((p) => (p.length === 2 ? (p[0] === 'ours' ? 'both' : 'flipped') : (p[0] ?? '')))
    this.#resolved(path, await this.#change((repo) => api.Resolve(repo.path, path, c.tag, picks)))
  }

  async resolveWhole(path: string, theirs: boolean) {
    this.#resolved(path, await this.#change((repo) => api.ResolveWhole(repo.path, path, theirs)))
  }

  #resolved(path: string, done: unknown) {
    if (!done) return
    const next = this.status?.conflicted?.[0]
    if (next) this.select({ path: next.path, group: 'conflicted' })
    const from = this.repo
    this.toast(`Resolved ${path.slice(path.lastIndexOf('/') + 1)}`, { label: 'Undo', run: () => { if (from === this.repo) void this.#unresolve(path) } })
  }

  async #unresolve(path: string) {
    if (await this.#change((repo) => api.Unresolve(repo.path, path))) this.select({ path, group: 'conflicted' })
  }

  // --- Forking

  /** Asks to fork instead of only saying that a push was refused. */
  async #offerFork(repo: RepoInfo): Promise<boolean> {
    const from = await PullService.ForkFrom(repo.path).catch(() => null)
    if (!from || repo !== this.repo) return false
    this.forking = { from, push: true }
    return true
  }

  async askFork() {
    const repo = this.repo
    if (!repo) return
    try {
      const from = await PullService.ForkFrom(repo.path)
      if (from && repo === this.repo) this.forking = { from, push: false }
    } catch (e) {
      this.fail(e)
    }
  }

  async fork() {
    const repo = this.repo
    const push = this.forking?.push
    if (!repo || this.makingFork) return
    this.makingFork = true
    try {
      const fork = await PullService.Fork(repo.path)
      this.forking = null
      this.toast(`This folder now pushes to ${fork?.owner}/${fork?.name}`)
    } catch (e) {
      this.fail(e)
      return
    } finally {
      this.makingFork = false
    }
    if (repo !== this.repo) return
    await this.refresh()
    if (push) await this.runSync('push')
  }

  // --- Cloning

  showCloned(repo: RepoInfo) {
    this.view = 'changes'
    return this.#show(repo)
  }

  /** If a new clone is a fork, brings in the repository it came from. Only `must` complains. */
  async linkUpstream(repo: RepoInfo, must: boolean) {
    if (!this.account) return
    try {
      if ((await PullService.LinkUpstream(repo.path)) && repo === this.repo) await this.refresh()
    } catch (e) {
      if (must) this.fail(e)
      else console.warn(e)
    }
  }

  // --- Stashes

  async #loadStashes() {
    const repo = this.repo
    if (!repo) return
    try {
      const list = (await api.Stashes(repo.path)) ?? []
      if (repo !== this.repo) return
      this.stashes = list
      if (this.stash && !list.some((s) => s.hash === this.stash!.hash)) this.stash = null
    } catch (e) {
      this.fail(e)
    }
  }

  async selectStash(stash: Stash) {
    const repo = this.repo!
    if (this.stash?.hash === stash.hash) return
    this.stash = stash
    const id = ++this.#stashId
    try {
      const files = (await api.StashFiles(repo.path, stash)) ?? []
      if (id !== this.#stashId) return
      this.stashFiles = { hash: stash.hash, files }
      this.stashDiff = this.stashFile = null
      if (files[0]) await this.selectStashFile(files[0])
    } catch (e) {
      if (id === this.#stashId) this.fail(e)
    }
  }

  async selectStashFile(file: File) {
    const repo = this.repo!
    const stash = this.stash
    if (!stash) return
    this.stashFile = file
    const id = ++this.#stashId
    try {
      const diff = await api.StashDiff(repo.path, stash, file)
      if (id === this.#stashId && diff) this.stashDiff = { id: `${stash.hash}|${file.path}`, path: file.path, diff }
    } catch (e) {
      if (id === this.#stashId) this.fail(e)
    }
  }

  async saveStash() {
    if (!this.files().length) return
    const done = await this.#change((repo) => api.StashSave(repo.path, ''))
    await this.#loadStashes()
    const [latest] = this.stashes
    if (done) this.toast('Stashed your changes', latest && { label: 'Undo', run: () => void this.restoreStash(latest) })
  }

  async restoreStash(stash: Stash) {
    const done = await this.#change((repo) => api.StashRestore(repo.path, stash.hash))
    await this.#loadStashes()
    if (done) this.toast('Brought the stash back')
    else if (this.status?.conflicted?.length) this.stash = null // show the conflicts
  }

  async dropStash(stash: Stash) {
    const done = await this.#change((repo) => api.StashDrop(repo.path, stash))
    await this.#loadStashes()
    const from = this.repo
    if (done) this.toast('Deleted the stash', { label: 'Undo', run: () => { if (from === this.repo) void this.#keepStash(stash) } })
  }

  async #keepStash(stash: Stash) {
    await this.#change((repo) => api.StashKeep(repo.path, stash))
    await this.#loadStashes()
  }

  /** Commits what is staged, or every file if nothing is. It asks first if something looks
   *  wrong, and `checked` is the answer to that. */
  async commitStaged(checked = false) {
    const repo = this.repo
    this.guard = null
    const { summary, body, status: s } = this
    if (!repo || !s || this.committing || !summary.trim()) return
    const all = !s.staged?.length && !s.conflicted?.length ? (s.unstaged ?? []) : []
    if (!s.staged?.length && !all.length) return
    this.committing = true
    try {
      if (all.length) await this.setStaged(all, true)
      await this.#queue
      if (repo !== this.repo || !this.status?.staged?.length) return
      if (!checked && settings.values.checkCommit) {
        // Trouble with the check is no reason to refuse a commit.
        const found = await api.CheckStaged(repo.path).catch((e) => void console.warn(e))
        if (repo !== this.repo) return
        if (found?.length) {
          this.guard = found
          return
        }
      }
      const hash = await api.Commit(repo.path, summary, body)
      if (repo === this.repo) this.summary = this.body = ''
      this.toast(`Committed “${summary.trim()}”`, { label: 'Undo', run: () => void this.undoCommit(repo, hash, summary, body) })
    } catch (e) {
      this.fail(e)
    } finally {
      this.committing = false
    }
    await this.refresh()
  }

  /** Takes files off the list of what was found, and closes it after the last one. */
  #settled(paths: string[]) {
    const left = this.guard?.filter((f) => !paths.includes(f.path)) ?? []
    this.guard = left.length ? left : null
  }

  /** Unstages what the check found, and leaves the files alone. */
  async leaveOut(list: string[]) {
    const paths = new Set(list)
    this.#settled(list)
    const files = (this.status?.staged ?? []).filter((f) => paths.has(f.path))
    await this.setStaged(files, false)
    this.toast(files.length === 1 ? 'Left it out of the commit. The file is still here.' : `Left ${files.length} files out of the commit. They are still here.`)
  }

  /** Ignores what the check found. The new .gitignore goes into the same commit. */
  async ignoreFound(paths: string[]) {
    this.#settled(paths)
    const edited = this.status?.unstaged?.some((f) => f.path === '.gitignore')
    if (!(await this.ignore(paths)) || edited) return // with other edits, the user decides
    const file = this.status?.unstaged?.find((f) => f.path === '.gitignore')
    if (file) await this.setStaged([file], true)
  }

  /** Adds files to .gitignore, or everything like them. */
  async ignore(paths: string[], what: '' | 'kind' | 'folder' = ''): Promise<boolean> {
    const from = this.repo
    const done = (await this.#change((repo) => api.Ignore(repo.path, paths, what)))?.value
    if (!done || from !== this.repo) return false
    const [line] = done.lines ?? []
    const said = paths.length > 1 && !what ? `${paths.length} files` : what && line ? line.replace(/^\//, '') : paths[0]
    this.toast(`Git now ignores ${said}`, { label: 'Undo', run: () => { if (from === this.repo) void this.#change((repo) => api.UndoIgnore(repo.path, done)) } })
    return true
  }

  /** Opens a page in the user's browser. */
  browse(url: string) {
    void PullService.OpenLink(url).catch((e) => this.fail(e))
  }

  showFolder(repo = this.repo) {
    if (repo) void api.ShowFolder(repo.path).catch((e) => this.fail(e))
  }

  /** Opens this repository somewhere else, at one of its files if there is one. */
  openIn(terminal: boolean, file = '', repo = this.repo) {
    if (repo) void api.OpenIn(repo.path, file, terminal).catch((e) => this.fail(e))
  }

  /** Takes back the latest commit, and leaves its changes staged. */
  async undoCommit(repo: RepoInfo, hash: string, summary: string, body: string) {
    try {
      await api.UndoCommit(repo.path, hash)
      if (repo === this.repo && !this.summary && !this.body) {
        this.summary = summary
        this.body = body
      }
      this.toast('Commit undone. Its changes are staged again.')
    } catch (e) {
      this.fail(e)
    }
    await this.refresh()
  }

  // --- History

  /** Opens a commit in History, which may not have loaded that far back. */
  /** With the commit's page on GitHub, that is offered when the commit isn't here. */
  async showCommit(hash: string, path?: string, page = '') {
    const repo = this.repo
    if (!repo) return
    try {
      const commit = this.commits.find((c) => c.hash === hash) ?? (await api.CommitInfo(repo.path, hash))
      if (repo !== this.repo || !commit) return
      const loading = this.selectCommit(commit, path)
      this.tab = 'commits'
      this.view = 'history'
      await loading
    } catch {
      if (repo === this.repo) this.toast('That commit isn’t on this computer yet. Fetch, then try again.', page ? { label: 'View on GitHub', run: () => this.browse(page) } : undefined, true)
    }
  }

  /** Opens a commit, at one of its files if there is a wish for one. */
  async selectCommit(commit: Commit, path?: string | PromiseLike<string>) {
    const repo = this.repo!
    const id = ++this.#commitId
    this.commit = commit
    try {
      const [list, want] = await Promise.all([api.CommitFiles(repo.path, commit.hash), path])
      if (id !== this.#commitId) return
      const files = list ?? []
      this.commitFiles = { hash: commit.hash, files }
      const first = files.find((f) => f.path === want) ?? files[0]
      if (first) await this.selectCommitFile(first)
      else this.commitFile = this.commitDiff = null
    } catch (e) {
      if (id === this.#commitId) this.fail(e)
    }
  }

  async selectCommitFile(file: File) {
    const repo = this.repo!
    const hash = this.commit!.hash
    const id = ++this.#commitDiffId
    this.commitFile = file
    try {
      const diff = await api.CommitDiff(repo.path, hash, file)
      if (id === this.#commitDiffId && diff) this.commitDiff = { id: `${repo.path}|${hash}|${file.path}`, path: file.path, diff }
    } catch (e) {
      if (id === this.#commitDiffId) this.fail(e)
    }
  }

  // --- Branches and syncing

  async switchBranch(branch: Branch) {
    const repo = this.repo!
    try {
      await api.SwitchBranch(repo.path, branch.name, branch.remote)
    } catch (e) {
      if (message(e).includes('would be overwritten')) {
        this.toast(`Your changes clash with files on ${branch.name}.`, { label: 'Stash and switch', run: () => void this.#stashAndSwitch(repo, branch) }, true)
      } else this.fail(e)
    }
    await this.refresh()
  }

  /** Starts a branch at a commit, and offers to stash if the files are in the way. */
  async branchFrom(name: string, hash: string, stash = false): Promise<boolean> {
    const from = this.repo
    let clash = false
    const done = await this.#change(async (repo) => {
      if (stash) await api.StashSave(repo.path, '')
      await api.BranchFrom(repo.path, name, hash).catch((e) => {
        if (!message(e).includes('would be overwritten')) throw e
        clash = true
      })
    })
    if (stash) await this.#loadStashes()
    if (from !== this.repo) return false
    if (clash) this.toast(`Your changes clash with files on ${name}.`, { label: 'Stash and switch', run: () => { if (from === this.repo) void this.branchFrom(name, hash, true) } }, true)
    else if (done) this.toast(`Switched to ${name}${stash ? '. Your changes are in a stash.' : ''}`)
    return !!done
  }

  async #stashAndSwitch(repo: RepoInfo, branch: Branch) {
    if (repo !== this.repo) return
    const done = await this.#change(async () => {
      await api.StashSave(repo.path, '')
      await api.SwitchBranch(repo.path, branch.name, branch.remote)
    })
    await this.#loadStashes()
    if (done) this.toast(`Switched to ${branch.name}. Your changes are in a stash.`)
  }

  async createBranch(name: string) {
    const repo = this.repo!
    try {
      await api.CreateBranch(repo.path, name)
    } catch (e) {
      this.fail(e)
    }
    await this.refresh()
  }

  /** Whether there is a branch here, and another to merge or rebase with. */
  get canJoin(): boolean {
    const s = this.status
    return !!s?.branch && !!s.head && !s.operation && this.branches.length > 1
  }

  /** The one sync button: what it should do right now. */
  get sync(): { label: string; action: 'fetch' | 'pull' | 'push' | 'publish'; count: number; enabled: boolean } {
    const s = this.status
    if (s?.operation) return { label: 'Fetch', action: 'fetch', count: 0, enabled: s.hasRemote }
    if (!s?.hasRemote) return { label: 'Publish', action: 'publish', count: 0, enabled: !!s }
    if (s.branch && s.head && !s.upstream) return { label: 'Publish branch', action: 'push', count: 0, enabled: true }
    if (s.behind > 0) return { label: 'Pull', action: 'pull', count: s.behind, enabled: true }
    if (s.ahead > 0) return { label: 'Push', action: 'push', count: s.ahead, enabled: true }
    return { label: 'Fetch', action: 'fetch', count: 0, enabled: true }
  }

  /** Puts this repository on GitHub. Returns what went wrong, or nothing. */
  async publish(owner: string, name: string, about: string, hidden: boolean): Promise<string> {
    const repo = this.repo
    if (!repo || this.syncing) return ''
    this.syncing = true
    let problem = ''
    try {
      const made = await PullService.Publish(repo.path, owner, name, about, hidden)
      const page = `https://github.com/${made?.owner}/${made?.name}`
      this.toast(`Published to ${made?.owner}/${made?.name}`, { label: 'View on GitHub', run: () => this.browse(page) })
      this.publishing = false
    } catch (e) {
      problem = message(e)
    }
    this.syncing = false
    await this.refresh()
    if (repo !== this.repo) return ''
    if (this.status?.hasRemote) {
      // It has a home now, so its pull requests and builds can be looked up.
      pulls.forget()
      void builds.restart()
      if (problem) {
        this.publishing = false
        this.toast(problem, undefined, true)
        return ''
      }
    }
    return problem
  }

  /** Returns whether it worked. */
  async runSync(action: 'fetch' | 'pull' | 'push'): Promise<boolean> {
    const repo = this.repo
    if (!repo || this.syncing) return false
    if (action === 'pull' && this.status?.ahead && this.status.behind) {
      await this.#askHowToPull()
      return false
    }
    let worked = true
    this.syncing = true
    this.#fetchedAt.set(repo.path, Date.now())
    try {
      await this.#fetching
      await { fetch: api.Fetch, pull: api.Pull, push: api.Push }[action](repo.path)
    } catch (e) {
      worked = false
      // The pull itself may be what found the other side's commits.
      const denied = action === 'push' && this.account && /permission to .+ denied|write access to repository not granted|error: 403/i.test(message(e))
      if (denied && (await this.#offerFork(repo))) return false
      if (!message(e).includes('both have new commits')) this.fail(e)
    } finally {
      this.syncing = false
    }
    await Promise.all([this.refresh(), this.#reloadHistory()]) // other branches may have moved too
    if (!worked && action === 'pull' && repo === this.repo && this.status?.ahead && this.status.behind) await this.#askHowToPull()
    return worked
  }

  /** Fetches on the schedule in Settings. Failing is fine: there is always a next time. */
  async #fetchQuietly() {
    const repo = this.repo
    const every = settings.values.autoFetch * 60_000
    if (!repo || !every || this.syncing || !this.status?.hasRemote || !navigator.onLine) return
    if (Date.now() - (this.#fetchedAt.get(repo.path) ?? 0) < every) return
    this.#fetchedAt.set(repo.path, Date.now())
    this.#fetching = Promise.resolve(api.Fetch(repo.path)).catch((e) => console.warn(e))
    await this.#fetching
    await Promise.all([this.refresh(), this.#reloadHistory()])
  }

  togglePalette() {
    if (!this.palette) this.#returnTo = document.activeElement as HTMLElement | null
    else this.#returnTo?.focus()
    this.palette = !this.palette
  }

  // --- GitHub account

  signedIn(account: Account) {
    this.account = account
    this.signingIn = false
    this.toast(`Signed in as ${account.login}`)
  }

  async signOut() {
    try {
      await AccountService.SignOut()
      this.account = null
      this.toast('Signed out of GitHub')
    } catch (e) {
      this.fail(e)
    }
  }

  // --- Messages

  toast(text: string, action?: Toast['action'], error = false) {
    const id = ++this.#toastId
    this.toasts = [...this.toasts.slice(-2), { id, text, action, error }]
    setTimeout(() => this.dismiss(id), action ? 12_000 : error ? 10_000 : 7_000)
  }

  fail(e: unknown) {
    console.error(e)
    const [, first, rest] = /would be overwritten by [\w-]+:\n\s*(.+)((?:\n\s+.+)*)/.exec(message(e)) ?? []
    const more = rest?.split('\n').length - 1
    void this.#explain(message(e), first ? `This would overwrite your changes to ${first}${more > 0 ? ` and ${more} more` : ''}. Commit or stash them first.` : message(e))
  }

  /** Offers a fix if there is one for this error, and otherwise only says what it was. */
  async #explain(error: string, words: string) {
    const fix = await FixService.Find(error).catch(() => null)
    if (fix) this.fixing ??= fix
    else this.toast(words, undefined, true)
  }

  /** Carries on after a fix. */
  async fixed(fix: Fix) {
    this.fixing = null
    if (fix.id.startsWith('tool-') || fix.id === 'sandbox') return this.toast(fix.id === 'sandbox' ? 'Windows Sandbox is ready.' : `${fix.title.replace('Install ', '')} is ready.`)
    this.toast( fix.identity ? 'Git knows who you are now. Try that again.' : 'That worked. Git is ready.')
    if (this.repo) return this.refresh()
    try {
      const repo = await api.InitialRepo()
      if (repo) await this.#show(repo)
    } catch (e) {
      this.fail(e)
    }
  }

  showTools = () => {
    this.section = 'tools'
    this.view = 'settings'
  }

  dismiss(id: number) {
    this.toasts = this.toasts.filter((t) => t.id !== id)
  }
}

export const store = new Store()
