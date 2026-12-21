import { AccountService, PullService as api } from '../../bindings/github.com/vxpzr/slipstream'
import type { Slug } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import type { Pull, PullDetail, PullFiles } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
import { store } from './store.svelte'

export type { Pull, PullDetail, PullFiles }
export type Filter = 'open' | 'closed'
export type Tab = 'conversation' | 'files'
export type Verdict = 'comment' | 'approve' | 'changes'
export type Draft = { text: string; verdict: Verdict }
type List = { pulls: Pull[]; total: number; next: string }

const STALE_MS = 30_000
const SETTLE_MS = 120

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

class Pulls {
  /** undefined until known, null when the repository is not on GitHub. */
  slug = $state.raw<Slug | null | undefined>(undefined)
  filter = $state<Filter>('open')
  tab = $state<Tab>('conversation')
  lists = $state.raw<Partial<Record<Filter, List>>>({})
  listError = $state('')
  loading = $state(false)

  selected = $state<number | null>(null)
  known = $state.raw<Record<number, Pull>>({})
  details = $state.raw<Record<number, PullDetail>>({})
  files = $state.raw<Record<number, PullFiles>>({})
  errors = $state.raw<Record<number, string>>({})
  /** The open file in each pull request. */
  file = $state.raw<Record<number, string>>({})

  /** Unsent words. These outlive a change of repository, so nothing typed is lost. */
  drafts = $state.raw<Record<string, Draft>>({})
  busy = $state(false)
  merging = $state<number | null>(null)

  #key = ''
  #session = 0 // changes with the repository or account, so late answers are dropped
  #listId = 0
  #selectId = 0
  #loadedAt = 0
  #filesFrom: Record<number, string> = {}
  #loadingMore = false

