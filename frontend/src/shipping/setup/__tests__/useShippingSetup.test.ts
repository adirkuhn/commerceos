// @vitest-environment jsdom
import { renderHook, waitFor, act } from '@testing-library/react'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { useShippingSetup } from '../useShippingSetup'
import * as api from '../api'

vi.mock('../api')

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.listCarriers).mockResolvedValue([{ key: 'postnl', name: 'PostNL', built_in: true }])
  vi.mocked(api.listShippingProviders).mockResolvedValue([{ id: 'internal', kind: 'internal', store_url: '', enabled: true, carriers: ['own'] }])
  vi.mocked(api.listMethodMappings).mockResolvedValue([])
})

describe('useShippingSetup', () => {
  it('loads carriers, providers and mappings, and reads them again on refresh', async () => {
    const { result } = renderHook(() => useShippingSetup('tok'))

    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.carriers).toHaveLength(1)
    expect(result.current.providers[0].id).toBe('internal')

    act(() => result.current.refresh())
    await waitFor(() => expect(api.listMethodMappings).toHaveBeenCalledTimes(2))
  })

  it('shows why it could not load', async () => {
    vi.mocked(api.listMethodMappings).mockRejectedValue(new Error('boom'))
    const { result } = renderHook(() => useShippingSetup('tok'))

    await waitFor(() => expect(result.current.error).not.toBe(''))
  })
})
