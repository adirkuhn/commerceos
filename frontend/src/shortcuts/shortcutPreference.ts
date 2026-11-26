// Shortcuts on or off for this browser (WCAG 2.1.4: single-key shortcuts
// can be turned off). On unless turned off.
export const SHORTCUTS_STORAGE_KEY = 'commerceos.shortcuts'

type Storage = Pick<globalThis.Storage, 'getItem' | 'setItem'>

function storage(): Storage | null {
  try {
    return window.localStorage
  } catch {
    return null
  }
}

export function loadShortcutsOn(s: Storage | null = storage()): boolean {
  try {
    return s?.getItem(SHORTCUTS_STORAGE_KEY) !== 'off'
  } catch {
    return true
  }
}

export function saveShortcutsOn(on: boolean, s: Storage | null = storage()): void {
  try {
    s?.setItem(SHORTCUTS_STORAGE_KEY, on ? 'on' : 'off')
  } catch {
    // Private mode or blocked storage: the choice lasts this visit only.
  }
}

// One shared value for the app, so the account menu's switch and the
// listener agree without a reload.
let current: boolean | null = null
const listeners = new Set<() => void>()

export function shortcutsOn(): boolean {
  if (current === null) current = loadShortcutsOn()
  return current
}

export function setShortcutsOn(on: boolean): void {
  current = on
  saveShortcutsOn(on)
  listeners.forEach(l => l())
}

export function subscribeShortcuts(listener: () => void): () => void {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}
