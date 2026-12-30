import { describe, expect, it } from 'vitest'
import { isBrandColor, isSendableColor } from '../brandColor'

describe('brand colour', () => {
  it('takes #rrggbb only', () => {
    expect(isBrandColor('#1f2937')).toBe(true)
    expect(isBrandColor('#FFD60A')).toBe(true)
    for (const bad of ['', '#fff', 'red', '#1f2937;x', ' #1f2937', '#gggggg']) expect(isBrandColor(bad)).toBe(false)
  })

  it('may be sent empty, for the built-in colour', () => {
    expect(isSendableColor('')).toBe(true)
    expect(isSendableColor('#00a86b')).toBe(true)
    expect(isSendableColor('#00a8')).toBe(false)
  })
})
