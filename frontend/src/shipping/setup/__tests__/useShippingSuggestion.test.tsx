// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { useShippingSuggestion } from '../useShippingSuggestion'
import * as api from '../api'

vi.mock('../api')
const modules = { shippingOn: true }
vi.mock('../../../modules/ModulesProvider', () => ({
  useModules: () => ({ modules: [], ready: true, isOn: (id: string) => id === 'shipping' && modules.shippingOn, setEnabled: vi.fn() }),
}))

beforeEach(() => {
  vi.resetAllMocks()
  modules.shippingOn = true
  vi.mocked(api.listShippingProviders).mockResolvedValue([
    { id: 'mp', kind: 'myparcel', store_url: '', enabled: true, carriers: ['postnl'] },
    { id: 'pn', kind: 'postnl', store_url: '', enabled: false, carriers: ['postnl'] },
  ])
})

describe('useShippingSuggestion', () => {
  it('asks nothing while the Shipping module is off', () => {
    modules.shippingOn = false
    const { result } = renderHook(() => useShippingSuggestion('tok', 'flat_rate'))

    expect(result.current.state).toBe('off')
    expect(api.suggestShipping).not.toHaveBeenCalled()
  })

  it('gives the mapped provider and carrier, and the providers turned off', async () => {
    vi.mocked(api.suggestShipping).mockResolvedValue({ mapped: true, provider_id: 'mp', carrier: 'postnl', carrier_id: 1 })
    const { result } = renderHook(() => useShippingSuggestion('tok', 'flat_rate'))

    await waitFor(() => expect(result.current.state).toBe('mapped'))
    expect(api.suggestShipping).toHaveBeenCalledWith('tok', 'flat_rate')
    expect(result.current.suggestion?.provider_id).toBe('mp')
    expect([...result.current.disabledProviders]).toEqual(['pn'])
  })

  it('is unmapped for a method without a mapping', async () => {
    vi.mocked(api.suggestShipping).mockResolvedValue({ mapped: false })
    const { result } = renderHook(() => useShippingSuggestion('tok', 'local_pickup'))
    await waitFor(() => expect(result.current.state).toBe('unmapped'))
  })

  it('is unmapped for an order without a shipping method, without asking', async () => {
    const { result } = renderHook(() => useShippingSuggestion('tok', undefined))
    await waitFor(() => expect(result.current.state).toBe('unmapped'))
    expect(api.suggestShipping).not.toHaveBeenCalled()
  })

  it('falls back to unmapped when the suggestion cannot be read', async () => {
    vi.mocked(api.suggestShipping).mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => useShippingSuggestion('tok', 'flat_rate'))
    await waitFor(() => expect(result.current.state).toBe('unmapped'))
  })
})
