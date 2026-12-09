import { useEffect, useRef } from 'react'
import { useLocation } from 'react-router-dom'
import type { NavItem } from '../types'
import type { IsModuleOn } from '../modules/modules'
import { pageAllowed } from '../modules/modules'
import { isScanPage, SETTLE_MS, shortcutTarget } from './pageShortcuts'

const MODIFIERS = new Set(['Shift', 'Control', 'Alt', 'Meta', 'CapsLock'])

function isEditable(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable || target.getAttribute('contenteditable') === 'true') return true
  return ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
}

// Listens for Shift + letter anywhere in the app, except while typing in a
// field, on scan pages, when turned off, or for pages of modules that are
// off. Waits SETTLE_MS for a following key, which means a scanner typed.
export function usePageShortcuts({ enabled, isOn, onGo }: {
  enabled: boolean
  isOn: IsModuleOn
  onGo: (nav: NavItem) => void
}): void {
  const { pathname } = useLocation()
  const latest = useRef({ enabled, isOn, onGo, pathname })
  latest.current = { enabled, isOn, onGo, pathname }

  useEffect(() => {
    let pending: ReturnType<typeof setTimeout> | null = null
    let lastKeyAt = -Infinity
    const cancel = () => {
      if (pending !== null) clearTimeout(pending)
      pending = null
    }
    const handler = (e: KeyboardEvent) => {
      if (MODIFIERS.has(e.key)) return
      // Keys in quick succession are a scanner typing: cancel a shortcut
      // still waiting and ignore this one.
      const now = e.timeStamp || performance.now()
      const burst = now - lastKeyAt < SETTLE_MS
      lastKeyAt = now
      cancel()
      const { enabled, isOn, onGo, pathname } = latest.current
      if (burst || !enabled || isEditable(e.target) || isScanPage(pathname)) return
      const target = shortcutTarget(e)
      if (target === null || !pageAllowed(target, isOn)) return
      e.preventDefault()
      pending = setTimeout(() => {
        pending = null
        onGo(target)
      }, SETTLE_MS)
    }
    window.addEventListener('keydown', handler)
    return () => {
      cancel()
      window.removeEventListener('keydown', handler)
    }
  }, [])
}
