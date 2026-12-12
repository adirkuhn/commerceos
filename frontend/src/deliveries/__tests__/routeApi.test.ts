import { describe, it, expect, vi, beforeEach } from 'vitest'
import * as api from '../routeApi'
import { CodedApiError } from '../../api/codedApiError'

function mockFetch(data: unknown, status = 200, error: { code: string; message: string } | null = null) {
  const fetchMock = vi.fn().mockResolvedValue({ ok: status >= 200 && status < 300, status, json: () => Promise.resolve({ data, error }) })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const call = (m: ReturnType<typeof vi.fn>) => ({ url: m.mock.calls[0][0] as string, init: m.mock.calls[0][1] as RequestInit })

beforeEach(() => { vi.restoreAllMocks() })

describe('route api', () => {
  it('reads the routing status with the token', async () => {
    const m = mockFetch({ connected: true, start: 'Kerkstraat 2' })
    await expect(api.getDeliveryRouting('tok')).resolves.toEqual({ connected: true, start: 'Kerkstraat 2' })
    expect(call(m).url).toMatch(/\/deliveries\/routing$/)
    expect((call(m).init.headers as Record<string, string>).Authorization).toBe('Bearer tok')
  })

  it('saves and removes the key, reading no body on 204', async () => {
    const m = vi.fn().mockResolvedValue({ ok: true, status: 204, json: () => Promise.reject(new Error('no body')) })
    vi.stubGlobal('fetch', m)
    await api.setDeliveryRoutingKey('tok', 'k-1')
    expect(call(m).init.method).toBe('PUT')
    expect(JSON.parse(call(m).init.body as string)).toEqual({ api_key: 'k-1' })
    await api.removeDeliveryRoutingKey('tok')
    expect(m.mock.calls[1][1].method).toBe('DELETE')
  })

  it('plans a route for a courier or the unassigned stops', async () => {
    const m = mockFetch({ stops: [], not_placed: [] })
    await api.planDeliveryRoute('tok', '2026-12-12', null)
    expect(call(m).url).toMatch(/\/routes\/2026-12-12\/plan$/)
    expect(JSON.parse(call(m).init.body as string)).toEqual({ courier_id: null })
  })

  it('uses the route km', async () => {
    const m = mockFetch({ filled: [], kept: [] })
    await api.fillDeliveryRouteKm('tok', '2026-12-12', 'c-1')
    expect(call(m).url).toMatch(/\/routes\/2026-12-12\/distances$/)
    expect(JSON.parse(call(m).init.body as string)).toEqual({ courier_id: 'c-1' })
  })

  it('throws the coded error', async () => {
    mockFetch(null, 409, { code: 'DELIVERY_ROUTING_NOT_CONNECTED', message: 'x' })
    await expect(api.planDeliveryRoute('tok', '2026-12-12', 'c-1')).rejects.toBeInstanceOf(CodedApiError)
  })
})
