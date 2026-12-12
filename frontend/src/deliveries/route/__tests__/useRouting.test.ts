// @vitest-environment jsdom
import { renderHook, waitFor, act } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'

vi.mock('../../routeApi')
import * as api from '../../routeApi'
import { useRouting } from '../useRouting'

beforeEach(() => { vi.resetAllMocks() })

describe('useRouting', () => {
  it('reads the status and reads again on refresh', async () => {
    vi.mocked(api.getDeliveryRouting).mockResolvedValueOnce({ connected: false, start: null }).mockResolvedValueOnce({ connected: true, start: 'Shop' })
    const { result } = renderHook(() => useRouting('tok'))
    await waitFor(() => expect(result.current.routing).toEqual({ connected: false, start: null }))

    act(() => result.current.refresh())

    await waitFor(() => expect(result.current.routing?.connected).toBe(true))
    expect(api.getDeliveryRouting).toHaveBeenCalledTimes(2)
  })

  it('shows a failed read', async () => {
    vi.mocked(api.getDeliveryRouting).mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => useRouting('tok'))
    await waitFor(() => expect(result.current.error).not.toBe(''))
    expect(result.current.routing).toBeNull()
  })

  it('reads nothing without a token', () => {
    renderHook(() => useRouting(''))
    expect(api.getDeliveryRouting).not.toHaveBeenCalled()
  })
})
