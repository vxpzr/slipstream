// Colours code away from the page, so that a big file never holds up the window.
import hljs from 'highlight.js/lib/common'
import clojure from 'highlight.js/lib/languages/clojure'
import cmake from 'highlight.js/lib/languages/cmake'
import dart from 'highlight.js/lib/languages/dart'
import dockerfile from 'highlight.js/lib/languages/dockerfile'
import dos from 'highlight.js/lib/languages/dos'
import elixir from 'highlight.js/lib/languages/elixir'
import erlang from 'highlight.js/lib/languages/erlang'
import fsharp from 'highlight.js/lib/languages/fsharp'
import glsl from 'highlight.js/lib/languages/glsl'
import gradle from 'highlight.js/lib/languages/gradle'
import groovy from 'highlight.js/lib/languages/groovy'
import haskell from 'highlight.js/lib/languages/haskell'
import julia from 'highlight.js/lib/languages/julia'
import latex from 'highlight.js/lib/languages/latex'
import nginx from 'highlight.js/lib/languages/nginx'
import nix from 'highlight.js/lib/languages/nix'
import ocaml from 'highlight.js/lib/languages/ocaml'
import powershell from 'highlight.js/lib/languages/powershell'
import properties from 'highlight.js/lib/languages/properties'
import protobuf from 'highlight.js/lib/languages/protobuf'
import scala from 'highlight.js/lib/languages/scala'

/** Alternating colour and text. An empty colour means plain. */
export type Painted = string[]
export type Request = { id: number; path: string; lines: { k: string; t: string }[] }
export type Reply = { id: number; lines: (Painted | null)[] | null }

for (const [name, language] of Object.entries({
  clojure, cmake, dart, dockerfile, dos, elixir, erlang, fsharp, glsl, gradle, groovy, haskell, julia, latex, nginx, nix, ocaml, powershell, properties, protobuf, scala,
})) hljs.registerLanguage(name, language)

/** Names that the library does not already know as an alias. */
const byName: Record<string, string> = {
  dockerfile: 'dockerfile', containerfile: 'dockerfile', makefile: 'makefile', gnumakefile: 'makefile', 'cmakelists.txt': 'cmake', gemfile: 'ruby', rakefile: 'ruby',
  '.env': 'properties', '.bashrc': 'bash', '.zshrc': 'bash', '.profile': 'bash', '.editorconfig': 'ini', '.gitconfig': 'ini', '.npmrc': 'ini', 'nginx.conf': 'nginx',
}
const byEnding: Record<string, string> = {
  vue: 'page', svelte: 'page', astro: 'page', html: 'page', htm: 'page', xaml: 'xml', csproj: 'xml', fsproj: 'xml', vcxproj: 'xml', props: 'xml', targets: 'xml', resx: 'xml',
  mts: 'typescript', cts: 'typescript', pyi: 'python', pyw: 'python', h: 'cpp', ino: 'cpp', jsonl: 'json', webmanifest: 'json', psm1: 'powershell', psd1: 'powershell',
  m: 'objectivec', jl: 'julia', env: 'properties', fish: 'bash', bats: 'bash', frag: 'glsl', vert: 'glsl', hs: 'haskell', sbt: 'scala', cfg: 'ini', conf: 'ini', markdown: 'markdown', mdx: 'markdown', sty: 'latex', txt: '', log: '',
}
const slashStar = new Set(['c', 'cpp', 'csharp', 'css', 'dart', 'glsl', 'go', 'gradle', 'groovy', 'java', 'javascript', 'kotlin', 'less', 'objectivec', 'php', 'protobuf', 'rust', 'scala', 'scss', 'swift', 'typescript'])

function languageOf(path: string): string | null {
  const name = path.slice(path.lastIndexOf('/') + 1).toLowerCase()
  if (name.startsWith('dockerfile.')) return 'dockerfile'
  if (name.startsWith('.env.')) return 'properties'
  const ending = name.includes('.') ? name.slice(name.lastIndexOf('.') + 1) : ''
  const known = byName[name] ?? byEnding[ending]
  if (known !== undefined) return known || null
  const language = ending && hljs.getLanguage(ending)
  if (!language) return null
  // An alias such as "ts" gives the language, whose own name is what the sets above use.
  return hljs.listLanguages().find((n) => hljs.getLanguage(n) === language) ?? null
}

const colours: Record<string, string> = {
  keyword: 'k', 'selector-tag': 'k', name: 'k', 'template-tag': 'k',
  string: 's', regexp: 's', char: 's', link: 's', code: 's',
  comment: 'c', doctag: 'c', quote: 'c',
  number: 'n', literal: 'n', symbol: 'n', bullet: 'n',
  title: 'f', section: 'f',
  type: 't', built_in: 't', 'selector-class': 't', 'selector-id': 't',
  attr: 'v', attribute: 'v', property: 'v', variable: 'v', 'template-variable': 'v', 'selector-attr': 'v', 'selector-pseudo': 'v', meta: 'v',
  subst: '',
}
const entities: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', '#x27': "'" }

