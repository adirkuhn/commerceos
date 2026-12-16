// @vitest-environment jsdom
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { act, fireEvent, screen, within } from '@testing-library/react'
import { renderAt } from '../../../test/renderAt'
import { PackedOrdersSection } from '../PackedOrdersSection'
import type { PackedOrder, PackedOrders, SalesOrder } from '../../../oms/types'
import { WHOLE_QUEUE } from '../../../oms/queueView/useQueueView'
import type { PackedOrdersFilter } from '../../../oms/api'

const state = { packed: null as PackedOrders | null, got: undefined as PackedOrdersFilter | undefined, gotDay: undefined as string | null | undefined }
vi.mock('../../../oms/hooks/usePackedOrders', () => ({
  usePackedOrders: (_t: string, f: PackedOrdersFilter) => { state.got = f; state.gotDay = f.from; return { packed: state.packed, loading: false, error: '', refresh: vi.fn() } },
}))
vi.mock('../../../deliveries/useOwnDelivery', () => ({ useOwnDeliveryCheck: () => (o: SalesOrder) => o.id === 'so-own' }))
vi.mock('../../../format/DateFormatProvider', () => ({
  useDateFormat: () => ({ today: () => '2026-12-10', formatTime: () => '14:05', formatDateTime: () => '10 Dec 14:05' }),
}))
vi.mock('../PackedOrderPanel', () => ({ PackedOrderPanel: ({ entry }: { entry: PackedOrder }) => <div data-testid="panel">{entry.sales_order.id}</div> }))

function entry(id: string, number: string, label: PackedOrder['label']): PackedOrder {
  const sales_order: SalesOrder = {
    id, tenant_id: 't-1', source: 'woocommerce', external_order_id: id, payment_status: 'paid',
    number, order_key: '', status: 'processing', currency_code: 'EUR',
    discount_total_minor_units: 0, shipping_total_minor_units: 0, tax_total_minor_units: 0,
    total_minor_units: 5000, occurred_at: '2026-12-10T09:00:00Z', created_at: '2026-12-10T09:00:00Z', fulfilled: false,
    billing: { first_name: 'Ana', last_name: 'Lima', email: '' },
  }
  return { sales_order, packed_at: '2026-12-10T13:05:00Z', packed_by: 'u-1', packing_session_id: `ps-${id}`, label }
}

const queueView = { ...WHOLE_QUEUE, withPacked: true, tab: 'packed' as const }
const nameFor = () => 'Bo'

beforeEach(() => {
  state.packed = { from: '2026-12-10', to: '2026-12-10', total: 3, entries: [
    entry('so-1', '1001', { shipment_id: 'sh-1', carrier: 1, barcode: '3SABC', tracking_url: '' }),
    entry('so-2', '1002', null),
    entry('so-own', '1003', null),
  ] }
})

describe('PackedOrdersSection', () => {
  it("lists the day's packed orders with their label state", () => {
    renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed')

    const rows = screen.getAllByTestId('packed-order')
    expect(rows).toHaveLength(3)
    expect(within(rows[0]).getByText('#1001')).toBeTruthy()
    expect(within(rows[0]).getByText('PostNL · 3SABC')).toBeTruthy()
    expect(within(rows[0]).getByText(/Bo/)).toBeTruthy()
    expect(within(rows[1]).getByText('No label yet')).toBeTruthy()
    expect(within(rows[2]).getByText('Own delivery')).toBeTruthy()
    expect(state.gotDay).toBeNull()
  })

  it('steps back a day and comes back to today', () => {
    const { router } = renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed')

    expect((screen.getByRole('button', { name: 'Next day' }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Previous day' }))
    expect(router.state.location.search).toBe('?queue=packed&day=2026-12-09')
    expect(state.gotDay).toBe('2026-12-09')
  })

  it('goes back to today from an earlier day', () => {
    state.packed = { from: '2026-12-08', to: '2026-12-08', total: 0, entries: [] }
    const { router } = renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed&day=2026-12-08')

    expect(screen.getByText('Nothing packed.')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Today' }))
    expect(router.state.location.search).toBe('?queue=packed')
  })

  it('lists a range of days, each order with its day', () => {
    state.packed = { ...state.packed!, from: '2026-12-08' }
    const { router } = renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed&day=2026-12-08&to=2026-12-10')

    expect(state.got).toEqual({ from: '2026-12-08', to: '2026-12-10', kind: null, q: null })
    expect((screen.getByLabelText('From') as HTMLInputElement).value).toBe('2026-12-08')
    expect(screen.getAllByText('10 Dec 14:05')).toHaveLength(3)
    fireEvent.change(screen.getByLabelText('To'), { target: { value: '2026-12-09' } })
    expect(router.state.location.search).toBe('?queue=packed&day=2026-12-08&to=2026-12-09')

    fireEvent.click(screen.getByRole('button', { name: 'Today' }))
    expect(router.state.location.search).toBe('?queue=packed')
  })

  it('opens a range from a single day', () => {
    renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed')
    fireEvent.click(screen.getByRole('button', { name: 'Pick a range of days' }))
    expect((screen.getByLabelText('To') as HTMLInputElement).value).toBe('2026-12-10')
  })

  it('shows frozen orders only and drops the picked order', () => {
    const { router } = renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed&packed=so-2')

    fireEvent.click(screen.getByRole('button', { name: 'Frozen' }))

    expect(router.state.location.search).toBe('?queue=packed&kind=frozen')
    expect(state.got?.kind).toBe('frozen')
    fireEvent.click(screen.getByRole('button', { name: 'All' }))
    expect(router.state.location.search).toBe('?queue=packed')
  })

  // On the test's own clock: waiting the real 300 ms under a busy CI
  // runner sometimes outlasted waitFor's second.
  it('searches after typing stops', async () => {
    vi.useFakeTimers()
    try {
      const { router } = renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed')

      fireEvent.change(screen.getByLabelText('Order or customer'), { target: { value: ' ana ' } })
      await act(async () => { vi.advanceTimersByTime(299) })
      expect(router.state.location.search, 'still typing').toBe('?queue=packed')

      await act(async () => { vi.advanceTimersByTime(1) })
      expect(router.state.location.search).toBe('?queue=packed&q=ana')
      expect(state.got?.q).toBe('ana')
    } finally {
      vi.useRealTimers()
    }
  })

  it('opens a packed order from the list and keeps it in the URL', () => {
    const { router } = renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed')
    expect(screen.queryByTestId('panel')).toBeNull()

    fireEvent.click(screen.getAllByTestId('packed-order')[1])

    expect(router.state.location.search).toBe('?queue=packed&packed=so-2')
    expect(screen.getByTestId('panel').textContent).toBe('so-2')
  })
})

describe('PackedOrdersSection header', () => {
  it('counts the orders packed that day', () => {
    renderAt(<PackedOrdersSection token="tok" queueView={queueView} nameFor={nameFor} />, '/packing', '/packing?queue=packed')
    expect(screen.getByText('3 packed')).toBeTruthy()
  })
})
