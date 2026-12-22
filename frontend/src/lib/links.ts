import type { Slug } from '../../bindings/github.com/vxpzr/slipstream/internal/git'
import { builds } from './builds.svelte'
import { inbox } from './inbox.svelte'
import { store } from './store.svelte'

/** What opens a GitHub page inside Slipstream, or null if only a browser can show it. */
function inside(url: string): (() => void) | null {
  let path: string[]
  try {
    const u = new URL(url)
    if (u.origin !== 'https://github.com') return null
    path = u.pathname.split('/').filter(Boolean).map(decodeURIComponent)
  } catch {
    return null
  }
  const [owner, name, kind, id = '', more = '', job = ''] = path
  if (!kind || !store.account) return null
  const repo: Slug = { owner, name }
  const number = /^\d+$/.test(id) ? Number(id) : 0
  if (kind === 'pull' && number && (!more || more === 'files')) return () => inbox.follow(() => inbox.visit(repo, number, undefined, more === 'files' ? 'files' : 'conversation'))
  if (kind === 'issues' && number && !more) return () => inbox.follow(() => inbox.read({ repo, number }))
  if (kind === 'releases' && id === 'tag' && more) return () => inbox.follow(() => inbox.read({ repo, tag: path.slice(4).join('/') }))
  // These need the repository they belong to.
  const here = builds.slug
  if (here?.owner.toLowerCase() !== owner.toLowerCase() || here.name.toLowerCase() !== name.toLowerCase()) return null
  if (kind === 'commit' && /^[0-9a-f]{7,40}$/i.test(id) && !more) return () => void store.showCommit(id, undefined, url)
  if (kind === 'actions' && !id) return () => (store.view = 'builds')
  if (kind === 'actions' && id === 'runs' && /^\d+$/.test(more) && (!job || job === 'job')) return () => void builds.show(Number(more))
  return null
}

export const opensHere = (url: string) => !!inside(url)

/** Opens a link in Slipstream if it can, and in the browser if not or if asked to. */
export function follow(url: string, outside = false) {
  const open = outside ? null : inside(url)
  if (open) open()
  else store.browse(url)
}
