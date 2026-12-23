import { builds } from './builds.svelte'
import { hunt } from './hunt.svelte'
import { inbox } from './inbox.svelte'
import { pulls } from './pulls.svelte'
import { releases } from './releases.svelte'
import { search } from './search.svelte'
import { settings } from './settings.svelte'
import { store, type View } from './store.svelte'
import { isMac } from './WindowControls.svelte'

export type Command = { id: string; group: string; label: string; standard: string; when?: () => boolean; run: () => void }

const show = (view: View) => () => void (store.view = view)
const onChanges = () => store.view === 'changes'
const hasRemote = () => !!store.status?.hasRemote

/** Every shortcut in the app. "Mod" is Ctrl, or Command on a Mac. */
export const commands: Command[] = [
  { id: 'palette', group: 'General', label: 'Search commands', standard: 'Mod+K', run: () => store.togglePalette() },
  { id: 'open', group: 'General', label: 'Open a repository', standard: 'Mod+O', run: () => void store.pickRepo() },
  { id: 'clone', group: 'General', label: 'Clone a repository', standard: 'Mod+Shift+O', run: () => (store.cloning = { open: true, busy: false }) },
  { id: 'new', group: 'General', label: 'New repository', standard: 'Mod+N', run: () => (store.creating = { folder: '' }) },
  { id: 'refresh', group: 'General', label: 'Refresh', standard: 'F5', run: () => { void store.refresh(); if (store.view === 'pulls') void pulls.refresh(true); if (store.view === 'inbox') void inbox.refresh(true); if (store.view === 'releases') void releases.refresh(); void builds.refresh() } },
  { id: 'editor', group: 'General', label: 'Open in your code editor', standard: 'Mod+E', when: () => !!store.editor, run: () => store.openIn(false) },
  { id: 'terminal', group: 'General', label: 'Open in a terminal', standard: 'Mod+T', run: () => store.openIn(true) },
  { id: 'settings', group: 'General', label: 'Settings', standard: 'Mod+Comma', run: show('settings') },
  { id: 'inbox', group: 'Go to', label: 'Inbox', standard: 'Mod+1', run: show('inbox') },
  { id: 'changes', group: 'Go to', label: 'Changes', standard: 'Mod+2', run: show('changes') },
  { id: 'history', group: 'Go to', label: 'History', standard: 'Mod+3', run: () => { store.view = 'history'; store.tab = 'commits' } },
  { id: 'search', group: 'Go to', label: 'Search history', standard: 'Mod+F', run: () => search.open() },
  { id: 'timeline', group: 'Go to', label: 'Timeline', standard: 'Mod+Shift+H', run: () => { store.view = 'history'; store.tab = 'timeline' } },
  { id: 'tidy', group: 'Go to', label: 'Tidy commits', standard: 'Mod+Shift+E', run: () => { store.view = 'history'; store.tab = 'tidy' } },
  { id: 'hunt', group: 'Go to', label: 'Find what broke it', standard: 'Mod+Shift+F', when: () => hunt.canStart, run: () => hunt.ask() },
  { id: 'pulls', group: 'Go to', label: 'Pull requests', standard: 'Mod+4', run: show('pulls') },
  { id: 'builds', group: 'Go to', label: 'Builds', standard: 'Mod+5', run: show('builds') },
  { id: 'releases', group: 'Go to', label: 'Releases', standard: 'Mod+6', run: show('releases') },
  { id: 'submit', group: 'Changes and comments', label: 'Commit, or send a comment', standard: 'Mod+Enter', when: onChanges, run: () => void store.commitStaged() },
  { id: 'stage-all', group: 'Changes and comments', label: 'Stage all files', standard: 'Mod+Shift+A', when: onChanges, run: () => void store.setStaged(store.status?.unstaged ?? [], true) },
  { id: 'unstage-all', group: 'Changes and comments', label: 'Unstage all files', standard: 'Mod+Shift+U', when: onChanges, run: () => void store.setStaged(store.status?.staged ?? [], false) },
  { id: 'stash', group: 'Changes and comments', label: 'Stash all changes', standard: 'Mod+Shift+S', when: () => store.files().length > 0, run: () => void store.saveStash() },
  { id: 'new-pull', group: 'Syncing', label: 'New pull request', standard: 'Mod+Shift+N', when: () => hasRemote() && !!store.account, run: () => (pulls.creating = true) },
  { id: 'join', group: 'Syncing', label: 'Merge or rebase', standard: 'Mod+Shift+M', when: () => store.canJoin, run: () => (store.combining = 'merge') },
  { id: 'fetch', group: 'Syncing', label: 'Fetch', standard: 'Mod+Shift+T', when: hasRemote, run: () => void store.runSync('fetch') },
  { id: 'pull', group: 'Syncing', label: 'Pull', standard: 'Mod+Shift+P', when: hasRemote, run: () => void store.runSync('pull') },
  { id: 'push', group: 'Syncing', label: 'Push', standard: 'Mod+P', when: hasRemote, run: () => void store.runSync('push') },
]

