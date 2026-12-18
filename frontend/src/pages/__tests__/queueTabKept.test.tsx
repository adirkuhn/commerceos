// @vitest-environment jsdom
import { act } from 'react'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { SalesOrder } from '../../oms/types'
import type { PackingSessionDetail, PickingSessionDetail } from '../../scanner/types'

// The queue tab and delivery day stay put while orders are opened, switched
// and closed on the Picking and Packing pages.
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 't', user: { user_id: 'me', tenant_id: 't', role: 'customer_user', exp: 0, iat: 0 }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ modules: [], ready: true, isOn: () => true, setEnabled: vi.fn() }) }))
vi.mock('../../team/api', () => ({ listMembers: vi.fn().mockResolvedValue([]) }))
vi.mock('../../pms/api', () => ({ listProductMedia: vi.fn().mockResolvedValue([]) }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn().mockResolvedValue({ picking_mode: 'scan' }) }))
vi.mock('../../deliveries/useOwnDelivery', () => ({ useOwnDelivery: () => true, useOwnDeliveryCheck: () => () => true }))
vi.mock('../../shipping/api', () => ({ listShippingConnections: vi.fn().mockResolvedValue({ connections: [], default_connection_id: null, configured_connection_id: null }) }))
vi.mock('../../shipping/setup/api', () => ({ listShippingProviders: vi.fn().mockResolvedValue([]), listMethodMappings: vi.fn().mockResolvedValue([]) }))
vi.mock('../../oms/api', () => ({ listPackingQueue: vi.fn(), listPickingQueue: vi.fn(), listPackedOrders: vi.fn(), getSalesOrder: vi.fn() }))
vi.mock('../../scanner/api', () => ({
  startOrResumePacking: vi.fn(), getPackingSession: vi.fn(), touchPackingSession: vi.fn(), releasePackingSessionLock: vi.fn(),
  startOrResumePicking: vi.fn(), getPickingSession: vi.fn(), touchPickingSession: vi.fn(), releasePickingSessionLock: vi.fn(),
  pausePicking: vi.fn(), completePicking: vi.fn(),
}))

import * as omsApi from '../../oms/api'
import * as scannerApi from '../../scanner/api'
import Packing from '../Packing'
import Picking from '../Picking'

const FROZEN = '?queue=frozen&date=2026-12-12'

const order = (n: number) => ({
  id: `so-${n}`, tenant_id: 't', source: 'woocommerce', external_order_id: `${n}`, payment_status: 'paid', number: `100${n}`, order_key: '',
  status: 'processing', currency_code: 'EUR', discount_total_minor_units: 0, shipping_total_minor_units: 0, tax_total_minor_units: 0,
  total_minor_units: 0, occurred_at: '2026-12-10T12:00:00Z', created_at: '2026-12-10T12:00:00Z', fulfilled: false,
  billing: { first_name: 'Jane', last_name: 'Doe', email: '' },
  local_delivery: { date: '2026-12-12', slot_start: '09:00', slot_end: '22:00' },
}) as SalesOrder

const sessionOf = (id: string) => ({
  session: { id, sales_order_id: id.replace('s-', ''), status: 'in_progress', started_at: '2026-12-10T12:00:00Z', completed_by: '' },
  line_items: [{ id: 'li', sku_id: 'sku', name: `Items of ${id}`, sku_code: '', barcode: '', quantity: 1, price_minor_units: 0, total_minor_units: 0 }],
  scans: [],
})

beforeEach(() => {
  vi.clearAllMocks()
  const queue = { entries: [order(1), order(2)].map(sales_order => ({ sales_order, lock: null, in_packing: false })), total: 2 }
  vi.mocked(omsApi.listPackingQueue).mockResolvedValue(queue)
  vi.mocked(omsApi.listPickingQueue).mockResolvedValue(queue)
  vi.mocked(omsApi.listPackedOrders).mockResolvedValue({ entries: [], total: 0 } as unknown as Awaited<ReturnType<typeof omsApi.listPackedOrders>>)
  vi.mocked(omsApi.getSalesOrder).mockImplementation(async (_t, id) => ({ sales_order: order(Number(id.slice(3))), line_items: [] }))
  vi.mocked(scannerApi.startOrResumePacking).mockImplementation(async (_t, id) => sessionOf(`s-${id}`).session as PackingSessionDetail['session'])
  vi.mocked(scannerApi.startOrResumePicking).mockImplementation(async (_t, id) => sessionOf(`s-${id}`).session as PickingSessionDetail['session'])
  vi.mocked(scannerApi.getPackingSession).mockImplementation(async (_t, id) => sessionOf(id) as unknown as PackingSessionDetail)
  vi.mocked(scannerApi.getPickingSession).mockImplementation(async (_t, id) => sessionOf(id) as unknown as PickingSessionDetail)
  vi.mocked(scannerApi.releasePackingSessionLock).mockResolvedValue(null)
  vi.mocked(scannerApi.releasePickingSessionLock).mockResolvedValue(null)
})

const frozenSelected = () => expect(screen.getByRole('tab', { name: 'Frozen' })).toHaveAttribute('aria-selected', 'true')

