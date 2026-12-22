import type { IconName } from './Icon.svelte'
import { isMac } from './WindowControls.svelte'

export const folderName = isMac ? 'Finder' : 'File Explorer'

export type MenuItem = { icon: IconName; label: string; run: () => void; disabled?: boolean; /** Sets it apart with a line. */ apart?: boolean }

/** Where a right-click menu goes: the pointer, or the button if it was opened by keyboard. */
export function place(e: MouseEvent): { x: number; y: number } {
  e.preventDefault()
  if (e.clientX || e.clientY) return { x: e.clientX, y: e.clientY }
  const box = (e.currentTarget as Element).getBoundingClientRect()
  return { x: box.left + 24, y: box.bottom }
}
