// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { POSDiscountBatch, POSDiscountOrder } from '../../oms/orderChecks/types'

vi.mock('../../oms/orderChecks/api', () => ({ spreadPOSDiscounts: vi.fn(), listOrdersOffTotal: vi.fn() }))
import * as api from '../../oms/orderChecks/api'
import { POSDiscountRepairPanel } from '../settings/POSDiscountRepairPanel'

const order = (over: Partial<POSDiscountOrder>): POSDiscountOrder => ({
  order_id: 'o1', number: 'T-101', currency_code: 'EUR', status: 'repairable', total_minor_units: 900,
  discount_total_minor_units: 100, lines_before_minor_units: 1000, lines_after_minor_units: 900,
  lines: [{ line_id: 'l1', name: 'Tea', total_before_minor_units: 1000, total_after_minor_units: 900,
    total_tax_before_minor_units: 83, total_tax_after_minor_units: 74, total_includes_tax: true }],
  ...over,
})
const dryRun: POSDiscountBatch = {
  applied: false, processed: 3, errors: [], next_cursor: 'o3',
  orders: [order({})],
  skipped: [order({ order_id: 'o2', number: 'T-102', status: 'invoiced', lines: [] }), order({ order_id: 'o3', number: 'T-103', status: 'posted', lines: [] })],
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.spreadPOSDiscounts).mockResolvedValue(dryRun)
})

describe('POSDiscountRepairPanel', () => {
  it('checks without changing anything and lists invoiced and booked orders apart', async () => {
    renderAt(<POSDiscountRepairPanel token="t" />, '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Check orders' }))

    expect(api.spreadPOSDiscounts).toHaveBeenCalledWith('t', null, false)
    expect(await screen.findByRole('status')).toHaveTextContent('1 of 3 orders in this batch would change. 2 left alone.')
    const rows = screen.getAllByRole('row')
    expect(rows[1]).toHaveTextContent('Discount comes off the lines')
    expect(rows[1]).toHaveTextContent('Tea: €10.00 → €9.00 (VAT €0.83 → €0.74)')
    expect(rows[2]).toHaveTextContent('Left alone: invoiced')
    expect(rows[3]).toHaveTextContent('Left alone: its invoice is in the books')
    expect(screen.getByRole('link', { name: 'Orders that don’t add up' })).toHaveAttribute('href', '/settings/bookkeeping/orders-off-total')
  })

  it('repairs the batch shown only after the shop confirms', async () => {
    vi.mocked(api.spreadPOSDiscounts).mockResolvedValueOnce(dryRun).mockResolvedValueOnce({ ...dryRun, applied: true, orders: [order({ status: 'repaired' })] })
    renderAt(<POSDiscountRepairPanel token="t" />, '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Check orders' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Repair 1 order' }))

    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('The order total stays the same and no stock moves.')
    expect(api.spreadPOSDiscounts).toHaveBeenCalledTimes(1)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Repair 1 order' }))

    await waitFor(() => expect(api.spreadPOSDiscounts).toHaveBeenLastCalledWith('t', null, true))
    expect(await screen.findByRole('status')).toHaveTextContent('1 order repaired.')
    expect(screen.queryByRole('button', { name: /^Repair/ })).not.toBeInTheDocument()
  })

  it('goes on to the next batch, again as a check', async () => {
    renderAt(<POSDiscountRepairPanel token="t" />, '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Check orders' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Next batch' }))
    await waitFor(() => expect(api.spreadPOSDiscounts).toHaveBeenLastCalledWith('t', 'o3', false))
  })
})
