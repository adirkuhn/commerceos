// @vitest-environment jsdom
import { renderHook, act, waitFor } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useLabelConnection } from '../useLabelConnection'
import { shippingConnectionsOf } from '../../test/shippingConnections'

vi.mock('../api', () => ({ listShippingConnections: vi.fn(), updateShippingPreferences: vi.fn(), getShippingSettings: vi.fn() }))
import * as shippingApi from '../api'
import type { LabelRouting } from '../setup/useShippingSuggestion'
import { INTERNAL_PROVIDER } from '../setup/types'

let routing: LabelRouting = { state: 'off', suggestion: null, disabledProviders: new Set() }
vi.mock('../setup/useShippingSuggestion', () => ({ useShippingSuggestion: () => routing }))

type Settings = Awaited<ReturnType<typeof shippingApi.getShippingSettings>>
const settings = (defaults: Record<string, unknown>) => ({ settings: defaults, carrier_overrides: [] }) as unknown as Settings

beforeEach(() => {
  vi.clearAllMocks()
  routing = { state: 'off', suggestion: null, disabledProviders: new Set() }
  vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(
    shippingConnectionsOf([{ id: 'mp', provider: 'myparcel' }, { id: 'pn', provider: 'postnl' }], 'pn'),
  )
  vi.mocked(shippingApi.getShippingSettings).mockImplementation(async (_token, id) => id === 'mp'
    ? settings({ default_carrier: 4, default_package_type: 2, default_label_size: 'A6', auto_print_enabled: true })
    : settings({ default_carrier: 1, default_package_type: 1, default_label_size: 'A4', auto_print_enabled: false }))
})

async function setup() {
  const hook = renderHook(() => useLabelConnection('t'))
  await waitFor(() => expect(hook.result.current.connection).not.toBeNull())
  await waitFor(() => expect(shippingApi.getShippingSettings).toHaveBeenCalled())
  return hook
}

