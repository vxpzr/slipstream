import { Clipboard } from '@wailsio/runtime'
import { PullService, RepoService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { BranchInfo } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import { hunt } from './hunt.svelte'
import { folderName, type MenuItem } from './menu'
import { store, type Branch, type Commit, type File, type Group } from './store.svelte'
import { tidy } from './tidy.svelte'

/** What a small window is open to ask. */
export type Ask =
  | { kind: 'branch' | 'tag' | 'copy'; commit: Commit }
  | { kind: 'rename'; branch: string }
  | { kind: 'delete'; branch: string; info: BranchInfo }

const when = (on: boolean, ...items: MenuItem[]) => (on ? items : [])
const tagsOf = (c: Commit) => (c.refs ?? []).filter((r) => r.startsWith('tag: ')).map((r) => r.slice(5))
const copy = (text: string, said: string) => void Clipboard.SetText(text).then(() => store.toast(said), (e) => store.fail(e))

/** Things to do with a commit or a branch, mostly from right-click menus. */
class Work {
  asking = $state.raw<Ask | null>(null)
  busy = $state(false)

  /** Runs what a window asked for, and closes the window if it worked. */
  async #finish<T>(run: () => PromiseLike<T | null>): Promise<T | null> {
    if (this.busy) return null
    this.busy = true
    const done = await run()
    this.busy = false
    if (done !== null) this.asking = null
    return done
  }

  /** Commits that the current branch has, out of those that are loaded. */
  here = $derived.by(() => {
    const byHash = new Map(store.commits.map((c) => [c.hash, c]))
    const found = new Set<string>()
    const next = [store.status?.head ?? '']
    while (next.length) {
      const c = byHash.get(next.pop()!)
      if (!c || found.has(c.hash)) continue
      found.add(c.hash)
      next.push(...(c.parents ?? []))
    }
    return found
  })

  commitMenu(c: Commit, page: string): MenuItem[] {
    const branch = store.status?.branch
    const idle = !!branch && !store.status?.operation && !store.joining
    const here = this.here.has(c.hash)
    const others = store.branches.some((b) => !b.remote && !b.current)
    const plain = c.parents?.length === 1
    // The first commit, a merge or one that is pushed stays.
    const last = idle && plain && c.hash === store.status?.head && (!store.status.upstream || store.status.ahead > 0)
    return [
      ...when(last, { icon: 'undo', label: 'Undo this commit', run: () => void store.undoCommit(store.repo!, c.hash, c.subject, c.body) }),
      here ? { icon: 'undo', label: 'Revert this commit', disabled: !idle, run: () => void this.revert(c) }
        : { icon: 'copy', label: `Copy to ${branch || 'this branch'}`, disabled: !idle || !plain, run: () => void this.copyHere(c) },
      { icon: 'copy', label: 'Copy to another branch…', disabled: !others || !plain, run: () => (this.asking = { kind: 'copy', commit: c }) },
      { icon: 'branch', label: 'New branch from here…', disabled: !!store.status?.operation, run: () => (this.asking = { kind: 'branch', commit: c }) },
      { icon: 'search', label: 'Find what broke it since…', disabled: !hunt.canStart || c.hash === store.status?.head || (!here && store.commits.some((o) => o.hash === c.hash)), run: () => hunt.ask(c) },
      { icon: 'grip', label: 'Reword, combine or move…', disabled: !here || !idle, run: () => void this.tidyUp(c) },
      { icon: 'tag', label: 'Add a tag…', run: () => (this.asking = { kind: 'tag', commit: c }) },
      ...tagsOf(c).flatMap((t): MenuItem[] => [
        { icon: 'push', label: `Push tag ${t}`, disabled: !store.status?.hasRemote, run: () => void this.pushTag(t) },
        { icon: 'close', label: `Delete tag ${t}`, run: () => void this.deleteTag(t) },
      ]),
      { icon: 'copy', label: 'Copy commit ID', apart: true, run: () => copy(c.hash, 'Copied the commit ID') },
      { icon: 'external', label: 'View on GitHub', disabled: !page, run: () => store.browse(`${page}/commit/${c.hash}`) },
    ]
  }

  fileMenu(f: File & { group: Group }): MenuItem[] {
    const { path, group, kind } = f
    const inside = path.endsWith('/') // a repository inside this one
    const name = path.slice(path.lastIndexOf('/', path.length - 2) + 1)
    const dot = name.lastIndexOf('.')
    const folder = path.slice(0, path.length - name.length)
    const there = kind !== 'deleted'
    const ignore = kind !== 'deleted' && group !== 'conflicted' && name !== '.gitignore'
    const fresh = kind === 'untracked' || kind === 'added'
    const loose = ignore && kind === 'untracked'
    return [
      group === 'staged' ? { icon: 'close', label: 'Unstage', run: () => void store.setStaged([f], false) }
        : { icon: 'check', label: group === 'conflicted' ? 'Mark as resolved' : 'Stage', run: () => void store.setStaged([f], true) },
      ...when(group === 'unstaged' && !inside, { icon: 'undo', label: 'Discard changes', run: () => void store.discard([f]) }),
      ...when(ignore, { icon: 'hide', label: fresh ? `Ignore ${name}` : 'Stop tracking and ignore', apart: true, run: () => void store.ignore([path]) }),
      ...when(loose && dot > 0 && !inside, { icon: 'hide', label: `Ignore all ${name.slice(dot)} files`, run: () => void store.ignore([path], 'kind') }),
      ...when(loose && !!folder, { icon: 'hide', label: `Ignore the folder ${folder}`, run: () => void store.ignore([path], 'folder') }),
      ...this.placeMenu(path, there, true),
    ]
  }

  /** Ways to get to a file outside Slipstream. */
  placeMenu(path: string, there = true, apart = false): MenuItem[] {
    return [
      { icon: 'edit', label: `Open in ${store.editor || 'a code editor'}`, apart, disabled: !store.editor || !there, run: () => store.openIn(false, path) },
      { icon: 'folder', label: `Show in ${folderName}`, disabled: !there, run: () => void api.ShowFile(store.repo!.path, path).catch((e) => store.fail(e)) },
      { icon: 'copy', label: 'Copy path', run: () => copy(path, 'Copied the path') },
    ]
  }

  branchMenu(b: Branch): MenuItem[] {
    const busy = !!store.status?.operation
    return [
      { icon: 'branch', label: 'Switch to it', disabled: b.current || busy, run: () => void store.switchBranch(b) },
      { icon: 'copy', label: 'Copy its name', run: () => copy(b.name, 'Copied the name') },
      ...when(!b.remote,
        { icon: 'edit', label: 'Rename…', disabled: busy, run: () => (this.asking = { kind: 'rename', branch: b.name }) },
        { icon: 'close', label: 'Delete…', apart: true, disabled: b.current || busy, run: () => void this.askDelete(b.name) }),
    ]
  }

  /** Opens a commit in Tidy, which only has those that aren't pushed yet. */
  async tidyUp(c: Commit) {
    await tidy.load()
    const group = tidy.groups.find((g) => g.commits.some((o) => o.hash === c.hash))
    if (!group) return store.toast('That commit is already pushed, so it can’t be changed. You can revert it instead.', { label: 'Revert', run: () => void this.revert(c) })
    tidy.picked = group.id
    store.tab = 'tidy'
  }

  revert(c: Commit) {
    return store.joinWith(`Reverted “${c.subject}”`, (repo) => api.Revert(repo.path, c.hash), 'Those changes are already gone')
  }

  copyHere(c: Commit) {
    return store.joinWith(`Copied “${c.subject}”`, (repo) => api.Pick(repo.path, c.hash), 'This branch already has those changes')
  }

  async copyTo(c: Commit, branch: string) {
    const done = await this.#finish(() => store.change((repo) => api.CopyTo(repo.path, c.hash, branch)))
    if (!done) return
    if (done.value) await store.undoable(`Copied “${c.subject}” to ${branch}`, 'copy')
    else store.toast(`${branch} already has those changes`)
  }

  async newBranch(name: string, c: Commit) {
    await this.#finish(async () => (await store.branchFrom(name, c.hash)) || null)
  }

  async tag(name: string, c: Commit) {
    if (!(await this.#finish(() => store.change((repo) => api.Tag(repo.path, name, c.hash))))) return
    await store.reloadHistory()
    store.toast(`Added the tag ${name}`, store.status?.hasRemote ? { label: 'Push it', run: () => void this.pushTag(name) } : undefined)
  }

  async pushTag(name: string) {
    if (await store.change((repo) => api.PushTag(repo.path, name))) store.toast(`Pushed the tag ${name}`)
  }

  async deleteTag(name: string) {
    const from = store.repo
    const done = await store.change((repo) => api.DeleteTag(repo.path, name))
    if (!done) return
    await store.reloadHistory()
    store.toast(`Deleted the tag ${name} from this computer`, {
      label: 'Undo',
      run: async () => {
        if (from !== store.repo) return
        await store.change((repo) => api.RestoreTag(repo.path, name, done.value))
        await store.reloadHistory()
      },
    })
  }

  async rename(from: string, to: string) {
    const done = await this.#finish(() => store.change((repo) => api.RenameBranch(repo.path, from, to)))
    if (!done) return
    await store.reloadHistory()
    store.toast(done.value ? `Renamed to ${to}. ${done.value} keeps its name until you publish this one.` : `Renamed to ${to}`)
  }

  async askDelete(branch: string) {
    const repo = store.repo
    if (!repo) return
    try {
      const info = await api.BranchInfo(repo.path, branch)
      if (info && repo === store.repo) this.asking = { kind: 'delete', branch, info }
    } catch (e) {
      store.fail(e)
    }
  }

  async delete(branch: string, remote: boolean) {
    const done = await this.#finish(() => store.change(async (repo) => {
      // The remote first: if it refuses, nothing has been lost here.
      if (remote) await api.DeleteUpstream(repo.path, branch)
      await api.DeleteBranch(repo.path, branch)
    }))
    if (done) await store.undoable(remote ? `Deleted ${branch}, here and on the remote` : `Deleted ${branch}`, 'branch')
  }
}

export const work = new Work()
