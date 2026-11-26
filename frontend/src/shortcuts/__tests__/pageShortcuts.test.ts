import { describe, expect, it } from 'vitest'
import { isScanPage, shortcutFor, shortcutTarget } from '../pageShortcuts'

const key = (k: string, mods: Partial<KeyboardEvent> = {}) =>
  ({ key: k, shiftKey: true, ctrlKey: false, metaKey: false, altKey: false, ...mods })

describe('shortcutTarget', () => {
  it('maps Shift + letter to its page', () => {
    expect(shortcutTarget(key('O'))).toBe('sales-orders')
    expect(shortcutTarget(key('Q'))).toBe('quotes')
    expect(shortcutTarget(key('W'))).toBe('inventory')
  })

  it('ignores letters without Shift, with other modifiers, unknown letters and named keys', () => {
    expect(shortcutTarget(key('o', { shiftKey: false }))).toBeNull()
    expect(shortcutTarget(key('O', { ctrlKey: true }))).toBeNull()
    expect(shortcutTarget(key('O', { metaKey: true }))).toBeNull()
    expect(shortcutTarget(key('O', { altKey: true }))).toBeNull()
    expect(shortcutTarget(key('Z'))).toBeNull()
    expect(shortcutTarget(key('Enter'))).toBeNull()
  })
})

describe('shortcutFor', () => {
  it('shows the keys next to a page', () => {
    expect(shortcutFor('sales-orders')).toBe('⇧O')
    expect(shortcutFor('settings')).toBeUndefined()
  })
})

describe('isScanPage', () => {
  it('is true on picking and packing', () => {
    expect(isScanPage('/packing')).toBe(true)
    expect(isScanPage('/picking/abc')).toBe(true)
    expect(isScanPage('/products')).toBe(false)
    expect(isScanPage('/packingslips')).toBe(false)
  })
})
