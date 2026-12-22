// Collects the licences of everything that ends up inside the app, as they ask for.
// Usage: node build/notices.mjs <file to write> [system, such as darwin]
import { execFileSync } from 'node:child_process'
import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'

const output = resolve(process.argv[2])
process.chdir(join(import.meta.dirname, '..'))

const licence = /^(licen[cs]e|copying|notice)/i
const texts = (dir) => readdirSync(dir, { withFileTypes: true }).filter((f) => f.isFile() && licence.test(f.name)).map((f) => readFileSync(join(dir, f.name), 'utf8').trim())
const go = (...args) => execFileSync('go', args, { encoding: 'utf8', env: { ...process.env, GOOS: process.argv[3] ?? 'windows', CGO_ENABLED: '0' } }).trim()

const found = new Map()
const missing = []
function add(name, dir) {
  if (found.has(name)) return
  const text = texts(dir)
  if (!text.length) missing.push(name)
  found.set(name, text.join('\n\n'))
}

add('The Go programming language', go('env', 'GOROOT'))
for (const line of go('list', '-deps', '-tags', 'production', '-f', '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}', '.').split(/\r?\n/)) {
  const [name, dir] = line.split('\t')
  if (dir) add(name, dir)
}

const modules = 'frontend/node_modules'
const read = (dir) => JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'))
const seen = new Set()
function npm(name) {
  const dir = join(modules, name)
  if (seen.has(name) || !existsSync(dir)) return
  seen.add(name)
  const info = read(dir)
  if (!name.startsWith('@types/')) add(`${name} ${info.version}`, dir)
  for (const next of Object.keys(info.dependencies ?? {})) npm(next)
}
for (const name of [...Object.keys(read('frontend').dependencies), 'svelte']) npm(name)

if (missing.length) {
  console.error('No licence text found for:', missing.join(', '))
}
const parts = [...found].filter(([, text]) => text).map(([name, text]) => `${'='.repeat(72)}\n${name}\n${'='.repeat(72)}\n\n${text}\n`)
writeFileSync(output, `Slipstream includes the following software.\n\n${parts.join('\n')}`.replace(/\r?\n/g, '\r\n'))
console.log(`Wrote the licences of ${parts.length} projects`)
