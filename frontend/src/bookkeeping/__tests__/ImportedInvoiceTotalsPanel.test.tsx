// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import type { InvoiceTotalCase, InvoiceTotals } from '../../mbimport/types'

vi.mock('../../mbimport/api', () => ({
  checkInvoiceTotals: vi.fn(), applyInvoiceTotals: vi.fn(), typeInvoiceTotal: vi.fn(), MAX_TOTALS_APPLY: 500,
}))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../invoices/api', () => ({ getInvoice: vi.fn(() => new Promise(() => {})) }))
import * as api from '../../mbimport/api'
import { ImportedInvoiceTotalsPanel } from '../settings/ImportedInvoiceTotalsPanel'

// A made-up invoice imported as 5.44 that Moneybird charged 5.45, paid 5.45.
const totalCase = (over: Partial<InvoiceTotalCase>): InvoiceTotalCase => ({
  invoice_id: 'inv-1', number: 'MB-0001', currency: 'EUR', status: 'correct',
  before_gross_minor: 544, before_net_minor: 499, before_vat_minor: 45,
  right_gross_minor: 545, right_net_minor: 500, right_vat_minor: 45,
  difference_minor: 1, net_difference_minor: 1, vat_difference_minor: 0, paid_minor: 545,
  state: 'refund_due', state_after: 'paid', balance_after_minor: 0, vat_rates: [900], applied: false, error: '', ...over,
})
const unknown = { right_gross_minor: null, right_net_minor: null, right_vat_minor: null, difference_minor: 0, net_difference_minor: 0,
  vat_difference_minor: 0, state_after: '' as const }
const page = (over: Partial<InvoiceTotals>): InvoiceTotals => ({ connected: true, checked: 0, total: 3, next_cursor: '', cases: [], ...over })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.checkInvoiceTotals)
    .mockResolvedValueOnce(page({ checked: 2, next_cursor: 'inv-2', cases: [totalCase({})] }))
    .mockResolvedValueOnce(page({ checked: 1, cases: [
      totalCase({ invoice_id: 'inv-3', number: 'MB-0003', status: 'filed' }),
      totalCase({ invoice_id: 'inv-4', number: 'MB-0004', status: 'not_found', ...unknown }),
    ] }))
})

async function checkAll() {
  renderAt(<ImportedInvoiceTotalsPanel token="t" />, '/settings/bookkeeping')
  await userEvent.click(screen.getByRole('button', { name: 'Check imported invoices' }))
  return screen.findByRole('status')
}

