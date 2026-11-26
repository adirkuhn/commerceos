// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ globalSearch: vi.fn() }))
vi.mock('../api', () => api)

import { useGlobalSearch } from '../useGlobalSearch'

const EMPTY = { products: [], suppliers: [], customers: [], sales_orders: [] }

beforeEach(() => { vi.clearAllMocks() })

describe('useGlobalSearch', () => {
  it('does not call for less than two letters', async () => {
    const { result } = renderHook(() => useGlobalSearch('t', 'a', 3))
    await new Promise(r => setTimeout(r, 250))
    expect(api.globalSearch).not.toHaveBeenCalled()
    expect(result.current.result).toBeNull()
  })

  it('searches the trimmed query with the limit', async () => {
    api.globalSearch.mockResolvedValue(EMPTY)
    const { result } = renderHook(() => useGlobalSearch('t', '  jan ', 3))
    await waitFor(() => expect(result.current.result).toEqual(EMPTY))
    expect(api.globalSearch).toHaveBeenCalledWith('t', 'jan', 3)
  })

  it('reports a failure', async () => {
    api.globalSearch.mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => useGlobalSearch('t', 'jan'))
    await waitFor(() => expect(result.current.error).not.toBe(''))
    expect(result.current.loading).toBe(false)
  })
})
