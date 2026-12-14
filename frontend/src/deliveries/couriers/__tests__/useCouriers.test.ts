// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'

vi.mock('../../courierApi')
import * as api from '../../courierApi'
import { useCourierPayouts, usePayout } from '../useCouriers'
import type { Payout } from '../../courierTypes'

const payout = { id: 'p-1', status: 'open' } as Payout

beforeEach(() => vi.resetAllMocks())

describe('useCourierPayouts', () => {
  it('reads the asked page and reads it again on refresh', async () => {
    vi.mocked(api.listCourierPayouts).mockResolvedValue({ items: [payout], total: 11 })
    const { result, rerender } = renderHook(({ page }) => useCourierPayouts('tok', 'c-1', page), { initialProps: { page: 1 } })

    await waitFor(() => expect(result.current.data.total).toBe(11))
    expect(result.current.data.items).toEqual([payout])
    expect(api.listCourierPayouts).toHaveBeenLastCalledWith('tok', 'c-1', 1, 10)

    rerender({ page: 2 })
    await waitFor(() => expect(api.listCourierPayouts).toHaveBeenLastCalledWith('tok', 'c-1', 2, 10))
    act(() => result.current.refresh())
    await waitFor(() => expect(api.listCourierPayouts).toHaveBeenCalledTimes(3))
  })

  it('says when the payments could not be read', async () => {
    vi.mocked(api.listCourierPayouts).mockRejectedValue('offline')
    const { result } = renderHook(() => useCourierPayouts('tok', 'c-1', 1))
    await waitFor(() => expect(result.current.error).toBe("Couldn't load the payments."))
  })
})

describe('usePayout', () => {
  it('reads one payment', async () => {
    vi.mocked(api.getPayout).mockResolvedValue(payout)
    const { result } = renderHook(() => usePayout('tok', 'p-1'))
    await waitFor(() => expect(result.current.data).toEqual(payout))
    expect(api.getPayout).toHaveBeenCalledWith('tok', 'p-1')
  })

  it('reads nothing without a token', () => {
    renderHook(() => usePayout('', 'p-1'))
    expect(api.getPayout).not.toHaveBeenCalled()
  })
})
