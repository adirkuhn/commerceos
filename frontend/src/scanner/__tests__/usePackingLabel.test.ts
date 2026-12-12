// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { usePackingLabel } from '../usePackingLabel'
import type { SalesOrder } from '../../oms/types'
import type { Shipment, RecipientAddress } from '../../shipping/types'

vi.mock('../api', () => ({ touchPackingSession: vi.fn() }))
vi.mock('../../shipping/api', () => ({ listShippingConnections: vi.fn(), getShippingSettings: vi.fn(), listShipmentsForOrder: vi.fn(), createShipment: vi.fn(), createOwnDeliveryLabel: vi.fn() }))
vi.mock('../../shipping/openLabel', () => ({ openShipmentLabel: vi.fn(), loadShipmentLabelIntoTab: vi.fn() }))
vi.unmock('../../deliveries/useDeliverySettings')
vi.mock('../../deliveries/api', () => ({ getDeliverySettings: vi.fn() }))

import * as api from '../api'
import * as shippingApi from '../../shipping/api'
import { openShipmentLabel, loadShipmentLabelIntoTab } from '../../shipping/openLabel'
import { shippingConnectionsOf } from '../../test/shippingConnections'
import * as deliveriesApi from '../../deliveries/api'

const MYPARCEL = [{ id: 'c1', provider: 'myparcel' }]
const order = { id: 'so-1' } as SalesOrder
const recipient = { name: 'Jane' } as unknown as RecipientAddress
const shipment = (overrides: Partial<Shipment> = {}) => ({ id: 'sh-1', cancelled_at: null, ...overrides }) as Shipment

function withConnections(connections: { id: string; provider: string }[]) {
  vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf(connections))
}

let reload: ReturnType<typeof vi.fn>
let onAuthError: ReturnType<typeof vi.fn>
let setError: ReturnType<typeof vi.fn>

// Waits for the shipping connection (when there is one), so later
// updates land inside act.
async function setup(finished = false) {
  const hook = renderHook(() => usePackingLabel({ token: 't', sessionId: 'pack-1', order, finished, reload, onAuthError, setError }))
  await waitFor(() => expect(shippingApi.listShippingConnections).toHaveBeenCalled())
  await act(async () => {})
  return hook
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(deliveriesApi.getDeliverySettings).mockResolvedValue({ own_delivery_methods: ['cb_frozen_delivery'], cold_chain_category_ids: [] })
  reload = vi.fn().mockResolvedValue(undefined)
  onAuthError = vi.fn()
  setError = vi.fn()
  withConnections(MYPARCEL)
  vi.mocked(shippingApi.getShippingSettings).mockResolvedValue({ settings: { auto_print_enabled: true, default_label_size: 'A6', default_carrier: 2, default_package_type: 3 } } as unknown as Awaited<ReturnType<typeof shippingApi.getShippingSettings>>)
  vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([])
  vi.mocked(api.touchPackingSession).mockResolvedValue(null)
})

describe('usePackingLabel settings', () => {
  it('applies the connection\'s label defaults', async () => {
    const { result } = await setup()
    await waitFor(() => expect(result.current.labelSize).toBe('A6'))
    expect(result.current.autoPrintEnabled).toBe(true)
    expect(result.current.shipping.defaultCarrier).toBe(2)
    expect(result.current.shipping.defaultPackageType).toBe(3)
  })

  it('without a shipping connection does nothing', async () => {
    withConnections([])
    const { result } = await setup()
    await act(async () => { await result.current.createLabel() })
    expect(shippingApi.getShippingSettings).not.toHaveBeenCalled()
    expect(result.current.labelStep).toBeNull()
  })
})

