import { AccountService, RepoService as api } from '../../bindings/github.com/vxpzr/slipstream'
import type { Account, RepoInfo } from '../../bindings/github.com/vxpzr/slipstream'
import type { Branch, Commit, Diff, DiffLine, File, Status } from '../../bindings/github.com/vxpzr/slipstream/internal/git'

import { settings } from './settings.svelte'

export type { Branch, Commit, Diff, DiffLine, File, RepoInfo, Status }
export type View = 'inbox' | 'changes' | 'history' | 'pulls' | 'settings'
export type Group = 'conflicted' | 'staged' | 'unstaged'
export type Selection = { path: string; group: Group }
export type Toast = { id: number; text: string; error: boolean; action?: { label: string; run: () => void } }
export type LoadedDiff = { id: string; path: string; diff: Diff }

const PAGE = 200
const POLL_MS = 3000

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

class Store {
  ready = $state(false)
  repo = $state.raw<RepoInfo | null>(null)
  recents = $state.raw<RepoInfo[]>([])
  view = $state<View>('changes')
  status = $state.raw<Status | null>(null)
  branches = $state.raw<Branch[]>([])

  selected = $state.raw<Selection | null>(null)
  diff = $state.raw<LoadedDiff | null>(null)
  summary = $state('')
  body = $state('')
  committing = $state(false)

  commits = $state.raw<Commit[]>([])
  allLoaded = $state(false)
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
      this.fail(e)
    }
    this.recents = (await api.Recents().catch(() => [])) ?? []
    this.ready = true
    setInterval(() => {
      if (document.visibilityState === 'visible' && document.hasFocus()) void this.refresh()
    }, POLL_MS)
    setInterval(() => void this.#fetchQuietly(), 30_000)
    window.addEventListener('focus', () => void this.refresh())
  }

  // --- Repositories

  async openRepo(path: string) {
    if (path === this.repo?.path) return
    try {
      const repo = await api.OpenRepo(path)
      if (repo) await this.#show(repo)
    } catch (e) {
      this.fail(e)
    }
  }

  async pickRepo() {
    try {
      const repo = await api.PickRepo()
      if (repo) await this.#show(repo)
    } catch (e) {
      this.fail(e)
    }
  }

  async #show(repo: RepoInfo) {
    // Load the new repository first, so the old one stays up until there is something to swap in.
    const [status, commits, branches] = await Promise.all([
      api.Status(repo.path), api.Log(repo.path, 0, PAGE), api.Branches(repo.path),
    ])
    this.#refreshId++
    this.#commitId++
    this.#commitDiffId++
    this.repo = repo
    this.status = status
    this.branches = branches ?? []
    this.commits = commits ?? []
    this.allLoaded = this.commits.length < PAGE
    this.selected = this.diff = this.commit = this.commitFiles = this.commitFile = this.commitDiff = null
    this.summary = this.body = ''
    this.#keepSelection([])
    void this.#loadDiff()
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
    if (!same(status, this.status)) {
      this.status = status
      this.#keepSelection(before)
    }
    await Promise.all([this.#loadDiff(), moved ? this.#reloadHistory() : null])
  }

  async #reloadHistory() {
    const repo = this.repo!
    try {
      const count = Math.max(PAGE, this.commits.length)
      const [commits, branches] = await Promise.all([api.Log(repo.path, 0, count), api.Branches(repo.path)])
      if (repo !== this.repo) return
      this.branches = branches ?? []
      if (!same(commits, this.commits)) this.commits = commits ?? []
      this.allLoaded = this.commits.length < count
    } catch (e) {
      this.fail(e)
    }
  }

  async loadMoreCommits() {
    const repo = this.repo
    if (!repo || this.allLoaded || this.#loadingLog) return
    this.#loadingLog = true
    try {
      const next = (await api.Log(repo.path, this.commits.length, PAGE)) ?? []
      if (repo !== this.repo) return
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
    this.selected = sel
    void this.#loadDiff()
  }

  async #loadDiff() {
    const repo = this.repo
    const sel = this.selected
    const file = sel && this.files().find((f) => f.path === sel.path && f.group === sel.group)
    if (!repo || !file) {
      this.diff = null
      return
    }
    try {
      const { path, orig, kind, group } = file
      const id = `${repo.path}|${group}|${path}`
      const known = this.diff?.id === id ? this.diff.diff.tag : ''
      const diff = await api.Diff(repo.path, { path, orig, kind }, group === 'staged', known)
      if (repo !== this.repo || sel !== this.selected || !diff) return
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

  async commitStaged() {
    const repo = this.repo
    if (!repo || this.committing || !this.summary.trim() || !this.status?.staged?.length) return
    this.committing = true
    const { summary, body } = this
    try {
      await this.#queue
      const hash = await api.Commit(repo.path, summary, body)
      if (repo === this.repo) this.summary = this.body = ''
      this.toast(`Committed “${summary.trim()}”`, { label: 'Undo', run: () => void this.#undo(repo, hash, summary, body) })
    } catch (e) {
      this.fail(e)
    } finally {
      this.committing = false
    }
    await this.refresh()
  }

  async #undo(repo: RepoInfo, hash: string, summary: string, body: string) {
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

  async selectCommit(commit: Commit) {
    const repo = this.repo!
    const id = ++this.#commitId
    this.commit = commit
    try {
      const files = (await api.CommitFiles(repo.path, commit.hash)) ?? []
      if (id !== this.#commitId) return
      this.commitFiles = { hash: commit.hash, files }
      if (files[0]) await this.selectCommitFile(files[0])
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
      this.fail(e)
    }
    await this.refresh()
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

  /** The one sync button: what it should do right now. */
  get sync(): { label: string; action: 'fetch' | 'pull' | 'push'; count: number; enabled: boolean } {
    const s = this.status
    if (!s?.hasRemote) return { label: 'No remote', action: 'fetch', count: 0, enabled: false }
    if (s.branch && s.head && !s.upstream) return { label: 'Publish branch', action: 'push', count: 0, enabled: true }
    if (s.behind > 0) return { label: 'Pull', action: 'pull', count: s.behind, enabled: true }
    if (s.ahead > 0) return { label: 'Push', action: 'push', count: s.ahead, enabled: true }
    return { label: 'Fetch', action: 'fetch', count: 0, enabled: true }
  }

  /** Returns whether it worked. */
  async runSync(action: 'fetch' | 'pull' | 'push'): Promise<boolean> {
    const repo = this.repo
    if (!repo || this.syncing) return false
    let worked = true
    this.syncing = true
    this.#fetchedAt.set(repo.path, Date.now())
    try {
      await this.#fetching
      await { fetch: api.Fetch, pull: api.Pull, push: api.Push }[action](repo.path)
    } catch (e) {
      worked = false
      this.fail(e)
    } finally {
      this.syncing = false
    }
    await this.refresh()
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
    await this.refresh()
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
    setTimeout(() => this.dismiss(id), error ? 10_000 : 7_000)
  }

  fail(e: unknown) {
    console.error(e)
    this.toast(message(e), undefined, true)
  }

  dismiss(id: number) {
    this.toasts = this.toasts.filter((t) => t.id !== id)
  }
}

export const store = new Store()
