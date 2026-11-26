import { describe, expect, it } from 'vitest'
import { loadShortcutsOn, saveShortcutsOn } from '../shortcutPreference'

function memory() {
  const data = new Map<string, string>()
  return { getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => { data.set(k, v) } }
}

describe('shortcut preference', () => {
  it('is on until turned off, and remembers', () => {
    const s = memory()
    expect(loadShortcutsOn(s)).toBe(true)
    saveShortcutsOn(false, s)
    expect(loadShortcutsOn(s)).toBe(false)
    saveShortcutsOn(true, s)
    expect(loadShortcutsOn(s)).toBe(true)
  })

  it('stays on when storage fails', () => {
    const broken = { getItem: () => { throw new Error('blocked') }, setItem: () => { throw new Error('blocked') } }
    expect(loadShortcutsOn(broken)).toBe(true)
    expect(() => saveShortcutsOn(false, broken)).not.toThrow()
  })
})
