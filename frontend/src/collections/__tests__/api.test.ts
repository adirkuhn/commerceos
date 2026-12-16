// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { listProductCollections } from '../api'
import type { ProductCollection } from '../types'
import { CodedApiError } from '../../api/codedApiError'

const API = 'https://api.commerceos.dev.localhost/api/v1'

function mockFetch(body: unknown, status = 200) {
  const fetchMock = vi.fn().mockResolvedValue({ ok: status >= 200 && status < 300, status, json: () => Promise.resolve(body) })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

beforeEach(() => { vi.restoreAllMocks() })

describe('listProductCollections', () => {
  it("reads the product's collections", async () => {
    const list: ProductCollection[] = [{ id: 'c1', name: 'Summer', type: 'manual', published: true }]
    const fetchMock = mockFetch({ data: list, error: null })

    expect(await listProductCollections('tok', 'p 1')).toEqual(list)
    expect(fetchMock).toHaveBeenCalledWith(`${API}/pms/products/p%201/collections`, expect.objectContaining({
      method: 'GET', headers: expect.objectContaining({ Authorization: 'Bearer tok' }),
    }))
  })

  it('an empty answer is an empty list', async () => {
    mockFetch({ data: null, error: null })
    expect(await listProductCollections('tok', 'p1')).toEqual([])
  })

  it('throws the coded error', async () => {
    mockFetch({ data: null, error: { code: 'PRODUCT_NOT_FOUND', message: 'product not found' } }, 404)
    await expect(listProductCollections('tok', 'p1')).rejects.toBeInstanceOf(CodedApiError)
  })
})
