// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import * as api from '../api'
import type { APIResponse } from '../types'

const TOKEN = 'test-token'

function mockFetch<T>(data: T) {
  const body: APIResponse<T> = { data, error: null }
  const fetchMock = vi.fn().mockResolvedValue({
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('listSalesOrders', () => {
  it('builds the query string with repeated status params and fulfilled', async () => {
    const fetchMock = mockFetch({ sales_orders: [], total: 0 })

    await api.listSalesOrders(TOKEN, { fulfilled: false, status: ['pending', 'processing', 'on-hold'] })

    const calledUrl = fetchMock.mock.calls[0][0] as string
    expect(calledUrl).toContain('fulfilled=false')
    expect(calledUrl).toContain('status=pending')
    expect(calledUrl).toContain('status=processing')
    expect(calledUrl).toContain('status=on-hold')
  })

  it('omits status/fulfilled entirely when not passed', async () => {
    const fetchMock = mockFetch({ sales_orders: [], total: 0 })

    await api.listSalesOrders(TOKEN, {})

    const calledUrl = fetchMock.mock.calls[0][0] as string
    expect(calledUrl).not.toContain('status=')
    expect(calledUrl).not.toContain('fulfilled=')
  })

  it('includes customer_id when passed, omits it otherwise', async () => {
    const fetchMock = mockFetch({ sales_orders: [], total: 0 })

    await api.listSalesOrders(TOKEN, { customerId: 'cust-1' })
    expect(fetchMock.mock.calls[0][0] as string).toContain('customer_id=cust-1')

    await api.listSalesOrders(TOKEN, {})
    expect(fetchMock.mock.calls[1][0] as string).not.toContain('customer_id')
  })
})

describe('listSalesOrders shipDue', () => {
  it('sends ship_due=true when requested, omits it otherwise', async () => {
    const fetchMock = mockFetch({ sales_orders: [], total: 0 })

    await api.listSalesOrders(TOKEN, { shipDue: true })
    expect(fetchMock.mock.calls[0][0] as string).toContain('ship_due=true')

    await api.listSalesOrders(TOKEN, {})
    expect(fetchMock.mock.calls[1][0] as string).not.toContain('ship_due')
  })
})

describe('listSalesOrders awaitingPicking', () => {
  it('sends awaiting_picking=true when requested, omits it otherwise', async () => {
    const fetchMock = mockFetch({ sales_orders: [], total: 0 })

    await api.listSalesOrders(TOKEN, { awaitingPicking: true })
    expect(fetchMock.mock.calls[0][0] as string).toContain('awaiting_picking=true')

    await api.listSalesOrders(TOKEN, {})
    expect(fetchMock.mock.calls[1][0] as string).not.toContain('awaiting_picking')
  })
})

describe('listPackingQueue', () => {
  it('requests the packing queue page and returns entries with locks', async () => {
    const queue = { entries: [{ sales_order: { id: 'so-1' }, lock: { activity: 'picking', user_id: 'u1', since: '2026-09-24T10:00:00Z' } }], total: 1 }
    const fetchMock = mockFetch(queue)

    const result = await api.listPackingQueue(TOKEN, { perPage: 100, view: 'all' })

    const url = fetchMock.mock.calls[0][0] as string
    expect(url).toMatch(/\/packing-queue\?per_page=100$/)
    expect(result).toEqual(queue)
  })
})

describe('markOrderPicked', () => {
  it('posts to the order mark-picked endpoint', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 204, json: () => Promise.resolve(null) })
    vi.stubGlobal('fetch', fetchMock)

    await api.markOrderPicked(TOKEN, 'so-1')

    const [url, options] = fetchMock.mock.calls[0]
    expect(url).toMatch(/\/sales-orders\/so-1\/mark-picked$/)
    expect((options as RequestInit).method).toBe('POST')
  })
})

describe('getPickList', () => {
  it('repeats sales_order_id per order and returns the pick list', async () => {
    const pickList = { items: [{ sku_id: 'sku-a', sku_code: 'A', barcode: '', name: 'Apple', total_quantity: 3, orders: [] }] }
    const fetchMock = mockFetch(pickList)

    const result = await api.getPickList(TOKEN, ['so-1', 'so-2'])

    const url = fetchMock.mock.calls[0][0] as string
    expect(url).toContain('/sales-orders/pick-list?')
    expect(url).toContain('sales_order_id=so-1&sales_order_id=so-2')
    expect(result).toEqual(pickList)
  })
})

