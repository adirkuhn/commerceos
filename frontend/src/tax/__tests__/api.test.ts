import { describe, it, expect, vi, beforeEach } from 'vitest'
import * as api from '../api'
import type { ExternalTaxClassLink, APIResponse } from '../types'

const TOKEN = 'test-token'

function mockFetch<T>(data: T, status = 200) {
  const body: APIResponse<T> = { data, error: null }
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  }))
}

function mockFetchError(code: string, message: string, status = 422) {
  const body: APIResponse<null> = { data: null, error: { code, message } }
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
    ok: false,
    status,
    json: () => Promise.resolve(body),
  }))
}

const sampleLink: ExternalTaxClassLink = {
  id: 'link-1', provider: 'woocommerce', external_slug: 'reduced-rate', vat_code_id: 'class-1',
  created_at: '2026-07-26T00:00:00Z', updated_at: '2026-07-26T00:00:00Z',
}

beforeEach(() => { vi.restoreAllMocks() })

describe('listExternalTaxClassLinks', () => {
  it('returns the links', async () => {
    mockFetch([sampleLink])
    const result = await api.listExternalTaxClassLinks(TOKEN)
    expect(result).toEqual([sampleLink])
    const [url] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit]
    expect(url).toBe('https://api.commerceos.dev.localhost/api/v1/tax/external-links')
  })
})

describe('upsertExternalTaxClassLink', () => {
  it('sends a PUT to the external-links endpoint', async () => {
    mockFetch(sampleLink)
    const result = await api.upsertExternalTaxClassLink(TOKEN, { provider: 'woocommerce', external_slug: 'reduced-rate', vat_code_id: 'class-1' })
    expect(result).toEqual(sampleLink)
    const [url, opts] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit]
    expect(url).toBe('https://api.commerceos.dev.localhost/api/v1/tax/external-links')
    expect(opts.method).toBe('PUT')
    expect(JSON.parse(opts.body as string)).toEqual({ provider: 'woocommerce', external_slug: 'reduced-rate', vat_code_id: 'class-1' })
  })

  it('throws when the tax class does not exist', async () => {
    mockFetchError('NOT_FOUND', 'tax class not found', 404)
    await expect(api.upsertExternalTaxClassLink(TOKEN, { provider: 'woocommerce', external_slug: 'x', vat_code_id: 'missing' })).rejects.toThrow('tax class not found')
  })
})

describe('deleteExternalTaxClassLink', () => {
  it('sends a DELETE to the link-specific endpoint', async () => {
    mockFetch(null)
    await api.deleteExternalTaxClassLink(TOKEN, 'link-1')
    const [url, opts] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit]
    expect(url).toBe('https://api.commerceos.dev.localhost/api/v1/tax/external-links/link-1')
    expect(opts.method).toBe('DELETE')
  })
})
