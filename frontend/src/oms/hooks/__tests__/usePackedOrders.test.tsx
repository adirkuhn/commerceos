// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { usePackedOrders } from '../usePackedOrders'
import * as api from '../../api'

vi.mock('../../api', () => ({ listPackedOrders: vi.fn() }))

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.listPackedOrders).mockResolvedValue({ from: '2026-12-10', to: '2026-12-10', entries: [], total: 0 })
})

describe('usePackedOrders', () => {
  it('reads the packed orders the filter asks for', async () => {
    const { result } = renderHook(() => usePackedOrders('tok', { from: '2026-12-09', to: '2026-12-11', kind: 'frozen', q: 'ana' }, true))

    await waitFor(() => expect(result.current.packed?.from).toBe('2026-12-10'))
    expect(api.listPackedOrders).toHaveBeenCalledWith('tok', { from: '2026-12-09', to: '2026-12-11', kind: 'frozen', q: 'ana', perPage: 200 })
  })

  it('asks nothing while off', () => {
    const { result } = renderHook(() => usePackedOrders('tok', {}, false))
    expect(result.current.loading).toBe(false)
    expect(api.listPackedOrders).not.toHaveBeenCalled()
  })

  it('shows why it could not load', async () => {
    vi.mocked(api.listPackedOrders).mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => usePackedOrders('tok', {}, true))
    await waitFor(() => expect(result.current.error).not.toBe(''))
  })
})
