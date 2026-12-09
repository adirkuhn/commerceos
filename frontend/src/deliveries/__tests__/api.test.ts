import { describe, it, expect, vi, beforeEach } from 'vitest'
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'

function mockFetch(data: unknown, status = 200, error: { code: string; message: string } | null = null) {
  const fetchMock = vi.fn().mockResolvedValue({ ok: status >= 200 && status < 300, status, json: () => Promise.resolve({ data, error }) })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

beforeEach(() => { vi.restoreAllMocks() })

describe('deliveries api', () => {
  it('reads the settings', async () => {
    const fetchMock = mockFetch({ own_delivery_methods: ['cb_frozen_delivery'], cold_chain_category_ids: [] })

    const got = await api.getDeliverySettings('tok')

    expect(got.own_delivery_methods).toEqual(['cb_frozen_delivery'])
    expect(fetchMock.mock.calls[0][0]).toMatch(/\/deliveries\/settings$/)
    expect(fetchMock.mock.calls[0][1].headers.Authorization).toBe('Bearer tok')
  })

  it('replaces the settings with PUT', async () => {
    const settings = { own_delivery_methods: ['own_van'], cold_chain_category_ids: ['c-1'] }
    const fetchMock = mockFetch(settings)

    await api.updateDeliverySettings('tok', settings)

    expect(fetchMock.mock.calls[0][1].method).toBe('PUT')
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual(settings)
  })

  it('reads one day', async () => {
    const fetchMock = mockFetch({ date: '2026-12-12', stops: [] })

    const day = await api.getDeliveryDay('tok', '2026-12-12')

    expect(day.date).toBe('2026-12-12')
    expect(fetchMock.mock.calls[0][0]).toMatch(/\/deliveries\/days\/2026-12-12$/)
  })

  it('throws the coded error', async () => {
    mockFetch(null, 403, { code: 'DELIVERY_SETTINGS_FORBIDDEN', message: 'no' })

    await expect(api.updateDeliverySettings('tok', { own_delivery_methods: [], cold_chain_category_ids: [] }))
      .rejects.toBeInstanceOf(CodedApiError)
  })
})
