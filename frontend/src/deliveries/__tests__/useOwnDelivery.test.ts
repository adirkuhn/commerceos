// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import { useOwnDelivery } from '../useOwnDelivery'
import { useDeliverySettings, type UseDeliverySettings } from '../useDeliverySettings'

vi.mock('../useDeliverySettings')

function settings(enabled: boolean): UseDeliverySettings {
  return { settings: { own_delivery_methods: ['own_van'], cold_chain_category_ids: [] }, enabled, loading: false, error: null, save: vi.fn() }
}

const booked = { local_delivery: { date: '2026-12-12', slot_start: '09:00', slot_end: '12:00' }, shipping_method: 'flat_rate' }

beforeEach(() => vi.resetAllMocks())

describe('useOwnDelivery', () => {
  it('knows own deliveries by method or booking while the module is on', () => {
    vi.mocked(useDeliverySettings).mockReturnValue(settings(true))

    expect(renderHook(() => useOwnDelivery('tok', { shipping_method: 'own_van' })).result.current).toBe(true)
    expect(renderHook(() => useOwnDelivery('tok', booked)).result.current).toBe(true)
    expect(renderHook(() => useOwnDelivery('tok', { shipping_method: 'flat_rate' })).result.current).toBe(false)
  })

  it('treats every order as a carrier order while the module is off', () => {
    vi.mocked(useDeliverySettings).mockReturnValue(settings(false))

    expect(renderHook(() => useOwnDelivery('tok', { shipping_method: 'own_van' })).result.current).toBe(false)
    expect(renderHook(() => useOwnDelivery('tok', booked)).result.current).toBe(false)
  })
})
