import { useSyncExternalStore } from 'react'

// Bumped when the shop's VAT codes change (e.g. one added from a line's
// picker), so whatever lists them loads them again.
let version = 0
const listeners = new Set<() => void>()

export function vatCodesChanged(): void {
  version += 1
  listeners.forEach(l => l())
}

export function useVatCodesVersion(): number {
  return useSyncExternalStore(
    l => { listeners.add(l); return () => { listeners.delete(l) } },
    () => version,
  )
}
