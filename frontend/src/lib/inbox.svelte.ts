import { AccountService, PullService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Slug } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import type { Inbox as Box, InboxPull, Notice } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
import type { Row } from './MotionList.svelte'
import { Pulls, shared } from './pulls.svelte'
import { store, type View } from './store.svelte'

export type { InboxPull, Notice }
export type Item = Row & { title?: string; count?: number; clear?: boolean; pull?: InboxPull; mine?: boolean; notice?: Notice }
/** What is open beside the list. It stays open even if its row goes away. */
export type Shown = { id: string; pulls: Pulls; number: number } | { id: string; page: PageRef; notice?: Notice } | { id: string; notice: Notice }
/** An issue has a number. A release has a tag, or only an ID. */
export type PageRef = { repo: Slug; number?: number; tag?: string; release?: number }

const STALE_MS = 60_000
const POLL_MS = 5 * 60_000
const SEARCH_LAG_MS = 3000 // GitHub's search takes a moment to notice a change

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))
const nameOf = (s: Slug) => `${s.owner}/${s.name}`.toLowerCase()

class Inbox {
  box = $state.raw<Box | null>(null)
  error = $state('')
  loading = $state(false)
  selected = $state<string | null>(null)
  shown = $state.raw<Shown | null>(null)

  /** Each repository keeps its own state, so moving between two never blanks the one leaving. */
  #visits = $state.raw<Record<string, Pulls>>({})
  /** Notifications marked as read here, and how new they were. News after that brings them back. */
  #read = $state.raw<Record<string, string>>({})
  /** Where links were followed from, to go back to. */
  trail = $state.raw<{ view: View; shown: Shown | null; selected: string | null }[]>([])
  #login = ''
  #session = 0
  #id = 0
  #loadedAt = 0

  constructor() {
    setInterval(() => {
      if (document.visibilityState === 'visible') this.refreshIfStale(POLL_MS)
    }, 30_000)
    window.addEventListener('focus', () => this.refreshIfStale())
    shared.listeners.add(() => setTimeout(() => void this.refresh(), SEARCH_LAG_MS))
  }

  notices = $derived((this.box?.notices ?? []).filter((n) => !this.isRead(n)))
  /** What the number in the sidebar counts: things other people or machines are telling the user. */
  count = $derived((this.box?.reviews?.length ?? 0) + this.notices.length)

