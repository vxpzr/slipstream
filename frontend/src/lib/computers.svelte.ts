import { Events } from '@wailsio/runtime'
import { ComputerService as api } from '../../bindings/github.com/vxpzr/slipstream/internal/app'
import type { Code, Found, Peer } from '../../bindings/github.com/vxpzr/slipstream/internal/pair'
import { store } from './store.svelte'

export type { Code, Found, Peer }

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** The computers that this one is paired with. */
class Computers {
  list = $state.raw<Peer[] | null>(null)
  code = $state.raw<Code | null>(null)
  found = $state.raw<Found[]>([])
  busy = $state('')
  error = $state('')
  #loadId = 0

  constructor() {
    Events.On('computers', () => void this.load())
    Events.On('computer-paired', (e: { data: Peer }) => store.toast(`Paired with ${e.data.name}`))
  }

  async load() {
    const id = ++this.#loadId
    try {
      const state = await api.State()
      if (id !== this.#loadId) return
      this.list = state.computers ?? []
      this.code = state.code
    } catch (e) {
      store.fail(e)
    }
  }

  async #act<T>(what: string, run: () => PromiseLike<T>) {
    if (this.busy) return
    this.busy = what
    this.error = ''
    try {
      return await run()
    } catch (e) {
      this.error = message(e)
    } finally {
      this.busy = ''
      void this.load()
    }
  }

  show() {
    return this.#act('code', () => api.ShowCode())
  }

  hide() {
    if (this.code || this.busy === 'code') void api.HideCode()
    this.code = null
  }

  /** Looks once. Nothing is wrong with not finding any: they can be typed in. */
  async look() {
    this.found = (await api.Find().catch(() => null)) ?? []
  }

  async pair(address: string, code: string) {
    const peer = await this.#act('pair', () => api.Pair(address, code))
    if (peer) store.toast(`Paired with ${peer.name}`)
    return !!peer
  }

  unpair(p: Peer) {
    return this.#act('unpair', () => api.Unpair(p.id))
  }
}

export const computers = new Computers()
