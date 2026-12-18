// @vitest-environment jsdom
import { renderHook, waitFor, act } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { usePackingQueue, PACKING_QUEUE_POLL_MS } from '../usePackingQueue'
import type { OrderQueue } from '../../types'

vi.mock('../../api', () => ({ listPackingQueue: vi.fn() }))
import * as api from '../../api'

const queue: OrderQueue = { entries: [{ sales_order: { id: 'so-1' } as OrderQueue['entries'][number]['sales_order'], lock: null, in_packing: false }], total: 1 }

beforeEach(() => vi.clearAllMocks())
afterEach(() => vi.useRealTimers())

describe('usePackingQueue', () => {
  it('loads the first page of the queue', async () => {
    vi.mocked(api.listPackingQueue).mockResolvedValue(queue)

    const { result } = renderHook(() => usePackingQueue('tok'))

    await waitFor(() => expect(result.current.entries).toEqual(queue.entries))
    expect(api.listPackingQueue).toHaveBeenCalledWith('tok', { perPage: 100, view: 'all' })
    expect(result.current.loading).toBe(false)
  })

  it('surfaces the API error', async () => {
    vi.mocked(api.listPackingQueue).mockRejectedValue(new Error('boom'))

    const { result } = renderHook(() => usePackingQueue('tok'))

    await waitFor(() => expect(result.current.error).toBe('boom'))
  })

  it('polls so locks stay current', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.mocked(api.listPackingQueue).mockResolvedValue(queue)

    renderHook(() => usePackingQueue('tok'))
    await waitFor(() => expect(api.listPackingQueue).toHaveBeenCalledTimes(1))
    await act(async () => { vi.advanceTimersByTime(PACKING_QUEUE_POLL_MS) })

    await waitFor(() => expect(api.listPackingQueue).toHaveBeenCalledTimes(2))
  })

  it('refresh reloads on demand', async () => {
    vi.mocked(api.listPackingQueue).mockResolvedValue(queue)
    const { result } = renderHook(() => usePackingQueue('tok'))
    await waitFor(() => expect(api.listPackingQueue).toHaveBeenCalledTimes(1))

    await act(async () => { await result.current.refresh() })

    expect(api.listPackingQueue).toHaveBeenCalledTimes(2)
  })
})

describe('usePackingQueue paging and days', () => {
  const entry = (id: string) => ({ sales_order: { id } as OrderQueue['entries'][number]['sales_order'], lock: null, in_packing: false })

  it("asks the frozen view for its day and keeps the server's counts", async () => {
    vi.mocked(api.listPackingQueue).mockResolvedValue({
      entries: [entry('a')], total: 1, counts: { regular: 4, frozen: 9 }, days: [{ date: '2026-12-12', count: 1 }], date: '2026-12-12',
    })

    const { result } = renderHook(() => usePackingQueue('tok', 'frozen', 'next'))

    await waitFor(() => expect(result.current.listedDay).toBe('2026-12-12'))
    expect(api.listPackingQueue).toHaveBeenCalledWith('tok', { perPage: 100, view: 'frozen', day: 'next' })
    expect(result.current.counts).toEqual({ regular: 4, frozen: 9 })
    expect(result.current.days).toEqual([{ date: '2026-12-12', count: 1 }])
  })

  it('reads the next page on loadMore and keeps both', async () => {
    vi.mocked(api.listPackingQueue).mockImplementation(async (_t, params) =>
      params?.page === 2 ? { entries: [entry('b')], total: 2 } : { entries: [entry('a')], total: 2 })

    const { result } = renderHook(() => usePackingQueue('tok', 'regular'))
    await waitFor(() => expect(result.current.entries).toHaveLength(1))
    expect(result.current.hasMore).toBe(true)

    act(() => result.current.loadMore())

    await waitFor(() => expect(result.current.entries.map(e => e.sales_order.id)).toEqual(['a', 'b']))
    expect(api.listPackingQueue).toHaveBeenCalledWith('tok', { page: 2, perPage: 100, view: 'regular' })
    expect(result.current.hasMore).toBe(false)
  })
})

describe('usePackingQueue switching days', () => {
  const entry = (id: string) => ({ sales_order: { id } as OrderQueue['entries'][number]['sales_order'], lock: null, in_packing: false })
  const deferred = () => {
    let resolve!: (q: OrderQueue) => void
    const promise = new Promise<OrderQueue>(r => { resolve = r })
    return { promise, resolve }
  }

  // #180: the answer for the day left behind may arrive last; it must not
  // replace the list of the day now chosen.
  it('drops the answer for a day no longer chosen', async () => {
    const first = deferred(), second = deferred()
    vi.mocked(api.listPackingQueue).mockImplementation((_t, params) => (params?.day === '2026-12-12' ? first.promise : second.promise))

    const { result, rerender } = renderHook(({ day }) => usePackingQueue('tok', 'frozen', day), { initialProps: { day: '2026-12-12' } })
    await waitFor(() => expect(api.listPackingQueue).toHaveBeenCalledTimes(1))
    rerender({ day: '2026-12-13' })
    await waitFor(() => expect(api.listPackingQueue).toHaveBeenCalledTimes(2))

    await act(async () => { second.resolve({ entries: [entry('day-13')], total: 1, date: '2026-12-13' }) })
    await act(async () => { first.resolve({ entries: [entry('day-12')], total: 1, date: '2026-12-12' }) })

    expect(result.current.listedDay).toBe('2026-12-13')
    expect(result.current.entries.map(e => e.sales_order.id)).toEqual(['day-13'])
    expect(result.current.loading).toBe(false)
  })

  it('drops an error for a day no longer chosen', async () => {
    let fail!: (e: Error) => void
    vi.mocked(api.listPackingQueue).mockImplementation((_t, params) => (params?.day === '2026-12-12'
      ? new Promise<OrderQueue>((_, reject) => { fail = reject })
      : Promise.resolve({ entries: [entry('day-13')], total: 1, date: '2026-12-13' })))

    const { result, rerender } = renderHook(({ day }) => usePackingQueue('tok', 'frozen', day), { initialProps: { day: '2026-12-12' } })
    await waitFor(() => expect(api.listPackingQueue).toHaveBeenCalledTimes(1))
    rerender({ day: '2026-12-13' })
    await waitFor(() => expect(result.current.listedDay).toBe('2026-12-13'))

    await act(async () => { fail(new Error('boom')) })

    expect(result.current.error).toBe('')
    expect(result.current.entries.map(e => e.sales_order.id)).toEqual(['day-13'])
  })
})
