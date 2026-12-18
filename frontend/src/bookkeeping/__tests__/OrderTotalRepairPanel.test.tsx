// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { OrderTotalRepair, OrderTotalRepairCase } from '../../invoices/types'

vi.mock('../../invoices/api', () => ({ getOrderTotalRepair: vi.fn(), applyOrderTotalRepair: vi.fn() }))
import * as api from '../../invoices/api'
import { OrderTotalRepairPanel } from '../settings/OrderTotalRepairPanel'

const repairCase = (over: Partial<OrderTotalRepairCase>): OrderTotalRepairCase => ({
  reason: 'total', invoice_id: 'inv-1', invoice_number: '2026-0042', sales_order_id: 'order-1', order_number: '1001', currency: 'EUR',
  order_total_minor: 7724, invoice_total_minor: 7725, difference_minor: 1, paid_minor: 7724, sent: false, period_filed: false,
  action: 'correct_in_place', skip_reason: '', applied: false, total_after_minor: 0, credit_note_id: '', credit_note_number: '',
  new_invoice_id: '', new_invoice_number: '', error: '', ...over,
})
const dryRun: OrderTotalRepair = {
  checked: 40, cases: [
    repairCase({}),
    repairCase({ invoice_id: 'inv-2', invoice_number: '2026-0043', sent: true, action: 'credit_and_reissue' }),
    repairCase({ invoice_id: 'inv-3', invoice_number: '2026-0044', action: '', skip_reason: 'edited_by_hand' }),
  ],
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getOrderTotalRepair).mockResolvedValue(dryRun)
})

describe('OrderTotalRepairPanel', () => {
  it('lists what the repair would do and changes nothing', async () => {
    renderAt(<OrderTotalRepairPanel token="t" />, '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Check invoices' }))
    expect(await screen.findByRole('status')).toHaveTextContent('3 of 40 invoices made from an order differ from their order.')
    const rows = screen.getAllByRole('row')
    expect(rows[1]).toHaveTextContent('Correct in place')
    expect(rows[2]).toHaveTextContent('Credit and issue again')
    expect(rows[2]).toHaveTextContent('Sent')
    expect(rows[3]).toHaveTextContent('Left alone: changed by hand')
    expect(rows[1]).not.toHaveTextContent('Wrong VAT code')
    expect(api.applyOrderTotalRepair).not.toHaveBeenCalled()
  })

  it('says when the total is right but a VAT code is not', async () => {
    vi.mocked(api.getOrderTotalRepair).mockResolvedValue({ checked: 40, cases: [
      repairCase({ reason: 'vat_code', order_total_minor: 5, invoice_total_minor: 5, difference_minor: 0, paid_minor: 5 }),
    ] })
    renderAt(<OrderTotalRepairPanel token="t" />, '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Check invoices' }))
    const rows = await screen.findAllByRole('row')
    expect(rows[1]).toHaveTextContent('Wrong VAT code')
    expect(rows[1]).toHaveTextContent('Correct in place')
  })

  it('repairs the invoices it can after the shop confirms', async () => {
    vi.mocked(api.applyOrderTotalRepair).mockResolvedValue({
      checked: 40, cases: [
        repairCase({ applied: true, total_after_minor: 7724 }),
        repairCase({ invoice_id: 'inv-2', invoice_number: '2026-0043', sent: true, action: 'credit_and_reissue', applied: true,
          credit_note_number: '2026-0050', new_invoice_number: '2026-0051' }),
      ],
    })
    renderAt(<OrderTotalRepairPanel token="t" />, '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Check invoices' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Repair 2 invoices' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('1 will be corrected in place.')
    expect(dialog).toHaveTextContent('1 was sent or is in a filed period')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Repair 2 invoices' }))
    await waitFor(() => expect(api.applyOrderTotalRepair).toHaveBeenCalledWith('t', ['inv-1', 'inv-2']))
    expect(await screen.findByRole('status')).toHaveTextContent('2 invoices repaired.')
    expect(screen.getByText('Credited by 2026-0050, issued again as 2026-0051')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Repair/ })).not.toBeInTheDocument()
  })
})
