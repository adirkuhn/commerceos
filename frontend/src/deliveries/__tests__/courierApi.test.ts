import { describe, it, expect, vi, beforeEach } from 'vitest'
import * as api from '../courierApi'
import { CodedApiError } from '../../api/codedApiError'

function mockFetch(data: unknown, status = 200, error: { code: string; message: string } | null = null) {
  const fetchMock = vi.fn().mockResolvedValue({ ok: status >= 200 && status < 300, status, json: () => Promise.resolve({ data, error }) })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const call = (m: ReturnType<typeof mockFetch>) => ({ url: m.mock.calls[0][0] as string, init: m.mock.calls[0][1] as RequestInit })

beforeEach(() => { vi.restoreAllMocks() })

describe('courier api', () => {
  it('lists couriers with the token', async () => {
    const m = mockFetch([])
    await api.listCouriers('tok')
    expect(call(m).url).toMatch(/\/deliveries\/couriers$/)
    expect((call(m).init.headers as Record<string, string>).Authorization).toBe('Bearer tok')
  })

  it('deletes a courier, reading no body on 204', async () => {
    const m = vi.fn().mockResolvedValue({ ok: true, status: 204, json: () => Promise.reject(new Error('no body')) })
    vi.stubGlobal('fetch', m)
    await expect(api.deleteCourier('tok', 'c-1')).resolves.toBeUndefined()
    expect(m.mock.calls[0][1].method).toBe('DELETE')
  })

  it('reads a statement for the period', async () => {
    const m = mockFetch({ lines: [] })
    await api.getCourierStatement('tok', 'c-1', '2026-12-01', '2026-12-31')
    expect(call(m).url).toMatch(/\/couriers\/c-1\/statement\?from=2026-12-01&to=2026-12-31$/)
  })

  it('assigns with or without a chosen day', async () => {
    let m = mockFetch({ assigned: [], skipped: [] })
    await api.assignDeliveries('tok', ['so-1'], 'c-1')
    expect(JSON.parse(call(m).init.body as string)).toEqual({ sales_order_ids: ['so-1'], courier_id: 'c-1' })

    vi.restoreAllMocks()
    m = mockFetch({ assigned: [], skipped: [] })
    await api.assignDeliveries('tok', ['so-1'], 'c-1', '2026-12-12')
    expect(JSON.parse(call(m).init.body as string).delivery_date).toBe('2026-12-12')
  })

  it('sets or clears a delivery distance', async () => {
    let m = mockFetch({})
    await api.setDeliveryDistance('tok', 'so-1', 7.5)
    expect(call(m).init.method).toBe('PATCH')
    expect(JSON.parse(call(m).init.body as string)).toEqual({ distance_km: 7.5 })

    vi.restoreAllMocks()
    m = mockFetch({})
    await api.setDeliveryDistance('tok', 'so-1', null)
    expect(JSON.parse(call(m).init.body as string)).toEqual({ clear_distance: true })
  })

  it('lists assignments for orders, none without orders', async () => {
    const m = mockFetch([])
    await expect(api.listAssignments('tok', [])).resolves.toEqual([])
    expect(m).not.toHaveBeenCalled()
    await api.listAssignments('tok', ['a', 'b'])
    expect(call(m).url).toMatch(/\/assignments\?sales_order_id=a&sales_order_id=b$/)
  })

  it('pays and voids', async () => {
    let m = mockFetch({ id: 'p-1' })
    await api.payCourier('tok', { courier_id: 'c-1', from: '2026-12-01', to: '2026-12-31', sales_order_ids: ['so-1'], invoice_reference: 'INV', note: '' })
    expect(call(m).url).toMatch(/\/deliveries\/payouts$/)
    vi.restoreAllMocks()
    m = mockFetch({ id: 'p-1' })
    await api.voidPayout('tok', 'p-1')
    expect(call(m).url).toMatch(/\/payouts\/p-1\/void$/)
  })

  it('throws the coded error', async () => {
    mockFetch(null, 409, { code: 'DELIVERY_PAYOUT_ALREADY_PAID', message: 'paid' })
    await expect(api.voidPayout('tok', 'p-1')).rejects.toBeInstanceOf(CodedApiError)
  })
})