describe('ImportedInvoiceTotalsPanel', () => {
  it('reads every page and lists what differs, changing nothing', async () => {
    expect(await checkAll()).toHaveTextContent('3 of 3 imported invoices differ, or may differ, from Moneybird.')
    expect(api.checkInvoiceTotals).toHaveBeenNthCalledWith(1, 't', '')
    expect(api.checkInvoiceTotals).toHaveBeenNthCalledWith(2, 't', 'inv-2')
    const rows = screen.getAllByRole('row')
    expect(rows[1]).toHaveTextContent('MB-0001')
    expect(rows[1]).toHaveTextContent('Will be corrected')
    expect(rows[1]).toHaveTextContent('paid too much')
    expect(rows[2]).toHaveTextContent('Closed year or filed VAT period: your decision')
    expect(rows[3]).toHaveTextContent('Not found in Moneybird')
    expect(within(rows[3]).getByRole('button', { name: 'Type total' })).toBeInTheDocument()
    expect(within(rows[1]).queryByRole('button', { name: 'Type total' })).not.toBeInTheDocument()
    await expectHoverCard(within(rows[1]).getByRole('link', { name: 'MB-0001' }), '/invoices/inv-1')
    expect(api.applyInvoiceTotals).not.toHaveBeenCalled()
  })

  it('corrects only the invoices Moneybird gives the amounts of, after the shop confirms', async () => {
    vi.mocked(api.applyInvoiceTotals).mockResolvedValue(page({ checked: 1, cases: [totalCase({ applied: true, state: 'paid' })] }))
    await checkAll()
    await userEvent.click(screen.getByRole('button', { name: 'Correct 1 invoice' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('no credit note is made and nothing is sent')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Correct 1 invoice' }))
    await waitFor(() => expect(api.applyInvoiceTotals).toHaveBeenCalledWith('t', ['inv-1']))
    expect(await screen.findByRole('status')).toHaveTextContent('1 invoice corrected.')
    expect(screen.getAllByRole('row')[1]).toHaveTextContent(/Corrected to/)
    expect(screen.queryByRole('button', { name: /Correct \d/ })).not.toBeInTheDocument()
  })

  it('says when nothing differs', async () => {
    vi.mocked(api.checkInvoiceTotals).mockReset().mockResolvedValue(page({ checked: 3 }))
    expect(await checkAll()).toHaveTextContent('None of the 3 imported invoices differs from Moneybird.')
  })

  it('says when Moneybird is not connected', async () => {
    vi.mocked(api.checkInvoiceTotals).mockReset().mockResolvedValue(page({ connected: false, checked: 3,
      cases: [totalCase({ status: 'not_connected', ...unknown })] }))
    await checkAll()
    expect(screen.getByText(/Moneybird is not connected/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Correct \d/ })).not.toBeInTheDocument()
  })

  it('shows why the check failed', async () => {
    vi.mocked(api.checkInvoiceTotals).mockReset().mockRejectedValue(new Error('offline'))
    renderAt(<ImportedInvoiceTotalsPanel token="t" />, '/settings/bookkeeping')
    await userEvent.click(screen.getByRole('button', { name: 'Check imported invoices' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(/offline|could not run/)
  })
})

describe('TypedTotalDialog', () => {
  it('takes the total from the PDF for an invoice Moneybird cannot give', async () => {
    vi.mocked(api.typeInvoiceTotal).mockResolvedValue(totalCase({ invoice_id: 'inv-4', number: 'MB-0004', status: 'not_found', applied: true }))
    await checkAll()
    await userEvent.click(within(screen.getAllByRole('row')[3]).getByRole('button', { name: 'Type total' }))
    const dialog = await screen.findByRole('dialog', { name: 'Right total of MB-0004' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Correct' }))
    expect(within(dialog).getByRole('alert')).toHaveTextContent('Type an amount, such as 5.45.')
    await userEvent.type(within(dialog).getByLabelText('Total incl. VAT'), '5.45')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Correct' }))
    await waitFor(() => expect(api.typeInvoiceTotal).toHaveBeenCalledWith('t', 'inv-4', { gross_minor: 545 }))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Right total of MB-0004' })).not.toBeInTheDocument())
    expect(screen.getAllByRole('row')[3]).toHaveTextContent(/Corrected to/)
  })

  it('asks the total of each VAT rate when the invoice has more than one', async () => {
    vi.mocked(api.checkInvoiceTotals).mockReset().mockResolvedValue(page({ checked: 1, connected: false,
      cases: [totalCase({ status: 'not_connected', vat_rates: [900, 2100], ...unknown })] }))
    vi.mocked(api.typeInvoiceTotal).mockRejectedValue(new Error('refused'))
    await checkAll()
    await userEvent.click(screen.getByRole('button', { name: 'Type total' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Total at 9% incl. VAT'), '5.45')
    await userEvent.type(within(dialog).getByLabelText('Total at 21% incl. VAT'), '12.10')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Correct' }))
    await waitFor(() => expect(api.typeInvoiceTotal).toHaveBeenCalledWith('t', 'inv-1', {
      gross_minor: 1755, rates: [{ vat_rate_basis_points: 900, gross_minor: 545 }, { vat_rate_basis_points: 2100, gross_minor: 1210 }],
    }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(/refused|could not run/)
  })
})
