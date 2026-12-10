// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { useDeliverySettings } from '../useDeliverySettings'
import * as api from '../api'

vi.unmock('../useDeliverySettings')
vi.mock('../api')

beforeEach(() => { vi.resetAllMocks() })

describe('useDeliverySettings', () => {
  it('loads the settings', async () => {
    vi.mocked(api.getDeliverySettings).mockResolvedValue({ own_delivery_methods: ['cb_frozen_delivery'], cold_chain_category_ids: [] })

    const { result } = renderHook(() => useDeliverySettings('tok'))

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.settings.own_delivery_methods).toEqual(['cb_frozen_delivery'])
    expect(result.current.error).toBeNull()
  })

  it('shows a load failure', async () => {
    vi.mocked(api.getDeliverySettings).mockRejectedValue(new Error('down'))

    const { result } = renderHook(() => useDeliverySettings('tok'))

    await waitFor(() => expect(result.current.error).not.toBeNull())
    expect(result.current.settings.own_delivery_methods).toEqual([])
  })

  it('saves and keeps what the server returned', async () => {
    vi.mocked(api.getDeliverySettings).mockResolvedValue({ own_delivery_methods: [], cold_chain_category_ids: [] })
    vi.mocked(api.updateDeliverySettings).mockResolvedValue({ own_delivery_methods: ['own_van'], cold_chain_category_ids: [] })
    const { result } = renderHook(() => useDeliverySettings('tok'))
    await waitFor(() => expect(result.current.loading).toBe(false))

    await act(() => result.current.save({ own_delivery_methods: [' own_van '], cold_chain_category_ids: [] }))

    expect(result.current.settings.own_delivery_methods).toEqual(['own_van'])
  })

  it('does not load without a token', () => {
    const { result } = renderHook(() => useDeliverySettings(''))

    expect(result.current.loading).toBe(false)
    expect(api.getDeliverySettings).not.toHaveBeenCalled()
  })
})
