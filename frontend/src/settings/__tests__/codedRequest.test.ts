import { afterEach, describe, expect, it, vi } from 'vitest'
import { codedRequest } from '../codedRequest'

afterEach(() => vi.unstubAllGlobals())

describe('codedRequest', () => {
  it('reads nothing from 204 No Content', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })))

    await expect(codedRequest('DELETE', 'https://api.example.com/x', 'tok')).resolves.toBeNull()
  })

  it('keeps the error code of a refused request', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ data: null, error: { code: 'LAYOUT_DEFAULT_IN_USE', message: 'no' } }), { status: 409 })))

    await expect(codedRequest('DELETE', 'https://api.example.com/x', 'tok')).rejects.toMatchObject({ code: 'LAYOUT_DEFAULT_IN_USE' })
  })
})
