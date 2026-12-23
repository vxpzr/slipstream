import { untrack } from 'svelte'
import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Hit } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import { store } from './store.svelte'

/** Looks through the history of every branch. */
class Search {
  text = $state('')
  /** Whether to look in the lines that commits changed, instead of what was written about them. */
  code = $state(false)
  hits = $state.raw<Hit[]>([])
  partial = $state(false)
  busy = $state(false)
  problem = $state('')
  /** What the hits are for, or '' while there are none to show. */
  shown = $state.raw({ text: '', code: false })
  /** Goes up whenever the search field should take the keyboard. */
  asked = $state(0)

  #id = 0
  #timer = 0
  #running: { cancel: () => unknown } | null = null

  active = $derived(this.shown.text !== '')

  open(text?: string) {
    store.view = 'history'
    store.tab = 'commits'
    this.asked++
    if (text !== undefined) this.look(text)
  }

  look(text: string, code = this.code) {
    this.text = text
    this.code = code
    const id = ++this.#id
    clearTimeout(this.#timer)
    void this.#running?.cancel()
    this.#running = null
    this.problem = ''
    if (!text.trim()) {
      this.busy = false
      this.hits = []
      this.shown = { text: '', code }
      return
    }
    this.busy = true
    this.#timer = window.setTimeout(() => void this.#run(id, text, code), code ? 450 : 200)
  }

  async #run(id: number, text: string, code: boolean) {
    const repo = store.repo
    if (!repo) return
    try {
      const asking = api.Search(repo.path, text, code)
      this.#running = asking
      const found = await asking
      if (id !== this.#id) return
      this.hits = found?.hits ?? []
      this.partial = !!found?.partial
      this.shown = { text, code }
      if (this.hits[0]) this.pick(this.hits[0])
    } catch (e) {
      if (id !== this.#id) return
      this.hits = []
      this.shown = { text, code }
      this.problem = e instanceof Error ? e.message : String(e)
    }
    this.busy = false
  }

  /** Opens a commit at the file that matched. */
  pick(hit: Hit) {
    const { text, code } = this.shown
    const repo = store.repo
    if (!repo) return
    const inFile = hit.why === 'file' || hit.why === 'code'
    void store.selectCommit(hit, inFile ? api.FoundIn(repo.path, hit.hash, text, code).catch(() => '') : undefined)
  }

  clear() {
    untrack(() => this.look('', false))
  }
}

export const search = new Search()
