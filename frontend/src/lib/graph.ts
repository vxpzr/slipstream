/** A line in one row. "in" runs from the top edge to the dot, "out" from the dot to the bottom edge, and "past" goes by. */
export type Line = { part: 'in' | 'out' | 'past'; from: number; to: number; color: number }
export type Spot = { lane: number; color: number; merge: boolean; head: boolean; width: number; lines: Line[] }

type Lane = { hash: string; color: number; hidden: boolean }

/**
 * Works out where each commit's dot goes, and the lines through its row, for commits
 * listed newest first. A lane is a column waiting for one commit to turn up. The first
 * column is kept for the current branch, so it stays put whatever the others do.
 */
export function layout(commits: { hash: string; parents: string[] | null }[], head: string): Spot[] {
  const lanes: (Lane | null)[] = []
  const seen = new Set<string>()
  let colors = 0
  const open = (hash: string, color = colors++) => {
    const free = lanes.indexOf(null)
    const at = free < 0 ? lanes.length : free
    lanes[at] = { hash, color, hidden: false }
    return at
  }
  if (commits.some((c) => c.hash === head)) lanes[open(head)]!.hidden = true

  return commits.map(({ hash, parents }) => {
    const lines: Line[] = []
    let lane = lanes.findIndex((l) => l?.hash === hash)
    const isNew = lane < 0
    if (isNew) lane = open(hash)
    const { color } = lanes[lane]!
    lanes.forEach((l, i) => {
      if (!l || l.hidden || (isNew && i === lane)) return
      if (l.hash === hash) lines.push({ part: 'in', from: i, to: lane, color: l.color })
      else lines.push({ part: 'past', from: i, to: i, color: l.color })
    })
    lanes.forEach((l, i) => { if (l?.hash === hash) lanes[i] = null })
    seen.add(hash)

    // A clock that was wrong can put a parent first. There is nothing left to wait for then.
    const wanted = [...new Set(parents ?? [])].filter((p) => !seen.has(p))
    wanted.forEach((parent, n) => {
      let to: number
      if (n === 0 && parent === parents![0]) {
        to = lane // a branch keeps its column and colour all the way down
        lanes[lane] = { hash: parent, color, hidden: false }
      } else {
        to = lanes.findIndex((l) => l?.hash === parent)
        if (to < 0) to = open(parent)
        lanes[to]!.hidden = false
      }
      lines.push({ part: 'out', from: lane, to, color: lanes[to]!.color })
    })
    while (lanes.length && !lanes.at(-1)) lanes.pop()
    const width = 1 + Math.max(lane, ...lines.map((l) => Math.max(l.from, l.to)))
    return { lane, color, merge: (parents?.length ?? 0) > 1, head: hash === head, width, lines }
  })
}
