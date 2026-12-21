import { cubicOut } from 'svelte/easing'
import type { TransitionConfig } from 'svelte/transition'

// Mirrors --quick and --move in app.css.
export const QUICK = 110
export const MOVE = 200

const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
let rapid = false

/** While a key is held down, crossfades would lag behind the user, so skip them. */
export function setRapid(on: boolean) {
  rapid = on
}

export function ms(duration: number): number {
  return reduced.matches || rapid ? 0 : duration
}

export function appear(_: Element, { duration = QUICK } = {}): TransitionConfig {
  return { duration: ms(duration), css: (t) => `opacity:${t}` }
}

/** Slides a short way while fading. */
export function drift(_: Element, { x = 0, y = 0, duration = MOVE, delay = 0 } = {}): TransitionConfig {
  return {
    delay: ms(delay),
    duration: ms(duration),
    easing: cubicOut,
    css: (t, u) => `opacity:${t};transform:translate(${u * x}px,${u * y}px)`,
  }
}

/** Grows out of its transform-origin, so menus come from the thing that opened them. */
export function grow(_: Element, { duration = 150 } = {}): TransitionConfig {
  return {
    duration: ms(duration),
    easing: cubicOut,
    css: (t, u) => `opacity:${t};transform:scale(${1 - u * 0.05})`,
  }
}
