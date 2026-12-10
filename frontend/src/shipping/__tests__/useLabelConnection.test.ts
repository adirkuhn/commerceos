// @vitest-environment jsdom
import { renderHook, act, waitFor } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useLabelConnection } from '../useLabelConnection'
import { shippingConnectionsOf } from '../../test/shippingConnections'

vi.mock('../api', () => ({ listShippingConnections: vi.fn(), updateShippingPreferences: vi.fn(), getShippingSettings: vi.fn() }))
import * as shippingApi from '../api'
import type { LabelRouting } from '../setup/useShippingSuggestion'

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

  it('insures by the connection\'s setting until staff switch it', async () => {
    vi.mocked(shippingApi.getShippingSettings).mockResolvedValue(settings({ insure_by_default: true }))
    const { result } = await setup()
    await waitFor(() => expect(result.current.insure).toBe(true))
    expect(result.current.insureChoice).toBeNull()
    act(() => result.current.setInsure(false))
    expect(result.current.insure).toBe(false)
    expect(result.current.insureChoice).toBe(false)
  })
})