  /** Called whenever the view is shown, or its repository or account changes. */
  async open(repo: string, login: string) {
    const key = `${login}|${repo}`
    if (key === this.#key && this.slug !== undefined) return this.refreshIfStale()
    this.#key = key
    const session = ++this.#session
    this.#listId++
    this.#selectId++
    this.slug = undefined
    this.lists = {}
    this.listError = ''
    this.loading = false
    this.selected = this.merging = null
    this.known = {}
    this.details = {}
    this.files = {}
    this.errors = {}
    this.file = {}
    this.filter = 'open'
    this.#filesFrom = {}
    this.#loadedAt = 0
    this.#loadingMore = false
    if (!login) return
    try {
      const slug = await api.Slug(repo)
      if (session !== this.#session) return
      this.slug = slug
      if (slug) await this.refresh()
    } catch (e) {
      if (session !== this.#session) return
      this.slug = null
      store.fail(e)
    }
  }

  refreshIfStale() {
    if (this.slug && Date.now() - this.#loadedAt > STALE_MS) void this.refresh()
  }

  async refresh(byHand = false) {
    const slug = this.slug
    if (!slug) return
    const filter = this.filter
    const id = ++this.#listId
    this.loading = true
    this.#loadedAt = Date.now()
    try {
      // Load as far down as the user already has, so the list does not shrink under them.
      const want = this.lists[filter]?.pulls.length ?? 0
      let list: List = { pulls: [], total: 0, next: '' }
      do {
        const page = await api.List(slug, filter === 'closed', list.next)
        if (id !== this.#listId || !page) return
        list = this.#join(list, page)
      } while (list.next && list.pulls.length < want)
      this.listError = ''
      this.#setList(filter, list)
      if (this.selected === null) {
        if (list.pulls[0]) void this.select(list.pulls[0].number)
      } else void this.select(this.selected)
    } catch (e) {
      if (id !== this.#listId) return
      this.listError = message(e)
      if (byHand && this.lists[filter]) store.fail(e)
      void this.#checkAccount()
    } finally {
      if (id === this.#listId) this.loading = false
    }
  }

  async loadMore() {
    const slug = this.slug
    const filter = this.filter
    const list = this.lists[filter]
    if (!slug || !list?.next || this.#loadingMore || this.loading) return
    this.#loadingMore = true
    const id = this.#listId
    try {
      const page = await api.List(slug, filter === 'closed', list.next)
      if (id === this.#listId && page) this.#setList(filter, this.#join(list, page))
    } catch (e) {
      if (id === this.#listId) store.fail(e)
    } finally {
      this.#loadingMore = false
    }
  }

  #join(list: List, page: { pulls: Pull[] | null; total: number; next: string }): List {
    // Rows can move between pages while they load.
    const seen = new Set(list.pulls.map((p) => p.number))
    return { pulls: [...list.pulls, ...(page.pulls ?? []).filter((p) => !seen.has(p.number))], total: page.total, next: page.next }
  }

  #setList(filter: Filter, list: List) {
    this.lists = { ...this.lists, [filter]: list }
    this.known = { ...this.known, ...Object.fromEntries(list.pulls.map((p) => [p.number, p])) }
  }

  setFilter(filter: Filter) {
    if (filter === this.filter) return
    this.filter = filter
    this.listError = ''
    this.#selectId++
    this.selected = this.lists[filter]?.pulls[0]?.number ?? null
    void this.refresh()
  }

  select(number: number) {
    return this.#load(number, SETTLE_MS)
  }

  async #load(number: number, wait: number, tries = 0) {
    const slug = this.slug
    if (!slug) return
    const id = ++this.#selectId
    this.selected = number
    // Skip the ones passed over while an arrow key is held down.
    await new Promise((done) => setTimeout(done, wait))
    if (id !== this.#selectId) return
    try {
      const detail = await api.Detail(slug, number)
      if (id !== this.#selectId || !detail) return
      this.details = { ...this.details, [number]: detail }
      if (this.errors[number]) this.errors = { ...this.errors, [number]: '' }
      // GitHub may still be working out whether this can merge. Look again shortly.
      const again = () => {
        if (detail.state === 'open' && detail.merge.state === 'checking' && tries < 4) void this.#load(number, 2000, tries + 1)
      }
      const version = detail.headSha + detail.base
      if (this.#filesFrom[number] === version) return again()
      const files = await api.Files(slug, number)
      if (id !== this.#selectId || !files) return
      this.#filesFrom[number] = version
      this.files = { ...this.files, [number]: files }
      const list = files.files ?? []
      if (list[0] && !list.some((f) => f.path === this.file[number])) this.selectFile(number, list[0].path)
      again()
    } catch (e) {
      if (id !== this.#selectId) return
      this.errors = { ...this.errors, [number]: message(e) }
      void this.#checkAccount()
    }
  }

  #draftKey = (number: number) => `${this.slug?.owner}/${this.slug?.name}#${number}`

  draft(number: number): Draft {
    return this.drafts[this.#draftKey(number)] ?? { text: '', verdict: 'comment' }
  }

  setDraft(number: number, change: Partial<Draft>) {
    this.drafts = { ...this.drafts, [this.#draftKey(number)]: { ...this.draft(number), ...change } }
  }

  /** Sends the comment or review. A failed one stays in the box. */
  async send(number: number) {
    const slug = this.slug
    const detail = this.details[number]
    const { text, verdict } = this.draft(number)
    if (!slug || !detail || this.busy || (verdict !== 'approve' && !text.trim())) return
    const key = this.#draftKey(number)
    const done = { comment: 'Comment added', approve: `Approved #${number}`, changes: `Requested changes on #${number}` }[verdict]
    await this.#act(number, done, async () => {
      if (verdict === 'comment') await api.Comment(slug, number, text)
      else await api.Review(slug, number, detail.headSha, verdict, text)
      const { [key]: _, ...rest } = this.drafts
      this.drafts = rest
    })
  }

  /** Merges exactly the commit that was on screen when the user agreed to it. */
  async merge(number: number, sha: string, method: string) {
    const slug = this.slug
    if (!slug || this.busy) return
    await this.#act(number, `Merged #${number}`, () => api.Merge(slug, number, sha, method))
  }

  async #act(number: number, done: string, run: () => PromiseLike<void>) {
    const session = this.#session
    this.busy = true
    try {
      await run()
      store.toast(done)
    } catch (e) {
      store.fail(e)
      void this.#checkAccount()
    } finally {
      this.busy = false
      this.merging = null
    }
    // Look again either way: a lost connection can hide that it worked.
    if (session !== this.#session) return
    if (this.selected === number) await this.#load(number, 0)
    if (session === this.#session) void this.refresh()
  }

  selectFile(number: number, path: string) {
    this.file = { ...this.file, [number]: path }
  }

  /** A failed request can mean that GitHub ended the sign-in. */
  async #checkAccount() {
    const session = this.#session
    const account = await AccountService.Current().catch(() => store.account)
    if (session === this.#session && !account) store.account = null
  }
}

export const pulls = new Pulls()