/** Turns the library's markup into lines, closing and reopening what spans several. */
function split(html: string): Painted[] {
  const out: Painted[] = [[]]
  const stack = ['']
  for (const [part, classes, entity] of html.matchAll(/<span class="([^"]*)">|<\/span>|\n|&(amp|lt|gt|quot|#x27);|[^<&\n]+/g)) {
    if (part === '\n') out.push([])
    else if (part === '</span>') stack.pop()
    else if (classes !== undefined) {
      const kind = classes.split(' ')[0].replace('hljs-', '')
      stack.push(classes.includes('class_') ? 't' : (colours[kind] ?? stack[stack.length - 1]))
    } else {
      const line = out[out.length - 1]
      const colour = stack[stack.length - 1]
      const text = entity ? entities[entity] : part
      if (line.length && line[line.length - 2] === colour) line[line.length - 1] += text
      else line.push(colour, text)
    }
  }
  return out
}

/** A diff starts anywhere, so work out whether that was inside a comment. */
function opening(language: string, lines: string[]): string {
  if (slashStar.has(language)) {
    if (/^\s*\*(\s|\/|$)/.test(lines.find((l) => l.trim()) ?? '')) return '/*'
    const end = lines.findIndex((l) => l.includes('*/'))
    if (end >= 0 && !/["'`]/.test(lines[end]) && !lines.slice(0, end + 1).some((l) => l.includes('/*'))) return '/*'
  }
  return ''
}

function paint(language: string, lines: string[]): Painted[] | null {
  if (language === 'page') return paintPage(lines)
  const start = opening(language, lines)
  const text = lines.join('\n')
  const out = split(hljs.highlight(start ? `${start}\n${text}` : text, { language, ignoreIllegals: true }).value)
  if (start) out.shift()
  return out.length === lines.length ? out : null
}

const inside: Record<string, string> = { script: 'typescript', style: 'css' }

/** Web pages and components hold three languages, so each part is read as its own. */
function paintPage(lines: string[]): Painted[] | null {
  const tag = /<(\/?)(script|style)\b/
  const first = lines.map((l) => tag.exec(l)).find((m) => m)
  // With no tags in sight, this may be a piece from the middle of any of them.
  let language = first ? (first[1] ? inside[first[2]] : 'xml') : (hljs.highlightAuto(lines.join('\n'), ['xml', 'typescript', 'css']).language ?? 'xml')
  const out: Painted[] = []
  let part: string[] = []
  const flush = () => {
    if (!part.length) return true
    const painted = paint(language, part)
    part = []
    if (painted) out.push(...painted)
    return !!painted
  }
  for (const line of lines) {
    const last = [...line.matchAll(/<(\/?)(script|style)\b/g)].pop()
    if (last?.[1] && language !== 'xml') {
      if (!flush()) return null
      language = 'xml'
    }
    part.push(line)
    if (last && !last[1] && !line.trimEnd().endsWith('/>') && language === 'xml') {
      if (!flush()) return null
      language = inside[last[2]]
    }
  }
  return flush() ? out : null
}

// Beyond this the rest stays plain, which nobody will scroll far enough to mind.
const MAX_LINES = 15_000
const MAX_CHARS = 700_000

function colour(path: string, lines: Request['lines']): Reply['lines'] {
  const language = languageOf(path)
  if (!language) return null
  const out: (Painted | null)[] = Array(lines.length).fill(null)
  let end = 0
  for (let chars = 0; end < lines.length && end < MAX_LINES && chars < MAX_CHARS; end++) chars += lines[end].t.length
  for (let from = 0; from < end;) {
    let to = from
    while (to < end && lines[to].k !== '@') to++
    // Each side is read on its own, because together they are not valid code.
    for (const side of ['+', '-']) {
      const at: number[] = []
      for (let i = from; i < to; i++) if (lines[i].k === ' ' || lines[i].k === side) at.push(i)
      if (!at.some((i) => lines[i].k === side) && side === '-') continue
      const painted = at.length ? paint(language, at.map((i) => lines[i].t)) : null
      painted?.forEach((line, n) => {
        const i = at[n]
        if (side === '-' && lines[i].k === ' ') return
        // Never show anything other than what is in the file.
        if (line.filter((_, j) => j % 2).join('') === lines[i].t) out[i] = line
      })
    }
    from = to + 1
  }
  return out
}

self.onmessage = (e: MessageEvent<Request>) => {
  const { id, path, lines } = e.data
  let result: Reply['lines'] = null
  try {
    result = colour(path, lines)
  } catch (error) {
    console.warn('Could not colour', path, error)
  }
  postMessage({ id, lines: result } satisfies Reply)
}
