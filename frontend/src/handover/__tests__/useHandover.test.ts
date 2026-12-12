// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useHandover } from '../useHandover'
import { CodedApiError } from '../../api/codedApiError'
import type { HandoverPackage } from '../types'

vi.mock('../api')
vi.mock('../../scanner/errorSound', () => ({ playErrorSound: vi.fn() }))
import * as api from '../api'
import { playErrorSound } from '../../scanner/errorSound'

const pkg = { shipment_id: 'sh-1', sales_order_id: 'so-1', order_number: '1001', barcode: '3S1', carrier: 1,
  recipient_name: 'Jane', postal_code: '', city: '', courier_id: null } as HandoverPackage

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.listReady).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 20 } })
  vi.mocked(api.listHandovers).mockResolvedValue([])
})

const setup = (handler = 'carrier:postnl') =>
  renderHook(props => useHandover(props), { initialProps: { token: 'tok', handler, search: '', page: 1 } })

describe('useHandover', () => {
  it('adds a scanned package once and says so the second time', async () => {
    vi.mocked(api.scanPackage).mockResolvedValue(pkg)
    const { result } = setup()
    await act(async () => { expect(await result.current.scan(' 3S1 ')).toBe(true) })
    await act(async () => { await result.current.scan('3S1') })
    expect(result.current.basket).toHaveLength(1)
    expect(result.current.notice).toBe('Order 1001 is already in this handover.')
    expect(await act(async () => result.current.scan('  '))).toBe(false)
    expect(api.scanPackage).toHaveBeenCalledTimes(2)
  })

  it('beeps and keeps the error for a refused scan', async () => {
    vi.mocked(api.scanPackage).mockRejectedValue(new CodedApiError('HANDOVER_ALREADY_HANDED_OVER', 'x'))
    const { result } = setup()
    await act(async () => { await result.current.scan('3S1') })
    expect(result.current.scanError).toBe('This package was already handed over.')
    expect(playErrorSound).toHaveBeenCalled()
    act(() => result.current.dismissScanError())
    expect(result.current.scanError).toBeNull()
  })

  it('keeps the packages when confirming fails, and empties on a new handler', async () => {
    vi.mocked(api.confirmHandover).mockRejectedValue(new CodedApiError('HANDOVER_WRONG_CARRIER', 'x'))
    const { result, rerender } = setup()
    act(() => result.current.add(pkg))
    await act(async () => { await result.current.confirm() })
    expect(result.current.confirmError).toMatch(/another carrier/)
    expect(result.current.basket).toHaveLength(1)

    rerender({ token: 'tok', handler: 'carrier:dpd', search: '', page: 1 })
    await waitFor(() => expect(result.current.basket).toHaveLength(0))
  })
})
