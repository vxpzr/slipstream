import type { Painted, Reply, Request } from './highlight.worker'

export type { Painted }
export type Colours = (Painted | null)[] | null
type Line = { k: string; t: string }

let worker: Worker | null = null
let broken = false
let count = 0
const waiting = new Map<number, (lines: Colours) => void>()
/** Results are kept for as long as the lines they belong to. */
const done = new WeakMap<Line[], { path: string; result: Promise<Colours> }>()

function start(): Worker | null {
  if (worker || broken) return worker
  worker = new Worker(new URL('./highlight.worker.ts', import.meta.url), { type: 'module' })
  worker.onmessage = (e: MessageEvent<Reply>) => {
    waiting.get(e.data.id)?.(e.data.lines)
    waiting.delete(e.data.id)
  }
  // Without it, code is simply shown in one colour.
  worker.onerror = (e) => {
    console.warn('Code will not be coloured', e.message)
    broken = true
    worker = null
    for (const answer of waiting.values()) answer(null)
    waiting.clear()
  }
  return worker
}

/** Gets the languages loaded, so that the first file opened is coloured at once. */
export const warmUp = () => void start()

/** Colours the lines of a diff. Lines come back in the same order, or null where they stay plain. */
export function highlight(path: string, lines: Line[]): Promise<Colours> {
  const known = done.get(lines)
  if (known?.path === path) return known.result
  const to = start()
  if (!to || !lines.length) return Promise.resolve(null)
  const result = new Promise<Colours>((answer) => {
    const id = ++count
    waiting.set(id, answer)
    to.postMessage({ id, path, lines: lines.map(({ k, t }) => ({ k, t })) } satisfies Request)
  })
  done.set(lines, { path, result })
  return result
}