  items = $derived.by(() => {
    const out: Item[] = []
    const add = (id: string, title: string, rows: Item[], clear = false) => {
      if (rows.length) out.push({ key: `h:${id}`, height: 36, header: true, title, count: rows.length, clear }, ...rows)
    }
    const pull = (group: string) => (p: InboxPull): Item => ({
      key: `${group}:${nameOf(p.repo)}#${p.number}`, height: 58, pull: this.#fresh(p), mine: group === 'mine',
    })
    add('reviews', 'Waiting for your review', (this.box?.reviews ?? []).map(pull('review')))
    add('mine', 'Your pull requests', (this.box?.mine ?? []).map(pull('mine')))
    add('notices', 'Notifications', this.notices.map((notice) => ({ key: this.#noticeKey(notice), height: 58, notice })), true)
    return out
  })

  /** Called when the user signs in or out. */
  start(login: string) {
    if (login === this.#login) return
    this.#login = login
    this.#session++
    this.#id++
    this.box = this.shown = this.selected = null
    this.trail = []
    this.error = ''
    this.loading = false
    this.#visits = {}
    this.#read = {}
    if (login) void this.refresh()
  }

  refreshIfStale(age = STALE_MS) {
    if (this.#login && !this.loading && Date.now() - this.#loadedAt > age) void this.refresh()
  }

  async refresh(byHand = false) {
    if (!this.#login) return
    const id = ++this.#id
    this.loading = true
    this.#loadedAt = Date.now()
    try {
      const box = await api.Inbox()
      if (id !== this.#id || !box) return
      this.box = box
      this.error = ''
    } catch (e) {
      if (id !== this.#id) return
      this.error = message(e)
      if (byHand && this.box) store.fail(e)
      const session = this.#session
      const account = await AccountService.Current().catch(() => store.account)
      if (session === this.#session && !account) store.account = null
    } finally {
      if (id === this.#id) this.loading = false
    }
  }

  select(item: Item) {
    const { pull, notice } = item
    this.selected = item.key
    this.trail = []
    if (pull) this.visit(pull.repo, pull.number, pull)
    else if (notice?.type === 'PullRequest' && notice.number) this.visit(notice.repo, notice.number)
    else if (notice?.type === 'Issue' && notice.number) this.read({ repo: notice.repo, number: notice.number }, notice)
    else if (notice?.release) this.read({ repo: notice.repo, release: notice.release }, notice)
    else if (notice) this.shown = { id: item.key, notice }
  }

  /** Follows a link to something the inbox can show, and remembers the way back. */
  follow(open: () => void) {
    this.trail = [...this.trail, { view: store.view, shown: this.shown, selected: this.selected }]
    this.selected = null
    store.view = 'inbox'
    open()
  }

  back() {
    const last = this.trail.at(-1)
    if (!last) return
    this.trail = this.trail.slice(0, -1)
    this.shown = last.shown
    this.selected = last.selected
    store.view = last.view
  }

  read(page: PageRef, notice?: Notice) {
    this.shown = { id: `${nameOf(page.repo)}#${page.number ?? page.tag ?? `r${page.release}`}`, page, notice }
  }

  visit(repo: Slug, number: number, known?: InboxPull, tab: 'conversation' | 'files' = 'conversation') {
    const name = nameOf(repo)
    let pulls = this.#visits[name]
    if (!pulls) {
      pulls = new Pulls(repo)
      this.#visits = { ...this.#visits, [name]: pulls }
      const made = pulls
      void api.Find(repo).then((path) => (made.local = path), (e) => console.error(e))
    }
    if (known) pulls.known = { ...pulls.known, [number]: known }
    const id = `${name}#${number}`
    if (this.shown?.id !== id) pulls.tab = tab
    this.shown = { id, pulls, number }
    void pulls.select(number)
  }

  /** The open pull request is often newer than the list. */
  #fresh(p: InboxPull): InboxPull {
    const d = this.#visits[nameOf(p.repo)]?.details[p.number]
    if (!d || String(d.updated) < String(p.updated)) return p
    return { ...p, title: d.title, state: d.state, checks: d.checks, review: d.review }
  }

  // Folded workflow runs keep one row as new runs come in.
  #noticeKey = (n: Notice) => (n.type === 'CheckSuite' ? `n:${nameOf(n.repo)}|${n.title}` : `n:${n.ids?.[0]}`)

  isRead = (n: Notice) => (n.ids ?? []).every((id) => this.#read[id] >= String(n.updated))

  async markRead(notice: Notice, advance = true) {
    if (this.isRead(notice)) return
    const ids = notice.ids ?? []
    const key = this.#noticeKey(notice)
    if (this.selected === key) {
      const rows = this.items.filter((i) => !i.header)
      const at = rows.findIndex((i) => i.key === key)
      const next = rows[at + 1] ?? rows[at - 1]
      if (!advance) this.selected = null
      else if (next) this.select(next)
      else this.selected = this.shown = null
    }
    await this.#mark([notice], () => api.MarkRead(ids))
  }

  async markAllRead() {
    const box = this.box
    if (!box) return
    const all = this.notices
    if (all.some((n) => this.#noticeKey(n) === this.selected)) this.selected = this.shown = null
    await this.#mark(all, () => api.MarkAllRead(box.asOf))
  }

  async #mark(notices: Notice[], send: () => PromiseLike<void>) {
    const before = this.#read
    const session = this.#session
    const marks = Object.fromEntries(notices.flatMap((n) => (n.ids ?? []).map((id) => [id, String(n.updated)])))
    this.#read = { ...before, ...marks }
    try {
      await send()
    } catch (e) {
      if (session !== this.#session) return
      this.#read = Object.fromEntries(Object.entries(this.#read).filter(([id]) => !(id in marks) || id in before))
      store.fail(e)
      void this.refresh()
    }
  }
}

export const inbox = new Inbox()
