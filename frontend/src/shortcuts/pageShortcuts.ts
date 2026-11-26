import type { NavItem } from '../types'

// Shift + a letter jumps to a page from anywhere outside a field. Kept to
// the pages used all day; a page of a module that is off has no shortcut.
export const PAGE_SHORTCUTS: Readonly<Record<string, NavItem>> = {
  d: 'dashboard',
  o: 'sales-orders',
  q: 'quotes',
  c: 'customers',
  s: 'suppliers',
  p: 'products',
  w: 'inventory',
}

// The keys as shown next to a page: "⇧O".
export function shortcutFor(nav: NavItem): string | undefined {
  const letter = Object.keys(PAGE_SHORTCUTS).find(k => PAGE_SHORTCUTS[k] === nav)
  return letter ? `⇧${letter.toUpperCase()}` : undefined
}

// The page a key press asks for, or null: Shift with a letter and no other
// modifier.
export function shortcutTarget(e: Pick<KeyboardEvent, 'key' | 'shiftKey' | 'ctrlKey' | 'metaKey' | 'altKey'>): NavItem | null {
  if (!e.shiftKey || e.ctrlKey || e.metaKey || e.altKey) return null
  if (e.key.length !== 1) return null
  return PAGE_SHORTCUTS[e.key.toLowerCase()] ?? null
}

// A barcode scanner types like a keyboard, a key every few milliseconds.
// A shortcut only fires when no other key follows within this time, so a
// scanned capital letter never jumps away. People do not notice the wait.
export const SETTLE_MS = 60

// Pages where people scan; shortcuts are off there.
const SCAN_PATHS = ['/picking', '/packing']

export function isScanPage(pathname: string): boolean {
  return SCAN_PATHS.some(p => pathname === p || pathname.startsWith(`${p}/`))
}
