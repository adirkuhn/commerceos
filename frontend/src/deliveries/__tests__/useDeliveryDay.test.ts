// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { useDeliveryDay } from '../useDeliveryDay'
import * as api from '../api'

vi.mock('../api')

beforeEach(() => { vi.resetAllMocks() })

describe('useDeliveryDay', () => {
  it('loads the day and reloads when it changes', async () => {
    vi.mocked(api.getDeliveryDay).mockImplementation(async (_t, date) => ({ date, stops: [] }))

    const { result, rerender } = renderHook(({ date }) => useDeliveryDay('tok', date), { initialProps: { date: '2026-12-12' } })
    await waitFor(() => expect(result.current.day?.date).toBe('2026-12-12'))

    rerender({ date: '2026-12-13' })
    await waitFor(() => expect(result.current.day?.date).toBe('2026-12-13'))
  })

  it('shows a load failure', async () => {
    vi.mocked(api.getDeliveryDay).mockRejectedValue(new Error('down'))

    const { result } = renderHook(() => useDeliveryDay('tok', '2026-12-12'))

    await waitFor(() => expect(result.current.error).not.toBeNull())
    expect(result.current.day).toBeNull()
  })
})