describe.each([
  { page: 'packing', ui: <Packing />, queue: () => vi.mocked(omsApi.listPackingQueue) },
  { page: 'picking', ui: <Picking />, queue: () => vi.mocked(omsApi.listPickingQueue) },
])('$page keeps the Frozen tab', ({ page, ui, queue }) => {
  it('when an order is opened, another one picked, and on Back', async () => {
    const { router } = renderAt(ui, `/${page}`, `/${page}${FROZEN}`)
    const url = () => router.state.location.pathname + router.state.location.search

    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Items of s-so-1')
    expect(url()).toBe(`/${page}/s-so-1${FROZEN}`)
    frozenSelected()

    await userEvent.click(screen.getByText('#1002'))
    await screen.findByText('Items of s-so-2')
    expect(url()).toBe(`/${page}/s-so-2${FROZEN}`)
    expect(queue().mock.calls.every(call => call[1]?.view === 'frozen')).toBe(true)

    await act(() => router.navigate(-1))
    expect(url()).toBe(`/${page}${FROZEN}`)
    frozenSelected()
  })

  it('when a refreshed order that fails to load is left', async () => {
    const load = page === 'packing' ? scannerApi.getPackingSession : scannerApi.getPickingSession
    vi.mocked(load).mockRejectedValue(new Error('gone'))
    const { router } = renderAt(ui, `/${page}`, `/${page}/s-so-1${FROZEN}`)
    await screen.findByText('gone')

    await userEvent.click(screen.getByRole('button', { name: /back to/i }))

    await waitFor(() => expect(router.state.location.pathname + router.state.location.search).toBe(`/${page}${FROZEN}`))
    frozenSelected()
  })
})

describe('packing', () => {
  it('continuing from picking keeps the tab on the session URL', async () => {
    const { router } = renderAt(<Packing />, '/packing', `/packing${FROZEN}&order=so-1`)
    await screen.findByText('Items of s-so-1')
    expect(router.state.location.pathname + router.state.location.search).toBe(`/packing/s-so-1${FROZEN}`)
  })

  it('the Packed tab closes the open order and shows the packed list', async () => {
    const { router } = renderAt(<Packing />, '/packing', `/packing/s-so-1${FROZEN}`)
    await screen.findByText('Items of s-so-1')

    await userEvent.click(screen.getByRole('tab', { name: 'Packed' }))

    expect(router.state.location.pathname + router.state.location.search).toBe('/packing?queue=packed')
    expect(await screen.findByText('Packed orders')).toBeInTheDocument()
    expect(screen.queryByText('Items of s-so-1')).not.toBeInTheDocument()
  })
})

describe('picking', () => {
  it('has a Packed tab too: it closes the open session and shows the packed list (#127)', async () => {
    const { router } = renderAt(<Picking />, '/picking', `/picking/s-so-1${FROZEN}`)
    await screen.findByText('Items of s-so-1')

    await userEvent.click(screen.getByRole('tab', { name: 'Packed' }))

    expect(router.state.location.pathname + router.state.location.search).toBe('/picking?queue=packed')
    expect(await screen.findByText('Packed orders')).toBeInTheDocument()
    expect(screen.queryByText('Items of s-so-1')).not.toBeInTheDocument()
    expect(omsApi.listPackedOrders).toHaveBeenCalled()
  })

  it('pausing goes back to the Frozen tab', async () => {
    vi.mocked(scannerApi.pausePicking).mockResolvedValue(sessionOf('s-so-1').session as PickingSessionDetail['session'])
    const { router } = renderAt(<Picking />, '/picking', `/picking/s-so-1${FROZEN}`)
    await screen.findByText('Items of s-so-1')
    await userEvent.click(screen.getByRole('button', { name: /Pause/ }))
    await waitFor(() => expect(router.state.location.pathname + router.state.location.search).toBe(`/picking${FROZEN}`))
  })

  it('continue to packing hands the tab over', async () => {
    vi.mocked(scannerApi.completePicking).mockResolvedValue({ completed: true, session: sessionOf('s-so-1').session as PickingSessionDetail['session'], missing_items: [] })
    const { router } = renderAt(<Picking />, '/picking', `/picking/s-so-1${FROZEN}`)
    await screen.findByText('Items of s-so-1')
    await userEvent.click(screen.getByRole('button', { name: 'Complete' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Confirm & complete' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Continue to packing' }))

    expect(router.state.location.pathname + router.state.location.search).toBe(`/packing${FROZEN}&order=so-1`)
  })

  it('an order packing has opens read-only from inside a session', async () => {
    vi.mocked(omsApi.listPickingQueue).mockResolvedValue({ entries: [
      { sales_order: order(1), lock: null, in_packing: false },
      { sales_order: order(2), lock: null, in_packing: true },
    ], total: 2 })
    const { router } = renderAt(<Picking />, '/picking', `/picking${FROZEN}`)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Items of s-so-1')

    await userEvent.click(screen.getByText('#1002'))

    await waitFor(() => expect(router.state.location.pathname + router.state.location.search).toBe(`/picking${FROZEN}&view=so-2`))
    frozenSelected()
  })
})