describe('useLabelConnection', () => {
  it('starts on the default connection and loads its settings', async () => {
    const { result } = await setup()
    expect(result.current.connection?.id).toBe('pn')
    expect(shippingApi.getShippingSettings).toHaveBeenCalledWith('t', 'pn')
    expect(result.current.capabilities.hasCarrierChoice).toBe(false)
  })

  it('switching loads the chosen connection settings', async () => {
    const { result } = await setup()
    act(() => result.current.selectConnection('mp'))
    expect(result.current.connection?.id).toBe('mp')
    await waitFor(() => expect(result.current.defaultCarrier).toBe(4))
    expect(result.current.defaultPackageType).toBe(2)
    expect(result.current.labelSize).toBe('A6')
    expect(result.current.autoPrintEnabled).toBe(true)
    expect(result.current.capabilities.hasCarrierChoice).toBe(true)
  })

  it('a carrier choice is only used by a provider that has one', async () => {
    const { result } = await setup()
    expect(result.current.carrierFor(9)).toBe(1)
    act(() => result.current.selectConnection('mp'))
    await waitFor(() => expect(result.current.defaultCarrier).toBe(4))
    expect(result.current.carrierFor(9)).toBe(9)
    expect(result.current.carrierFor(null)).toBe(4)
  })

  it('settings that fail to load keep the built-in defaults', async () => {
    vi.mocked(shippingApi.getShippingSettings).mockRejectedValue(new Error('none'))
    const { result } = await setup()
    expect(result.current.defaultCarrier).toBe(1)
    expect(result.current.labelSize).toBe('A4')
    expect(result.current.autoPrintEnabled).toBe(false)
  })

  it('without connections there is nothing to load', async () => {
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([]))
    const { result } = renderHook(() => useLabelConnection('t'))
    await waitFor(() => expect(shippingApi.listShippingConnections).toHaveBeenCalled())
    await act(async () => {})
    expect(result.current.connection).toBeNull()
    expect(shippingApi.getShippingSettings).not.toHaveBeenCalled()
  })

  it('is not ready while the chosen connection misses setup', async () => {
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf(
      [{ id: 'mp', provider: 'myparcel' }, { id: 'pn', provider: 'postnl', missing: ['sender_address'] }], 'pn',
    ))
    const { result } = await setup()
    expect(result.current.ready).toBe(false)
    act(() => result.current.selectConnection('mp'))
    expect(result.current.ready).toBe(true)
  })

  it('starts on the provider and carrier the order\'s shipping method is mapped to', async () => {
    routing = { state: 'mapped', suggestion: { mapped: true, provider_id: 'mp', carrier: 'dhl', carrier_id: 9 }, disabledProviders: new Set() }
    const { result } = await setup()
    expect(result.current.connection?.id).toBe('mp')
    await waitFor(() => expect(result.current.defaultCarrier).toBe(9))
    expect(result.current.carrierFor(null)).toBe(9)
    expect(result.current.routing).toBe('mapped')
  })

  it('does not offer a provider turned off in the Shipping setup', async () => {
    routing = { state: 'unmapped', suggestion: { mapped: false }, disabledProviders: new Set(['pn']) }
    const { result } = await setup()
    expect(result.current.connections.map(c => c.id)).toEqual(['mp'])
    expect(result.current.connection?.id).toBe('mp')
    expect(result.current.routing).toBe('unmapped')
  })

  describe('insurance', () => {
    const insured = (insure: boolean, overrides: { carrier: number; insure_by_default: boolean | null }[] = []) =>
      ({ settings: { insure_by_default: insure, default_carrier: 1 }, carrier_overrides: overrides }) as unknown as Settings

    it('starts on the connection\'s setting; the switch counts for this label', async () => {
      vi.mocked(shippingApi.getShippingSettings).mockResolvedValue(insured(true))
      const { result } = await setup()
      await waitFor(() => expect(result.current.insuranceFor(1, 1)).toEqual({ insured: true, possible: true }))
      expect(result.current.insureChoice).toBeNull()
      act(() => result.current.setInsure(false))
      expect(result.current.insuranceFor(1, 1).insured).toBe(false)
      expect(result.current.insureChoice).toBe(false)
    })

    it('a carrier\'s own setting wins over the connection\'s', async () => {
      vi.mocked(shippingApi.getShippingSettings).mockResolvedValue(insured(false, [{ carrier: 4, insure_by_default: true }, { carrier: 9, insure_by_default: null }]))
      const { result } = await setup()
      act(() => result.current.selectConnection('mp'))
      await waitFor(() => expect(result.current.insuranceFor(4, 1).insured).toBe(true))
      expect(result.current.insuranceFor(1, 1).insured).toBe(false)
      expect(result.current.insuranceFor(9, 1).insured).toBe(false)
    })

    it('a mailbox package is never insured', async () => {
      vi.mocked(shippingApi.getShippingSettings).mockResolvedValue(insured(true))
      const { result } = await setup()
      await waitFor(() => expect(result.current.insuranceFor(1, 1).insured).toBe(true))
      expect(result.current.insuranceFor(1, 2)).toEqual({ insured: false, possible: false })
    })

    it('another provider starts on its own setting again, also when that one has none', async () => {
      vi.mocked(shippingApi.getShippingSettings).mockImplementation(async (_token, id) => {
        if (id === 'mp') throw new Error('none saved')
        return insured(true)
      })
      const { result } = await setup()
      await waitFor(() => expect(result.current.insuranceFor(1, 1).insured).toBe(true))
      act(() => result.current.setInsure(true))
      act(() => result.current.selectConnection('mp'))
      await waitFor(() => expect(shippingApi.getShippingSettings).toHaveBeenLastCalledWith('t', 'mp'))
      await act(async () => {})
      expect(result.current.insureChoice).toBeNull()
      expect(result.current.insuranceFor(1, 1).insured).toBe(false)
    })
  })

  describe('own delivery', () => {
    const order = { id: 'so-1', shipping_method: 'flat_rate' }
    const unmapped: LabelRouting = { state: 'unmapped', suggestion: { mapped: false }, disabledProviders: new Set() }
    async function setupOrder() {
      const hook = renderHook(() => useLabelConnection('t', order))
      await waitFor(() => expect(shippingApi.listShippingConnections).toHaveBeenCalled())
      await act(async () => {})
      return hook
    }

    it('is offered next to the connections, and picking it leaves every carrier out', async () => {
      routing = unmapped
      const { result } = await setupOrder()
      expect(result.current.offersOwnDelivery).toBe(true)
      expect(result.current.viaOwnDelivery).toBe(false)

      act(() => result.current.selectConnection(INTERNAL_PROVIDER))
      expect(result.current.viaOwnDelivery).toBe(true)
      expect(result.current.ownDelivery).toBe(false)
      expect(result.current.connection).toBeNull()
      expect(result.current.ready).toBe(true)

      act(() => result.current.selectConnection('mp'))
      expect(result.current.viaOwnDelivery).toBe(false)
      expect(result.current.connection?.id).toBe('mp')
    })

    it('is not offered when turned off, nor while the Shipping module is off or loading', async () => {
      routing = { ...unmapped, disabledProviders: new Set([INTERNAL_PROVIDER]) }
      const { result, rerender } = await setupOrder()
      expect(result.current.offersOwnDelivery).toBe(false)
      routing = { ...unmapped, state: 'off' }
      rerender()
      expect(result.current.offersOwnDelivery).toBe(false)
      routing = { ...unmapped, state: 'loading' }
      rerender()
      expect(result.current.offersOwnDelivery).toBe(false)
    })

    it('a method mapped to it never falls back to a connection', async () => {
      routing = { state: 'mapped', suggestion: { mapped: true, provider_id: INTERNAL_PROVIDER, carrier: 'own' }, disabledProviders: new Set() }
      const { result } = await setupOrder()
      expect(result.current.ownDelivery).toBe(true)
      expect(result.current.connection).toBeNull()
      act(() => result.current.selectConnection('mp'))
      expect(result.current.connection).toBeNull()
    })

    it('is what a shop without connections ships with', async () => {
      routing = unmapped
      vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([]))
      const { result } = await setupOrder()
      expect(result.current.viaOwnDelivery).toBe(true)
      expect(result.current.canCreateLabel).toBe(true)
    })
  })
})
