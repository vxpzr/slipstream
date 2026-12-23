import { Events } from '@wailsio/runtime'
import { ReleaseService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { ReleaseSource, Slug } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import type { Release, ReleaseFile } from '../../bindings/github.com/vxpzr/slipstream/internal/github'
import { builds } from './builds.svelte'
import { store } from './store.svelte'

export type { Release, ReleaseFile }

/** How far the files that are being added have got. */
type Sending = { release: number; name: string; percent: number; number: number; of: number }

/** What is being written. It is kept while the user looks at something else. */
export type Form = {
  id: number
  tag: string
  title: string
  notes: string
  early: boolean
  commit: string
  published: boolean
  /** What Slipstream suggested, so that it can suggest again until the user writes their own. */
  suggested: string
  source: ReleaseSource | null
}

const IDLE_MS = 120_000
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const nameOf = (slug: Slug) => `${slug.owner}/${slug.name}`.toLowerCase()

/** Releases of the open repository, on GitHub. */
class Releases {
  list = $state.raw<Release[] | null>(null)
  canWrite = $state(false)
  more = $state(false)
  error = $state('')
  picked = $state<number | null>(null)
  /** Unsaved forms, by repository. */
  forms = $state<Record<string, Form>>({})
  /** What is being done, such as "save", or nothing. */
  busy = $state('')
  sending = $state.raw<Sending | null>(null)
  asking = $state.raw<Release | null>(null)

  #slug: Slug | null = null
  #listId = 0
  #loadedAt = 0
  #upload: { cancel: () => unknown } | null = null

  constructor() {
    Events.On('release-file', (e: { data: Sending }) => { if (this.#upload) this.sending = e.data })
    setInterval(() => {
      if (store.view === 'releases' && document.visibilityState === 'visible' && navigator.onLine && Date.now() - this.#loadedAt > IDLE_MS) void this.refresh()
    }, 5_000)
    window.addEventListener('focus', () => { if (store.view === 'releases' && Date.now() - this.#loadedAt > 15_000) void this.refresh() })
  }

  release = $derived(this.list?.find((r) => r.id === this.picked) ?? this.list?.[0] ?? null)
  key = $derived(builds.slug ? nameOf(builds.slug) : '')
  form = $derived(this.forms[this.key] ?? null)
  /** The newest published version, which the next one follows. */
  last = $derived(this.list?.find((r) => r.latest)?.tag ?? this.list?.find((r) => !r.draft)?.tag ?? '')

  /** Called when the page opens, and when the repository's place on GitHub is known. */
  async start(slug: Slug | null) {
    if (!slug || !this.#slug || nameOf(slug) !== nameOf(this.#slug)) {
      this.#listId++
      this.list = null
      this.picked = null
      this.error = ''
      this.canWrite = false
    }
    this.#slug = slug
    await this.refresh()
  }

  async refresh() {
    const slug = this.#slug
    if (!slug || !store.account) return
    const id = ++this.#listId
    this.#loadedAt = Date.now()
    try {
      const found = await api.List(slug)
      if (id !== this.#listId || !found) return
      this.error = ''
      this.canWrite = found.canWrite
      this.more = found.more
      if (!same(found.releases, this.list)) this.list = found.releases ?? []
    } catch (e) {
      if (id === this.#listId) this.error = message(e)
    }
  }

  /** Runs one thing at a time, and says if it failed. */
  async #act<T>(name: string, run: (slug: Slug) => PromiseLike<T>): Promise<T | undefined> {
    const slug = this.#slug
    if (!slug || this.busy) return
    this.busy = name
    try {
      return await run(slug)
    } catch (e) {
      store.fail(e)
    } finally {
      this.busy = ''
    }
  }

  /** Starts a new release, or goes back to the one that is being written. */
  async write() {
    const { key } = this
    const repo = store.repo?.path
    if (!repo || this.form) return
    await this.#act('start', async () => {
      const start = await api.Start(repo, this.last)
      if (!start?.source || key !== this.key) return
      this.forms[key] = { id: 0, tag: start.tag, title: '', notes: start.notes, suggested: start.notes, early: false, commit: start.source.commit, published: false, source: start.source }
    })
  }

  edit(r: Release) {
    this.forms[this.key] = { id: r.id, tag: r.tag, title: r.title === r.tag ? '' : r.title, notes: r.notes, suggested: '', early: r.early, commit: r.commit, published: !r.draft, source: null }
  }

  discard() {
    delete this.forms[this.key]
  }

  /** Suggests the notes for another version, unless the user has written some. */
  async suggest() {
    const { form } = this
    const repo = store.repo?.path
    if (!repo || !form?.source || form.notes !== form.suggested || !form.tag.trim()) return
    const tag = form.tag.trim()
    const notes = await api.Notes(repo, tag, this.last).catch(() => null)
    if (notes !== null && this.form === form && form.tag.trim() === tag && form.notes === form.suggested) form.notes = form.suggested = notes
  }

  /** Another release that has this version already. */
  twin = $derived(this.form ? this.list?.find((r) => r.id !== this.form!.id && r.tag === this.form!.tag.trim()) ?? null : null)

  async save() {
    const { form, key } = this
    if (!form || !form.tag.trim() || this.twin) return
    const tag = form.tag.trim()
    const saved = await this.#act('save', (slug) => api.Save(slug, { id: form.id, tag, title: form.title.trim() || tag, notes: form.notes, early: form.early, commit: form.published ? '' : form.commit }))
    if (!saved) return
    delete this.forms[key]
    this.#put(saved)
    store.toast(form.id ? 'Saved' : `Saved ${tag} as a draft`)
    void this.refresh()
  }

  /** Shows a release at once, before GitHub's list has it. */
  #put(r: Release) {
    const list = this.list ?? []
    this.#listId++ // an answer that is on its way is out of date
    this.list = list.some((o) => o.id === r.id) ? list.map((o) => (o.id === r.id ? { ...r, latest: o.latest } : o)) : [r, ...list]
    this.picked = r.id
  }

  async addFiles(r: Release) {
    const sent = await this.#act('files', async (slug) => {
      const upload = api.AddFiles(slug, r.id)
      this.#upload = upload
      try {
        return await upload
      } finally {
        this.#upload = null
        this.sending = null
        await this.refresh()
      }
    })
    if (sent) store.toast(sent === 1 ? 'Added 1 file' : `Added ${sent} files`)
  }

  stopFiles() {
    void this.#upload?.cancel()
  }

  async removeFile(f: ReleaseFile) {
    await this.#act('remove', async (slug) => {
      await api.RemoveFile(slug, f.id)
      await this.refresh()
      store.toast(`Removed ${f.name}`)
    })
  }

  async deleteDraft(r: Release) {
    await this.#act('delete', async (slug) => {
      await api.DeleteDraft(slug, r.id)
      this.#listId++
      this.list = (this.list ?? []).filter((o) => o.id !== r.id)
      this.asking = null
      store.toast(`Deleted the draft of ${r.tag}`)
    })
  }

  async publish(r: Release) {
    await this.#act('publish', async (slug) => {
      try {
        await api.Publish(slug, r)
      } catch (e) {
        this.asking = null
        await this.refresh()
        throw e
      }
      this.asking = null
      store.toast(`Published ${r.tag}`, { label: 'See it', run: () => store.browse(`https://github.com/${slug.owner}/${slug.name}/releases/tag/${encodeURIComponent(r.tag)}`) })
      await this.refresh()
      void builds.refresh() // the new tag may have started some
    })
  }
}

export const releases = new Releases()
