// @vitest-environment jsdom
import { renderHook, act, waitFor } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useShippingLabel } from '../useShippingLabel'
import type { SalesOrder } from '../../oms/types'
import type { LabelRouting } from '../../shipping/setup/useShippingSuggestion'
import type { RecipientAddress, Shipment } from '../../shipping/types'

vi.mock('../../shipping/api', () => ({ listShippingConnections: vi.fn(), getShippingSettings: vi.fn(), listShipmentsForOrder: vi.fn(), createShipment: vi.fn(), createOwnDeliveryLabel: vi.fn() }))
vi.mock('../../shipping/openLabel', () => ({ loadShipmentLabelIntoTab: vi.fn(), openShipmentLabel: vi.fn() }))
vi.unmock('../../deliveries/useDeliverySettings')
vi.mock('../../deliveries/api', () => ({ getDeliverySettings: vi.fn() }))

import { shippingConnectionsOf } from '../../test/shippingConnections'
import * as shippingApi from '../../shipping/api'
import * as openLabel from '../../shipping/openLabel'
import * as deliveriesApi from '../../deliveries/api'

vi.mock('../../shipping/setup/useShippingSuggestion', () => ({
  useShippingSuggestion: () => routing,
}))
let routing: LabelRouting
const OFF: LabelRouting = { state: 'off', suggestion: null, disabledProviders: new Set() }
const UNMAPPED: LabelRouting = { state: 'unmapped', suggestion: { mapped: false }, disabledProviders: new Set() }

const order = { id: 'so-1' } as SalesOrder
const recipient = { cc: 'NL', city: 'Amsterdam' } as RecipientAddress

// Waits for the connection defaults, so later updates land inside act.
async function setup(beforeCreate = vi.fn().mockResolvedValue(true), onError = vi.fn()) {
  const hook = renderHook(() => useShippingLabel({ token: 't', activeOrder: order, beforeCreate, onError }))
  await waitFor(() => expect(hook.result.current.labelSize).toBe('A6'))
  return { ...hook, beforeCreate, onError }
}

beforeEach(() => {
  vi.clearAllMocks()
  routing = OFF
  vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([{ id: 'c1', provider: 'myparcel' }]))
  vi.mocked(shippingApi.getShippingSettings).mockResolvedValue({ settings: { auto_print_enabled: true, default_label_size: 'A6', default_carrier: 4, default_package_type: 2 } } as unknown as Awaited<ReturnType<typeof shippingApi.getShippingSettings>>)
  vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([])
  vi.mocked(deliveriesApi.getDeliverySettings).mockResolvedValue({ own_delivery_methods: ['cb_frozen_delivery'], cold_chain_category_ids: [] })
})

