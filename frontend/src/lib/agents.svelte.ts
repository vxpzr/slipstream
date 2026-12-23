import { Events } from '@wailsio/runtime'
import { AgentService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { AgentAsk, AgentEvent } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import { builds } from './builds.svelte'
import { pulls } from './pulls.svelte'
import { store } from './store.svelte'

/** Something was changed. The step in the timeline undoes it. */
type AgentDone = { path: string; text: string; step: string; online: boolean }

/** What AI apps are doing, and what they are waiting to be allowed to do. */
class Agents {
  connected = $state(false)
  problem = $state('')
  asks = $state.raw<AgentAsk[]>([])
  activity = $state.raw<AgentEvent[]>([])
  #id = 0

  start() {
    const stops = [
      Events.On('agent', () => void this.load()),
      Events.On('agent-repos', () => void store.reloadRecents()),
      Events.On('agent-done', (e: { data: AgentDone }) => void this.#done(e.data)),
    ]
    void this.load()
    return () => stops.forEach((stop) => stop())
  }

  async load() {
    const id = ++this.#id
    try {
      const now = await api.State()
      if (id !== this.#id) return
      this.connected = now.connected
      this.problem = now.problem
      this.asks = now.asks ?? []
      this.activity = now.activity ?? []
    } catch (e) {
      console.error(e)
    }
  }

  answer(ask: AgentAsk, allow: boolean, always = false) {
    this.asks = this.asks.filter((a) => a.id !== ask.id)
    void api.Answer(ask.id, allow, always).catch((e) => store.fail(e))
  }

  /** Shows what was done, with a way to undo it if this repository is the one on screen. */
  async #done({ path, text, step, online }: AgentDone) {
    const repo = store.repo
    if (repo?.path !== path) {
      const name = store.recents.find((r) => r.path === path)?.name
      return store.toast(name ? `${text}, in ${name}` : text)
    }
    store.toast(text, step ? { label: 'Undo', run: () => { if (repo === store.repo) void store.goBack({ id: step }) } } : undefined)
    if (online) {
      pulls.expire()
      void pulls.refresh()
      void builds.refresh()
    }
    await Promise.all([store.refresh(), store.reloadHistory()])
  }
}

export const agents = new Agents()
