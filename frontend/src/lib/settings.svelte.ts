import { SettingsService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Settings } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import { store } from './store.svelte'

export type { Settings }

const light = window.matchMedia('(prefers-color-scheme: light)')
const calm = window.matchMedia('(prefers-reduced-motion: reduce)')

class SettingsStore {
  // Used only if the saved settings cannot be read. settings.go holds the real defaults.
  values = $state.raw<Settings>({
    theme: 'system', motion: 'system', codeSize: 12, tabSize: 4, ligatures: true, reopenLast: true, autoUpdate: true, checkCommit: true, autoFetch: 0, allBranches: false, mergeMethod: 'repo', agents: 'off', keys: {},
  })
  #saving: Promise<unknown> = Promise.resolve()

  async load() {
    try {
      this.values = await api.Get()
    } catch (e) {
      store.fail(e)
    }
    this.#apply()
    light.addEventListener('change', () => this.#apply())
    calm.addEventListener('change', () => this.#apply())
  }

  set(change: Partial<Settings>) {
    const next = { ...this.values, ...change }
    this.values = next
    const recolour = 'theme' in change && document.documentElement.dataset.motion !== 'reduced'
    if (recolour && document.startViewTransition) document.startViewTransition(() => this.#apply())
    else this.#apply()
    // One at a time, so the last choice is the one that is kept.
    this.#saving = this.#saving.then(() => api.Save(next)).catch((e) => store.fail(e))
  }

  #apply() {
    const { theme, motion, codeSize, tabSize, ligatures } = this.values
    const root = document.documentElement
    root.dataset.theme = theme === 'light' || (theme !== 'dark' && light.matches) ? 'light' : 'dark'
    root.dataset.motion = motion === 'reduced' || calm.matches ? 'reduced' : 'full'
    root.style.setProperty('--code-size', `${codeSize}px`)
    root.style.setProperty('--code-line', `${this.lineHeight}px`)
    root.style.setProperty('--tab', String(tabSize))
    root.style.setProperty('--ligatures', ligatures ? 'normal' : 'none')
  }

  get lineHeight() {
    return Math.round((this.values.codeSize * 5) / 3)
  }
}

export const settings = new SettingsStore()