describe('useShippingLabel', () => {
  it('loads the connection defaults', async () => {
    const { result } = await setup()
    await waitFor(() => expect(result.current.autoPrintEnabled).toBe(true))
    expect(result.current.labelSize).toBe('A6')
    expect(result.current.shipping.defaultCarrier).toBe(4)
    expect(result.current.shipping.defaultPackageType).toBe(2)
    expect(result.current.shippingConnection?.id).toBe('c1')
  })

  it('does nothing when the caller refuses the claim', async () => {
    const { result } = await setup(vi.fn().mockResolvedValue(false))
    await act(() => result.current.createLabel())
    expect(shippingApi.listShipmentsForOrder).not.toHaveBeenCalled()
    expect(result.current.labelStep).toBeNull()
  })

  it('an active shipment asks first; reprinting opens it and remembers it', async () => {
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([
      { id: 'old', cancelled_at: '2026-01-01' } as Shipment, { id: 'sh-1', cancelled_at: null } as Shipment,
    ])
    vi.mocked(openLabel.openShipmentLabel).mockResolvedValue(null)
    const { result } = await setup()
    await act(() => result.current.createLabel())
    expect(result.current.existingShipment?.id).toBe('sh-1')

    await act(async () => { result.current.reprintExisting() })
    expect(result.current.existingShipment).toBeNull()
    expect(result.current.createdShipmentId).toBe('sh-1')
    expect(openLabel.openShipmentLabel).toHaveBeenCalledWith('t', 'sh-1', 'A6')
  })

  it('creating a new one instead goes to the address step', async () => {
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([{ id: 'sh-1', cancelled_at: null } as Shipment])
    const { result } = await setup()
    await act(() => result.current.createLabel())
    act(() => result.current.createNewInsteadOfExisting())
    expect(result.current.existingShipment).toBeNull()
    expect(result.current.labelStep).toBe('address')
  })

  it('address -> preview -> print creates the shipment and loads its label', async () => {
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createShipment).mockResolvedValue({ id: 'new-sh' } as Shipment)
    vi.mocked(openLabel.loadShipmentLabelIntoTab).mockResolvedValue(tab)
    const { result } = await setup()
    await act(() => result.current.createLabel())
    expect(result.current.labelStep).toBe('address')

    act(() => result.current.confirmAddress({ carrier: 1, packageType: 3, recipient }))
    expect(result.current.labelStep).toBe('preview')

    await act(() => result.current.printLabel())
    expect(shippingApi.createShipment).toHaveBeenCalledWith('t', { carrier: 1, package_type: 3, recipient, connection_id: 'c1', sales_order_id: 'so-1', insure: null })
    expect(openLabel.loadShipmentLabelIntoTab).toHaveBeenCalledWith(tab, 't', 'new-sh', 'A6')
    expect(result.current.labelStep).toBeNull()
    expect(result.current.createdShipmentId).toBe('new-sh')
    expect(result.current.labelTab).toBe(tab)
  })

  it('a failed shipment closes the pre-opened tab and rethrows', async () => {
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createShipment).mockRejectedValue(new Error('carrier down'))
    const { result } = await setup()
    act(() => result.current.confirmAddress({ carrier: 1, packageType: 1, recipient }))
    await act(() => expect(result.current.printLabel()).rejects.toThrow('carrier down'))
    expect(tab.close).toHaveBeenCalled()
    expect(result.current.labelStep).toBe('preview')
  })

  it('a label that fails to open is reported', async () => {
    vi.mocked(openLabel.openShipmentLabel).mockRejectedValue(new Error('no label'))
    const { result, onError } = await setup()
    await act(() => result.current.openLabel('sh-1'))
    expect(onError).toHaveBeenCalledWith('no label')
  })

  it('clear drops the half-done flow', async () => {
    const { result } = await setup()
    await act(() => result.current.createLabel())
    act(() => result.current.clear())
    expect(result.current.labelStep).toBeNull()
  })

  it('a label made after switching provider goes through the chosen connection', async () => {
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([{ id: 'c1', provider: 'myparcel' }, { id: 'c2', provider: 'postnl' }]))
    vi.spyOn(window, 'open').mockReturnValue(null)
    vi.mocked(shippingApi.createShipment).mockResolvedValue({ id: 'new-sh' } as Shipment)
    const { result } = await setup()
    act(() => result.current.shipping.selectConnection('c2'))
    await waitFor(() => expect(shippingApi.getShippingSettings).toHaveBeenLastCalledWith('t', 'c2'))
    // A carrier picked for MyParcel is not sent to a provider that is its
    // own carrier -- the connection's default goes instead.
    act(() => result.current.confirmAddress({ carrier: 9, packageType: 1, recipient }))
    await act(() => result.current.printLabel())
    expect(shippingApi.createShipment).toHaveBeenCalledWith('t', expect.objectContaining({ connection_id: 'c2', carrier: 4 }))
  })

  it('an order the shop delivers itself asks for its address, then prints the own label with it', async () => {
    const frozen = { id: 'so-2', shipping_method: 'cb_frozen_delivery' } as SalesOrder
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createOwnDeliveryLabel).mockResolvedValue({ id: 'own-sh' } as Shipment)
    vi.mocked(openLabel.loadShipmentLabelIntoTab).mockResolvedValue(tab)
    const { result } = renderHook(() => useShippingLabel({ token: 't', activeOrder: frozen, beforeCreate: vi.fn().mockResolvedValue(true), onError: vi.fn() }))
    await waitFor(() => expect(result.current.ownDelivery).toBe(true))

    expect(result.current.shippingConnection).toBeNull()
    expect(result.current.canCreateLabel).toBe(true)
    await act(() => result.current.createLabel())
    expect(result.current.labelStep).toBe('address')
    expect(shippingApi.createOwnDeliveryLabel).not.toHaveBeenCalled()

    await act(() => result.current.printOwnLabel({ recipient, packages: 2 }))

    expect(shippingApi.createShipment).not.toHaveBeenCalled()
    expect(shippingApi.createOwnDeliveryLabel).toHaveBeenCalledWith('t', 'so-2', { recipient, packages: 2 })
    expect(openLabel.loadShipmentLabelIntoTab).toHaveBeenCalledWith(tab, 't', 'own-sh', expect.anything())
    expect(result.current.createdShipmentId).toBe('own-sh')
    expect(result.current.labelStep).toBeNull()
  })

  it('an own label already made asks first; making a new one goes to the address step', async () => {
    const frozen = { id: 'so-2', shipping_method: 'cb_frozen_delivery' } as SalesOrder
    vi.spyOn(window, 'open').mockReturnValue(null)
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([
      { id: 'old', carrier: 9001, cancelled_at: '2026-12-01T00:00:00Z' } as Shipment,
      { id: 'own-sh', carrier: 9001 } as Shipment,
    ])
    vi.mocked(shippingApi.createOwnDeliveryLabel).mockResolvedValue({ id: 'own-sh' } as Shipment)
    const { result } = renderHook(() => useShippingLabel({ token: 't', activeOrder: frozen, beforeCreate: vi.fn().mockResolvedValue(true), onError: vi.fn() }))
    await waitFor(() => expect(result.current.ownDelivery).toBe(true))

    await act(() => result.current.createLabel())

    expect(shippingApi.createOwnDeliveryLabel).not.toHaveBeenCalled()
    expect(result.current.existingShipment?.id).toBe('own-sh')
    expect(result.current.labelStep).toBeNull()

    act(() => result.current.createNewInsteadOfExisting())
    expect(result.current.existingShipment).toBeNull()
    expect(result.current.labelStep).toBe('address')
  })

  it('reports an own label that could not be made and closes its tab', async () => {
    const booked = { id: 'so-3', local_delivery: { date: '2026-12-12', slot_start: '', slot_end: '' } } as SalesOrder
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createOwnDeliveryLabel).mockRejectedValue(new Error('no address'))
    const onError = vi.fn()
    const { result } = renderHook(() => useShippingLabel({ token: 't', activeOrder: booked, beforeCreate: vi.fn().mockResolvedValue(true), onError }))

    await act(() => result.current.printOwnLabel({ recipient, packages: 2 }))

    expect(tab.close).toHaveBeenCalled()
    expect(onError).toHaveBeenCalledWith('no address')
    expect(result.current.createdShipmentId).toBeNull()
  })

  it('a booked delivery is own delivery even before the settings load', () => {
    const booked = { id: 'so-3', local_delivery: { date: '2026-12-12', slot_start: '', slot_end: '' } } as SalesOrder
    const { result } = renderHook(() => useShippingLabel({ token: 't', activeOrder: booked, beforeCreate: vi.fn(), onError: vi.fn() }))

    expect(result.current.ownDelivery).toBe(true)
    expect(result.current.shippingConnection).toBeNull()
  })

  it('picking own delivery prints the own label and calls no carrier', async () => {
    routing = UNMAPPED
    const tab = { close: vi.fn() } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(tab)
    vi.mocked(shippingApi.createOwnDeliveryLabel).mockResolvedValue({ id: 'own-sh' } as Shipment)
    vi.mocked(openLabel.loadShipmentLabelIntoTab).mockResolvedValue(tab)
    const { result } = await setup()
    await act(() => result.current.createLabel())
    expect(result.current.labelStep).toBe('address')

    act(() => result.current.shipping.selectConnection('internal'))
    await act(() => result.current.printOwnLabel({ recipient, packages: 2 }))

    expect(shippingApi.createOwnDeliveryLabel).toHaveBeenCalledWith('t', 'so-1', { recipient, packages: 2 })
    expect(shippingApi.createShipment).not.toHaveBeenCalled()
    expect(result.current.createdShipmentId).toBe('own-sh')
    expect(result.current.labelStep).toBeNull()
  })
})
