// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { usePackedOrders } from '../usePackedOrders'
import * as api from '../../api'

vi.mock('../../api', () => ({ listPackedOrders: vi.fn() }))

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.listPackedOrders).mockResolvedValue({ day: '2026-12-10', entries: [], total: 0 })
})

describe('usePackedOrders', () => {
  it('reads the packed orders of the day', async () => {
    const { result } = renderHook(() => usePackedOrders('tok', '2026-12-09', true))

    await waitFor(() => expect(result.current.packed?.day).toBe('2026-12-10'))
    expect(api.listPackedOrders).toHaveBeenCalledWith('tok', { day: '2026-12-09', perPage: 200 })
  })

  it('asks nothing while off', () => {
    const { result } = renderHook(() => usePackedOrders('tok', null, false))
    expect(result.current.loading).toBe(false)
    expect(api.listPackedOrders).not.toHaveBeenCalled()
  })

  it('shows why it could not load', async () => {
    vi.mocked(api.listPackedOrders).mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => usePackedOrders('tok', null, true))
    await waitFor(() => expect(result.current.error).not.toBe(''))
  })
})
