// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { listProductCollections, updateCollection } from '../api'
import type { CollectionInput, ProductCollection } from '../types'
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

// #243: a PUT sends every property: product_ids replaces a manual
// collection's products in the same call; null leaves them as they are.
describe('updateCollection', () => {
  const input = { name: 'Summer', slug: 'summer', type: 'manual', sort: 'manual' } as CollectionInput
  const sent = (fetchMock: ReturnType<typeof mockFetch>) => JSON.parse(fetchMock.mock.calls[0][1].body)

  it('sends the products with the settings', async () => {
    const fetchMock = mockFetch({ data: { id: 'c1' }, error: null })
    await updateCollection('tok', 'c1', input, ['p2', 'p1'])
    expect(fetchMock.mock.calls[0][0]).toBe(`${API}/collections/c1`)
    expect(fetchMock.mock.calls[0][1].method).toBe('PUT')
    expect(sent(fetchMock)).toEqual({ ...input, product_ids: ['p2', 'p1'] })
  })

  it('sends product_ids null without products', async () => {
    const fetchMock = mockFetch({ data: { id: 'c1' }, error: null })
    await updateCollection('tok', 'c1', { ...input, type: 'smart' })
    expect(sent(fetchMock)).toEqual({ ...input, type: 'smart', product_ids: null })
  })
})
