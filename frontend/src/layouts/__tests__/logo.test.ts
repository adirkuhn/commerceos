import { describe, expect, it } from 'vitest'
import { MAX_LOGO_BYTES, logoSrc, readLogo } from '../logo'

const file = (bytes: number[] | Uint8Array, type: string) => new File([new Uint8Array(bytes)], 'logo', { type })

describe('readLogo', () => {
  it('reads a PNG as base64', async () => {
    const { logo, problem } = await readLogo(file([0x89, 0x50, 0x4e, 0x47], 'image/png'))
    expect(problem).toBeNull()
    expect(logo).toEqual({ content_type: 'image/png', data: 'iVBORw==' })
    expect(logoSrc(logo!)).toBe('data:image/png;base64,iVBORw==')
  })

  it('refuses another kind of file, or one too large', async () => {
    expect((await readLogo(file([1], 'image/gif'))).problem).toBe('type')
    expect((await readLogo(file(new Uint8Array(MAX_LOGO_BYTES + 1), 'image/jpeg'))).problem).toBe('size')
  })
})