describe('usePackingLabel creating', () => {
  it('before finishing it takes the lock, then opens the address step', async () => {
    const { result } = await setup()
    await act(async () => { await result.current.createLabel() })
    expect(api.touchPackingSession).toHaveBeenCalledWith('t', 'pack-1')
    expect(reload).toHaveBeenCalled()
    expect(result.current.labelStep).toBe('address')
  })

  it('after finishing it skips the lock', async () => {
    const { result } = await setup(true)
    await act(async () => { await result.current.createLabel() })
    expect(api.touchPackingSession).not.toHaveBeenCalled()
    expect(result.current.labelStep).toBe('address')
  })

  it('a lock held elsewhere stops it with a message', async () => {
    vi.mocked(api.touchPackingSession).mockRejectedValue('locked')
    const { result } = await setup()
    await act(async () => { await result.current.createLabel() })
    expect(setError).toHaveBeenCalledWith('Someone else is packing this order')
    expect(result.current.labelStep).toBeNull()
  })

  it('an order that already has a live shipment asks first', async () => {
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment({ id: 'old', cancelled_at: '2026-01-01' }), shipment()])
    const { result } = await setup()
    await act(async () => { await result.current.createLabel() })
    expect(result.current.existingShipment?.id).toBe('sh-1')
    expect(result.current.labelStep).toBeNull()

    act(() => result.current.createNewOverExisting())
    expect(result.current.existingShipment).toBeNull()
    expect(result.current.labelStep).toBe('address')
  })

  it('reprinting the existing shipment opens its label', async () => {
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment()])
    const tab = {} as Window
    vi.mocked(openShipmentLabel).mockResolvedValue(tab)
    const { result } = await setup()
    await waitFor(() => expect(result.current.labelSize).toBe('A6'))
    await act(async () => { await result.current.createLabel() })

    act(() => result.current.reprintExisting())

    await waitFor(() => expect(result.current.labelTab).toBe(tab))
    expect(openShipmentLabel).toHaveBeenCalledWith('t', 'sh-1', 'A6')
    expect(result.current.createdShipmentId).toBe('sh-1')
    expect(result.current.existingShipment).toBeNull()
  })

  it('confirming the address moves to preview, printing creates the shipment', async () => {
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createShipment).mockResolvedValue(shipment({ id: 'new' }))
    vi.mocked(loadShipmentLabelIntoTab).mockResolvedValue(tab)
    const { result } = await setup()
    await waitFor(() => expect(result.current.labelSize).toBe('A6'))

    act(() => result.current.confirmAddress({ carrier: 5, packageType: 1, recipient }))
    expect(result.current.labelStep).toBe('preview')

    await act(async () => { await result.current.printLabel() })

    expect(shippingApi.createShipment).toHaveBeenCalledWith('t', { carrier: 5, package_type: 1, recipient, connection_id: 'c1', sales_order_id: 'so-1', insure: null })
    expect(result.current.labelStep).toBeNull()
    expect(result.current.createdShipmentId).toBe('new')
    expect(result.current.labelTab).toBe(tab)
  })

  it('a failed shipment closes the pre-opened tab and rethrows', async () => {
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createShipment).mockRejectedValue(new Error('Bad address'))
    const { result } = await setup()
    act(() => result.current.confirmAddress({ carrier: 1, packageType: 1, recipient }))

    await act(async () => { await expect(result.current.printLabel()).rejects.toThrow('Bad address') })
    expect(tab.close).toHaveBeenCalled()
    expect(result.current.labelStep).toBe('preview')
  })

  it('switching provider sends the chosen connection', async () => {
    withConnections([{ id: 'c1', provider: 'myparcel' }, { id: 'c2', provider: 'myparcel' }])
    vi.spyOn(window, 'open').mockReturnValue(null)
    vi.mocked(shippingApi.createShipment).mockResolvedValue(shipment({ id: 'new' }))
    const { result } = await setup()
    expect(result.current.shippingConnection?.id).toBe('c1')
    act(() => result.current.shipping.selectConnection('c2'))
    act(() => result.current.confirmAddress({ carrier: 4, packageType: 1, recipient }))
    await act(async () => { await result.current.printLabel() })
    expect(shippingApi.createShipment).toHaveBeenCalledWith('t', expect.objectContaining({ connection_id: 'c2', carrier: 4 }))
  })

  it('makes the own label for an order the shop delivers itself, taking the lock first', async () => {
    const frozen = { id: 'so-2', shipping_method: 'cb_frozen_delivery' } as SalesOrder
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createOwnDeliveryLabel).mockResolvedValue(shipment({ id: 'own-sh' }))
    vi.mocked(loadShipmentLabelIntoTab).mockResolvedValue(tab)
    const { result } = renderHook(() => usePackingLabel({ token: 't', sessionId: 'pack-1', order: frozen, finished: false, reload, onAuthError, setError }))
    await waitFor(() => expect(result.current.ownDelivery).toBe(true))

    expect(result.current.shippingConnection).toBeNull()
    expect(result.current.canCreateLabel).toBe(true)
    await act(() => result.current.createLabel())

    expect(api.touchPackingSession).toHaveBeenCalledWith('t', 'pack-1')
    expect(result.current.labelStep).toBe('address')
    expect(shippingApi.createOwnDeliveryLabel).not.toHaveBeenCalled()

    await act(() => result.current.printOwnLabel({ recipient, packages: 2 }))

    expect(shippingApi.createOwnDeliveryLabel).toHaveBeenCalledWith('t', 'so-2', { recipient, packages: 2 })
    expect(shippingApi.createShipment).not.toHaveBeenCalled()
    expect(result.current.createdShipmentId).toBe('own-sh')
    expect(result.current.labelStep).toBeNull()
  })

  it('an own label already made asks first; making a new one goes to the address step', async () => {
    const frozen = { id: 'so-2', shipping_method: 'cb_frozen_delivery' } as SalesOrder
    vi.spyOn(window, 'open').mockReturnValue(null)
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment({ id: 'own-sh', carrier: 9001 })])
    vi.mocked(shippingApi.createOwnDeliveryLabel).mockResolvedValue(shipment({ id: 'own-sh' }))
    const { result } = renderHook(() => usePackingLabel({ token: 't', sessionId: 'pack-1', order: frozen, finished: true, reload, onAuthError, setError }))
    await waitFor(() => expect(result.current.ownDelivery).toBe(true))

    await act(() => result.current.createLabel())

    expect(shippingApi.createOwnDeliveryLabel).not.toHaveBeenCalled()
    expect(result.current.existingShipment?.id).toBe('own-sh')
    expect(result.current.labelStep).toBeNull()

    act(() => result.current.createNewOverExisting())
    expect(result.current.labelStep).toBe('address')
  })

  it('says why an own label could not be made', async () => {
    const booked = { id: 'so-3', local_delivery: { date: '2026-12-12', slot_start: '', slot_end: '' } } as SalesOrder
    vi.spyOn(window, 'open').mockReturnValue(null)
    vi.mocked(shippingApi.createOwnDeliveryLabel).mockRejectedValue(new Error('no address'))
    const { result } = renderHook(() => usePackingLabel({ token: 't', sessionId: 'pack-1', order: booked, finished: true, reload, onAuthError, setError }))
    await act(() => result.current.printOwnLabel({ recipient, packages: 2 }))
    expect(setError).toHaveBeenCalledWith('no address')
  })
})