describe('bulkUpdateSalesOrders', () => {
  it('posts order_ids/status/fulfilled and maps the updated/failed result', async () => {
    const fetchMock = mockFetch({ updated: ['so-1'], failed: [{ order_id: 'so-2', error: 'sales order not found' }] })

    const result = await api.bulkUpdateSalesOrders(TOKEN, { orderIds: ['so-1', 'so-2'], status: 'processing' })

    const [url, options] = fetchMock.mock.calls[0]
    expect(url).toContain('/sales-orders/bulk-status')
    expect(JSON.parse((options as RequestInit).body as string)).toEqual({ order_ids: ['so-1', 'so-2'], status: 'processing', fulfilled: undefined })
    expect(result).toEqual({ updated: ['so-1'], failed: [{ orderId: 'so-2', error: 'sales order not found' }] })
  })
})

describe('editSalesOrder', () => {
  it('PUTs the whole order form to the order', async () => {
    const fetchMock = mockFetch({ sales_order: { id: 'so-1' }, line_items: [] })
    await api.editSalesOrder(TOKEN, 'so-1', {
      warehouse_id: 'wh-1', occurred_at: '2026-10-26T10:00:00Z', line_items: [], number: null, customer_id: null, customer_reference: null,
      billing: {}, shipping: {}, customer_note: '', shipping_total_minor_units: 0, fee_label: null, fee_total_minor_units: null, charge_lines: null,
      tax_total_minor_units: 0, total_minor_units: 0,
    })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toMatch(/\/sales-orders\/so-1$/)
    expect(init.method).toBe('PUT')
    expect(JSON.parse(init.body)).toMatchObject({ warehouse_id: 'wh-1' })
  })
})

describe('markSalesOrderPaid', () => {
  it('posts to the order mark-paid endpoint and returns the order', async () => {
    const order = { id: 'so-1', status: 'processing' }
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: () => Promise.resolve({ data: order }) })
    vi.stubGlobal('fetch', fetchMock)

    const result = await api.markSalesOrderPaid(TOKEN, 'so-1')

    const [url, options] = fetchMock.mock.calls[0]
    expect(url).toMatch(/\/sales-orders\/so-1\/mark-paid$/)
    expect((options as RequestInit).method).toBe('POST')
    expect(result).toEqual(order)
  })
})

describe('queue views', () => {
  it('asks the picking and packing queues for a view, leaving all out', async () => {
    const fetchMock = mockFetch({ entries: [], total: 0 })

    await api.listPackingQueue(TOKEN, { perPage: 100, view: 'frozen' })
    await api.listPickingQueue(TOKEN, { perPage: 100, view: 'regular' })

    expect(fetchMock.mock.calls[0][0]).toMatch(/\/packing-queue\?per_page=100&view=frozen$/)
    expect(fetchMock.mock.calls[1][0]).toMatch(/\/picking-queue\?per_page=100&view=regular$/)
  })
})

describe('order refunds', () => {
  it('lists an order’s refunds, reads one by id, and marks one paid', async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce({ ok: true, status: 200, json: () => Promise.resolve({ data: { refunds: [{ id: 'r-1' }] } }) })
      .mockResolvedValueOnce({ ok: true, status: 200, json: () => Promise.resolve({ data: { id: 'r-1', sales_order_id: 'so-1' } }) })
      .mockResolvedValueOnce({ ok: true, status: 200, json: () => Promise.resolve({ data: { id: 'r-1', state: 'paid' } }) })
    vi.stubGlobal('fetch', fetchMock)

    expect(await api.listSalesOrderRefunds(TOKEN, 'so-1')).toEqual([{ id: 'r-1' }])
    expect(await api.getSalesOrderRefund(TOKEN, 'r-1')).toEqual({ id: 'r-1', sales_order_id: 'so-1' })
    expect(await api.markSalesOrderRefundPaid(TOKEN, 'so-1', 'r-1', { paid_on: '2026-12-22', reference: 're_1' })).toEqual({ id: 'r-1', state: 'paid' })

    expect(fetchMock.mock.calls[0][0]).toMatch(/\/sales-orders\/so-1\/refunds$/)
    expect(fetchMock.mock.calls[1][0]).toMatch(/\/sales-order-refunds\/r-1$/)
    const [url, options] = fetchMock.mock.calls[2]
    expect(url).toMatch(/\/sales-orders\/so-1\/refunds\/r-1\/mark-paid$/)
    expect((options as RequestInit).method).toBe('POST')
    expect(JSON.parse((options as RequestInit).body as string)).toEqual({ paid_on: '2026-12-22', reference: 're_1' })
  })

  it('asks the order list for orders with a refund to pay', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: () => Promise.resolve({ data: { sales_orders: [], total: 0 } }) })
    vi.stubGlobal('fetch', fetchMock)

    await api.listSalesOrders(TOKEN, { refund: 'open' })

    expect(fetchMock.mock.calls[0][0]).toMatch(/\/sales-orders\?refund=open$/)
  })
})