// Text fields need these.
const reserved = new Set(['Mod+A', 'Mod+C', 'Mod+V', 'Mod+X', 'Mod+Y', 'Mod+Z', 'Mod+Shift+Z', 'Alt+F4'])
const symbols: Record<string, string> = {
  Comma: ',', Period: '.', Slash: '/', Backslash: '\\', Semicolon: ';', Quote: "'", Minus: '-', Equal: '=', BracketLeft: '[', BracketRight: ']', Backquote: '`',
  ArrowUp: '↑', ArrowDown: '↓', ArrowLeft: '←', ArrowRight: '→',
}
const macSymbols: Record<string, string> = { Mod: '⌘', Ctrl: '⌃', Alt: '⌥', Shift: '⇧' }

/** Names the keys being pressed, or returns null while only modifiers are down. */
export function chord(e: KeyboardEvent): string | null {
  if (['Control', 'Shift', 'Alt', 'Meta', 'AltGraph', 'Dead', 'Process'].includes(e.key)) return null
  // AltGr types characters on many keyboards, so it is never a shortcut.
  if (e.getModifierState('AltGraph')) return null
  const letter = /^[a-z]$/i.test(e.key) ? e.key.toUpperCase() : e.code.replace(/^(Key|Digit)/, '')
  const parts = [
    (isMac ? e.metaKey : e.ctrlKey) && 'Mod',
    (isMac ? e.ctrlKey : e.metaKey) && (isMac ? 'Ctrl' : 'Meta'),
    e.altKey && 'Alt', e.shiftKey && 'Shift', letter,
  ]
  return parts.filter(Boolean).join('+')
}

class Keys {
  /** Set while Settings is listening for a new shortcut, so that pressing one does not run it. */
  recording = $state<string | null>(null)

  binding(id: string): string {
    return settings.values.keys?.[id] ?? commands.find((c) => c.id === id)!.standard
  }

  label(id: string): string {
    const parts = this.binding(id).split('+').filter(Boolean)
    if (isMac) return parts.map((p) => macSymbols[p] ?? symbols[p] ?? p).join('')
    return parts.map((p) => (p === 'Mod' ? 'Ctrl' : (symbols[p] ?? p))).join('+')
  }

  matches(e: KeyboardEvent, id: string): boolean {
    const pressed = chord(e)
    return pressed !== null && pressed === this.binding(id)
  }

  find(e: KeyboardEvent): Command | undefined {
    const pressed = chord(e)
    return pressed ? commands.find((c) => this.binding(c.id) === pressed) : undefined
  }

  changed(id: string): boolean {
    return settings.values.keys?.[id] !== undefined
  }

  /** Says why a shortcut cannot be used, or returns '' if it can. */
  problem(id: string, keys: string): string {
    const last = keys.split('+').at(-1)!
    if (!/^F\d+$/.test(last) && !/^(Mod|Ctrl|Alt)\+/.test(keys)) return `Add ${isMac ? 'Command' : 'Ctrl'} or Alt, so it can't get in the way of typing.`
    if (keys.startsWith('Meta+')) return 'Windows keeps shortcuts with that key for itself.'
    if (reserved.has(keys)) return 'That one is needed for editing text or closing the window.'
    const taken = commands.find((c) => c.id !== id && this.binding(c.id) === keys)
    return taken ? `That already belongs to “${taken.label}”.` : ''
  }

  set(id: string, keys: string) {
    settings.set({ keys: { ...settings.values.keys, [id]: keys } })
  }

  /** Puts one shortcut back, or all of them. Returns why it could not. */
  reset(id?: string): string {
    if (!id) {
      settings.set({ keys: {} })
      return ''
    }
    const standard = commands.find((c) => c.id === id)!.standard
    const problem = this.problem(id, standard)
    if (problem) return problem
    const { [id]: _, ...rest } = settings.values.keys ?? {}
    settings.set({ keys: rest })
    return ''
  }
}

export const keys = new Keys()
