// Checks the branch graph on made-up histories: node test/graph.mjs
import assert from 'node:assert/strict'
import { layout } from '../src/lib/graph.ts'

const c = (hash, ...parents) => ({ hash, parents })

/** Every line has to carry on in the next row, and lead from each commit to its parents. */
function check(commits, head) {
  const spots = layout(commits, head)
  const row = new Map(commits.map((x, i) => [x.hash, i]))
  const edges = (spot, side) => spot.lines
    .filter((l) => l.part === 'past' || l.part === (side === 'top' ? 'in' : 'out'))
    .map((l) => (side === 'top' ? l.from : l.to))
  spots.forEach((spot, i) => {
    const top = edges(spot, 'top')
    assert.equal(new Set(top).size, top.length, 'two lines share a column')
    const above = i ? new Set(edges(spots[i - 1], 'bottom')) : new Set()
    assert.deepEqual([...top].sort(), [...above].sort(), `row ${i} does not join the one above`)
    assert.ok(!spot.lines.some((l) => l.part === 'past' && l.from === spot.lane), 'a line runs through a dot')
    assert.ok(spot.width > spot.lane)
    for (const parent of commits[i].parents) {
      const end = row.get(parent)
      if (end === undefined || end < i) continue
      const reaches = spot.lines.filter((l) => l.part === 'out').some(({ to }) => {
        for (let r = i + 1; r < end; r++) if (!spots[r].lines.some((l) => l.part === 'past' && l.from === to)) return false
        return spots[end].lines.some((l) => l.part === 'in' && l.from === to)
      })
      assert.ok(reaches, `${commits[i].hash} does not lead to ${parent}`)
    }
  })
  return spots
}

// A straight history is one column, in one colour.
assert.ok(check([c('c', 'b'), c('b', 'a'), c('a')], 'c').every((s) => s.lane === 0 && s.color === 0 && s.width === 1))

// A merge opens a second column, which joins again where the branch began.
const merged = check([c('m', 'b', 'x'), c('x', 'a'), c('b', 'a'), c('a')], 'm')
assert.deepEqual(merged.map((s) => s.lane), [0, 1, 0, 0])
assert.notEqual(merged[1].color, 0)

// The current branch keeps the first column, even below newer work elsewhere.
const other = check([c('y', 'x'), c('x', 'a'), c('h', 'a'), c('a')], 'h')
assert.deepEqual(other.map((s) => s.lane), [1, 1, 0, 0])
assert.ok(other[2].head && !other[0].lines.some((l) => l.from === 0 || l.to === 0))

// Work built on the current commit joins it.
assert.deepEqual(check([c('y', 'h'), c('h', 'a'), c('a')], 'h').map((s) => s.lane), [1, 0, 0])
assert.deepEqual(check([c('m', 'a', 'h'), c('h', 'a'), c('a')], 'h').map((s) => s.lane), [1, 0, 0])

// Separate histories, unloaded parents, three parents, one parent twice, and a wrong clock.
check([c('b'), c('a')], 'b')
check([c('b', 'unloaded'), c('a', 'other')], 'b')
check([c('o', 'a', 'b', 'c'), c('a', 'r'), c('b', 'r'), c('c', 'r'), c('r')], 'o')
check([c('m', 'a', 'a'), c('a')], 'm')
check([c('a', 'r'), c('r'), c('b', 'r')], 'a')
assert.deepEqual(layout([], ''), [])

// Many random ones.
let seed = 7
const random = (n) => (seed = (seed * 48271) % 2147483647) % n
for (let round = 0; round < 400; round++) {
  const size = 1 + random(40)
  const commits = Array.from({ length: size }, (_, i) => {
    const left = size - i - 1
    const count = left ? [0, 1, 1, 1, 1, 2, 2, 3][random(8)] : 0
    return c(String(i), ...new Set(Array.from({ length: count }, () => String(i + 1 + random(Math.min(left, 8))))))
  })
  check(commits, String(random(size + 1)))
}
console.log('The branch graph works.')
