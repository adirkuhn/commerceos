import { useSyncExternalStore } from 'react'
import { setShortcutsOn, shortcutsOn, subscribeShortcuts } from './shortcutPreference'

// Whether page shortcuts are on in this browser, and the switch.
export function useShortcutsOn(): [boolean, (on: boolean) => void] {
  const on = useSyncExternalStore(subscribeShortcuts, shortcutsOn, shortcutsOn)
  return [on, setShortcutsOn]
}
