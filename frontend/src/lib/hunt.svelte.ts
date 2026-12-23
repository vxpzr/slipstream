import { RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import { search } from './search.svelte'
import { store, type Commit, type RepoInfo } from './store.svelte'
import { work } from './work.svelte'

export type Answer = 'good' | 'bad' | 'skip'

/** Names the stash that is made before starting, so that it can be offered back at the end. */
const BEFORE = 'Before finding what broke it'
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** About how many tests it takes to tell this many commits apart. */
export const tests = (commits: number) => Math.ceil(Math.log2(Math.max(1, commits)))
export const count = (n: number, one: string) => `${n} ${n === 1 ? one : `${one}s`}`

/** Finds the commit that broke something, by testing the ones half way. */
class Hunt {
  /** Open while choosing where to start. `good` is where it still worked, once that is known. */
  asking = $state.raw<{ good: Commit | null } | null>(null)
  busy = $state(false)

  now = $derived(store.status?.bisect ?? null)
  over = $derived(!!this.now && (!!this.now.found || !!this.now.suspects?.length))
  canStart = $derived(!!store.status?.branch && !!store.status.head && !store.status.operation && !store.joining)

  /** Loaded commits that can no longer be the cause. */
  ruledOut = $derived.by(() => {
    const out = new Set<string>()
    const n = this.now
    if (!n?.bad || !n.good?.length) return out
    const byHash = new Map(store.commits.map((c) => [c.hash, c]))
    const from = (starts: string[]) => {
      const found = new Set<string>()
      const next = [...starts]
      while (next.length) {
        const c = byHash.get(next.pop()!)
        if (!c || found.has(c.hash)) continue
        found.add(c.hash)
        next.push(...(c.parents ?? []))
      }
      return found
    }
    const [broken, fine] = [from([n.bad]), from(n.good)]
    for (const c of store.commits) if (!broken.has(c.hash) || fine.has(c.hash)) out.add(c.hash)
    return out
  })

  /** What is known about a commit, in a word or two. */
  mark(hash: string): { text: string; kind: string } | null {
    const n = this.now
    if (!n) return null
    if (n.found?.hash === hash) return { text: 'Broke it', kind: 'bad' }
    if (n.testing?.hash === hash) return { text: 'Testing', kind: 'now' }
    if (n.bad === hash) return { text: 'Broken', kind: 'bad' }
    if (n.good?.includes(hash)) return { text: 'Works', kind: 'good' }
    if (n.skipped?.includes(hash)) return { text: 'Can’t tell', kind: 'skip' }
    return null
  }

  ask(good: Commit | null = null) {
    if (this.canStart) this.asking = { good }
  }

  /** Runs one step. Files that a test changed can be in the way, so it offers to stash those. */
  async #run(run: (repo: RepoInfo) => PromiseLike<unknown>, then: () => void, stash = false) {
    if (this.busy) return
    this.busy = true
    const from = store.repo
    const at = this.now?.testing?.hash.slice(0, 7)
    let clash = false
    const done = await store.change(async (repo) => {
      if (stash) await api.StashSave(repo.path, at ? `Left over from testing ${at}` : 'Left over from testing')
      try {
        await run(repo)
      } catch (e) {
        if (!message(e).includes('would be overwritten')) throw e
        clash = true
      }
    })
    this.busy = false
    if (from !== store.repo || !done) return
    if (clash) {
      store.toast('Files that changed while testing are in the way.', { label: 'Stash them and carry on', run: () => { if (from === store.repo) void this.#run(run, then, true) } }, true)
    } else then()
  }

  /** Shows where the search is now, if that is what the user is looking at. */
  #follow = () => {
    const n = this.now
    if (n?.found) void store.showCommit(n.found.hash)
    else if (n?.suspects?.[0]) void store.showCommit(n.suspects[0].hash)
    else if (n?.testing && store.view === 'history' && !search.text) void store.selectCommit(n.testing)
  }

  async start(good: Commit, stash: boolean): Promise<string> {
    if (this.busy) return ''
    this.busy = true
    let problem = ''
    await store.change(async (repo) => {
      try {
        if (stash) await api.StashSave(repo.path, BEFORE)
        await api.StartBisect(repo.path, good.hash)
      } catch (e) {
        problem = message(e)
      }
    })
    this.busy = false
    if (problem) return problem
    this.asking = null
    this.#follow()
    return ''
  }

  answer(what: Answer) {
    const hash = this.now?.testing?.hash
    if (hash) void this.#run((repo) => api.AnswerBisect(repo.path, hash, what), this.#follow)
  }

  undo() {
    void this.#run((repo) => api.UndoAnswer(repo.path), this.#follow)
  }

  /** Goes back to the branch, and can revert the commit that was found. */
  finish(revert: Commit | null = null) {
    store.stopping = false
    const branch = this.now?.from ?? ''
    void this.#run((repo) => api.Abort(repo.path), () => void this.#back(branch, revert))
  }

  async #back(branch: string, revert: Commit | null) {
    const repo = store.repo
    if (!repo) return
    if (revert) await work.revert(revert)
    const mine = (await api.Stashes(repo.path).catch(() => null))?.find((s) => s.message === BEFORE && s.branch === branch)
    if (repo !== store.repo) return
    if (mine && store.status?.operation) store.toast(`You’re back on ${branch}. Your changes are in a stash, for after this.`)
    else if (mine) store.toast(`You’re back on ${branch}. Your changes are in a stash.`, { label: 'Bring them back', run: () => { if (repo === store.repo) void store.restoreStash(mine) } })
    else if (!revert) store.toast(`You’re back on ${/^[0-9a-f]{40,64}$/.test(branch) ? branch.slice(0, 7) : branch}`)
  }
}

export const hunt = new Hunt()
