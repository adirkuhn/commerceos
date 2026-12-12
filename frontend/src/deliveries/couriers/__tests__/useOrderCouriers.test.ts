// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'

vi.unmock('../useOrderCouriers')
vi.mock('../../courierApi')
import * as api from '../../courierApi'
import { useOrderCouriers } from '../useOrderCouriers'
import type { Courier, DeliveryAssignment } from '../../courierTypes'

const jan = { id: 'c-1', name: 'Jan', active: true } as Courier

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.listCouriers).mockResolvedValue([jan])
})

describe('useOrderCouriers', () => {
  it('names the courier of each assigned order', async () => {
    vi.mocked(api.listAssignments).mockResolvedValue([{ sales_order_id: 'so-1', courier_id: 'c-1' } as DeliveryAssignment])
    const { result } = renderHook(() => useOrderCouriers('tok', ['so-1', 'so-2'], true))

    await waitFor(() => expect(result.current.names.get('so-1')).toBe('Jan'))
    expect(result.current.names.has('so-2')).toBe(false)
    expect(result.current.courierOf.get('so-1')).toBe('c-1')
    expect(api.listAssignments).toHaveBeenCalledWith('tok', ['so-1', 'so-2'])
  })

  it('leaves the names out when the read fails', async () => {
    vi.mocked(api.listAssignments).mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => useOrderCouriers('tok', ['so-1'], true))

    await waitFor(() => expect(result.current.couriers).toEqual([jan]))
    expect(result.current.names.size).toBe(0)
  })

  it('reads nothing while the Deliveries module is off', async () => {
    const { result } = renderHook(() => useOrderCouriers('tok', ['so-1'], false))

    expect(result.current.couriers).toEqual([])
    expect(api.listCouriers).not.toHaveBeenCalled()
    expect(api.listAssignments).not.toHaveBeenCalled()
  })

  it('reads nothing without orders', async () => {
    const { result } = renderHook(() => useOrderCouriers('tok', [], true))
    await waitFor(() => expect(result.current.couriers).toEqual([jan]))
    expect(api.listAssignments).not.toHaveBeenCalled()
  })
})
