// @vitest-environment jsdom
import { pickFrom } from '../../test/searchSelect'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import { creditNote, invoice, issued } from './fixtures'

vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', trading_name: '', address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' }, chamber_of_commerce: '12345678', vat_number: 'NL123456782B01', iban: 'NL91ABNA0417164300' })) }))
vi.mock('../../customers/api', async importOriginal => ({ ...await importOriginal<object>(), getCustomer: vi.fn(async () => ({ id: 'cust-1', billing: {} })) }))
vi.mock('../api', () => ({ createInvoice: vi.fn(), updateInvoice: vi.fn(), deleteInvoice: vi.fn(), issueInvoice: vi.fn(), previewInvoicePayment: vi.fn(async () => ({ text: '', reference: '', provisional: true, workflow_id: null, workflow_name: 'Standard', language: 'en', template: '', editable: true, says_paid: false })) }))
vi.mock('../../workflows/api', () => ({ listWorkflows: vi.fn(async () => [
  { id: 'wf-1', name: 'Standard', is_default: true, payment_term_days: 14, payment_texts: {}, standard_payment_texts: {}, created_at: '', updated_at: '' },
  { id: 'wf-2', name: 'Trade', is_default: false, payment_term_days: 60, payment_texts: {}, standard_payment_texts: {}, created_at: '', updated_at: '' },
]) }))
vi.mock('../../bookkeeping/api', () => ({
  listVatCodes: vi.fn().mockResolvedValue([
    { id: 'v21', key: 'sales_high', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: ['1a'], active: true, position: 0 },
    { id: 'v9', key: 'sales_low', name: '9% VAT', kind: 'sales', rate_basis_points: 900, boxes: ['1b'], active: true, position: 1 },
    { id: 'p21', key: 'purchase_high', name: '21% VAT', kind: 'purchase', rate_basis_points: 2100, boxes: ['5b'], active: true, position: 7 },
  ]),
}))
vi.mock('../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings: { default_currency: 'EUR' } }) }))
vi.mock('../../search/api', () => ({ globalSearch: vi.fn() }))

vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setInvoiceSender: vi.fn(), setQuoteSender: vi.fn(), setSalesOrderSender: vi.fn(), setWorkflowSender: vi.fn() }))
import * as api from '../api'
import { InvoiceEditor } from '../InvoiceEditor'

const props = () => ({ token: 't', onSaved: vi.fn(), onIssued: vi.fn(), onDeleted: vi.fn(), onClose: vi.fn() })

beforeEach(() => vi.clearAllMocks())

describe('InvoiceEditor', () => {
  it('draws the draft as a sheet: bill-to, number, dates, language, lines, totals and notes', async () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice()} /></MemoryRouter>)

    const sheet = screen.getByRole('article', { name: 'Invoice' })
    expect(within(sheet).getByText('Set when issued')).toBeInTheDocument()
    expect(within(sheet).getByLabelText('Invoice date')).toBeInTheDocument()
    expect(within(sheet).getByLabelText('Description 1')).toHaveValue('Coffee beans')
    expect(within(sheet).getByText('Total')).toBeInTheDocument()
    expect(within(sheet).getByLabelText('Notes on the invoice')).toBeInTheDocument()
    expect(within(sheet).getByLabelText('Language')).toBeInTheDocument()
    expect(within(sheet).getByRole('checkbox', { name: 'Prices include VAT' })).toBeInTheDocument()
  })

  it('shows the payment text under a new invoice at once, with the reference it would be issued with', async () => {
    vi.mocked(api.previewInvoicePayment).mockResolvedValue({ text: 'Please pay €0.00 by 15-12-2026, mentioning RF63 2026 0007.', reference: 'RF6320260007', provisional: true, workflow_id: null, workflow_name: 'Standard', language: 'en', template: '', editable: true, says_paid: false })
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={null} /></MemoryRouter>)

    const sheet = screen.getByRole('article', { name: 'Invoice' })
    expect(await within(sheet).findByTestId('payment-text')).toHaveTextContent('mentioning RF63 2026 0007.')
    expect(within(sheet).getByText('The number and payment reference are final when the invoice is issued.')).toBeInTheDocument()
    expect(api.createInvoice).not.toHaveBeenCalled()
  })

  it('shows the payment text under the draft and follows another workflow, taking its term', async () => {
    vi.mocked(api.previewInvoicePayment).mockResolvedValue({ text: 'Please pay €30.25 by 10-12-2026, mentioning RF63 2026 0007.', reference: 'RF6320260007', provisional: true, workflow_id: 'wf-1', workflow_name: 'Standard', language: 'en', template: '', editable: true, says_paid: false })
    vi.mocked(api.updateInvoice).mockResolvedValue({ ...invoice(), workflow_id: 'wf-2', payment_term_days: 60, updated_at: 'later' })
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice()} /></MemoryRouter>)

    const sheet = screen.getByRole('article', { name: 'Invoice' })
    expect(await within(sheet).findByTestId('payment-text')).toHaveTextContent('Please pay €30.25 by 10-12-2026, mentioning RF63 2026 0007.')
    const picker = screen.getByRole('combobox', { name: 'Workflow' })
    await waitFor(() => expect(within(picker).getByRole('option', { name: 'Trade' })).toBeInTheDocument())
    expect(within(picker).getByRole('option', { name: 'Default (Standard)' })).toBeInTheDocument()
    await userEvent.selectOptions(picker, 'wf-2')

    await waitFor(() => expect(api.updateInvoice).toHaveBeenCalled(), { timeout: 3000 })
    expect(vi.mocked(api.updateInvoice).mock.calls[0][2]).toMatchObject({ workflow_id: 'wf-2', payment_term_days: null })
    await waitFor(() => expect(vi.mocked(api.previewInvoicePayment).mock.lastCall?.[1]).toMatchObject({ workflow_id: 'wf-2' }))
    const term = screen.getByLabelText('Payment term (days)')
    expect(term).toHaveValue('')
    expect(term).toHaveAttribute('placeholder', '60')
  })

  it('works out line amounts and totals as you type, offering only sales VAT codes', async () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={null} /></MemoryRouter>)
    await userEvent.type(screen.getByLabelText('Description 1'), 'Grinder')
    await userEvent.clear(screen.getByLabelText('Quantity 1'))
    await userEvent.type(screen.getByLabelText('Quantity 1'), '1,5')
    await userEvent.type(screen.getByLabelText('Unit price 1'), '10')
    await pickFrom('VAT 1', '21% VAT')

    const totals = screen.getByText('Total').closest('dl')!
    expect(within(totals).getByText('€15.00')).toBeInTheDocument()
    expect(within(totals).getByText('€3.15')).toBeInTheDocument()
    expect(within(totals).getByText('€18.15')).toBeInTheDocument()
  })

  it('creates a draft for someone without a customer', async () => {
    const p = props()
    vi.mocked(api.createInvoice).mockResolvedValue(invoice())
    render(<MemoryRouter><InvoiceEditor {...p} invoice={null} /></MemoryRouter>)

    await userEvent.type(screen.getByLabelText('Name'), 'Jan Voorbeeld')
    await userEvent.type(screen.getByLabelText('Description 1'), 'Coffee beans')
    await userEvent.type(screen.getByLabelText('Unit price 1'), '12,50')

    await waitFor(() => expect(api.createInvoice).toHaveBeenCalled(), { timeout: 3000 })
    expect(api.createInvoice).toHaveBeenCalledTimes(1)
    const input = vi.mocked(api.createInvoice).mock.calls[0][1]
    expect(input).toMatchObject({
      customer_id: null, bill_to: expect.objectContaining({ name: 'Jan Voorbeeld' }), payment_term_days: null, issue_date: null,
      lines: [{ description: 'Coffee beans', quantity_milli: 1000, unit_price_minor: 1250, vat_code_id: null }],
    })
    expect(p.onSaved).toHaveBeenCalled()
    await waitFor(() => expect(screen.getByTestId('save-status')).toHaveTextContent('Draft saved'))
  })

  it('opening a draft saves nothing', async () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice()} /></MemoryRouter>)

    await new Promise(r => setTimeout(r, 1200))

    expect(api.updateInvoice).not.toHaveBeenCalled()
  })

  it('offers a line to type in on a draft without lines', () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice({ lines: [] })} /></MemoryRouter>)

    expect(screen.getByLabelText('Description 1')).toHaveValue('')
  })

  it('keeps a draft with a bad number on screen and marks the field', async () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice()} /></MemoryRouter>)

    await userEvent.clear(screen.getByLabelText('Quantity 1'))
    await userEvent.type(screen.getByLabelText('Quantity 1'), 'abc')

    expect(screen.getByLabelText('Quantity 1')).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByTestId('save-status')).toHaveTextContent('A number is not right yet')
    await new Promise(r => setTimeout(r, 1200))
    expect(api.updateInvoice).not.toHaveBeenCalled()
  })

  it('issues: saves first, then issues after asking', async () => {
    const p = props()
    vi.mocked(api.updateInvoice).mockResolvedValue(invoice())
    vi.mocked(api.issueInvoice).mockResolvedValue(issued())
    render(<MemoryRouter><InvoiceEditor {...p} invoice={invoice()} /></MemoryRouter>)
    await userEvent.type(screen.getByLabelText('Customer reference'), 'PO-1')

    await userEvent.click(screen.getByRole('button', { name: 'Issue invoice' }))
    await acceptConfirm()

    await waitFor(() => expect(api.issueInvoice).toHaveBeenCalledWith('t', 'inv-1'))
    expect(vi.mocked(api.updateInvoice).mock.invocationCallOrder[0]).toBeLessThan(vi.mocked(api.issueInvoice).mock.invocationCallOrder[0])
    expect(p.onIssued).toHaveBeenCalledWith(issued())
  })

  it('shows why a draft cannot be issued', async () => {
    vi.mocked(api.updateInvoice).mockResolvedValue(invoice())
    vi.mocked(api.issueInvoice).mockRejectedValue(Object.assign(new Error('x'), { code: 'INVOICE_LINE_VAT_MISSING' }))
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Issue invoice' }))
    await acceptConfirm()

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('deletes a draft after asking', async () => {
    const p = props()
    vi.mocked(api.deleteInvoice).mockResolvedValue()
    render(<MemoryRouter><InvoiceEditor {...p} invoice={invoice()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Delete draft/ }))
    await acceptConfirm()

    await waitFor(() => expect(p.onDeleted).toHaveBeenCalled())
    expect(api.deleteInvoice).toHaveBeenCalledWith('t', 'inv-1')
  })

  it('edits a credit note draft: addressed as the credited invoice, issued as a credit note', async () => {
    const draft = { ...creditNote(), status: 'draft' as const, number: '', customer_id: 'cust-1' }
    vi.mocked(api.updateInvoice).mockResolvedValue(draft)
    vi.mocked(api.issueInvoice).mockResolvedValue(creditNote())
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={draft} /></MemoryRouter>)

    expect(screen.getByRole('heading', { name: 'Draft credit note' })).toBeInTheDocument()
    expect(screen.getByText(/Credits invoice 2026-0001/)).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Customer' })).not.toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'Bill to' })).getByText('Jan Voorbeeld')).toBeInTheDocument()
    expect(screen.queryByLabelText('Payment term (days)')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Quantity 1')).toHaveValue('-2')

    await userEvent.click(screen.getByRole('button', { name: 'Issue credit note' }))
    await acceptConfirm()

    await waitFor(() => expect(api.issueInvoice).toHaveBeenCalledWith('t', 'cn-1'))
  })
})

describe('an empty price', () => {
  it('reads as nothing yet, not as a wrong number', async () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={null} /></MemoryRouter>)

    expect(within(screen.getByTestId('invoice-line-1')).queryByText('Not a number')).not.toBeInTheDocument()
  })
})

describe('InvoiceEditor, a refund of the order (#295)', () => {
  it('asks to check the lines of an edited draft a refund was not applied to', () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={{ ...invoice(), sales_order_id: 'so-1', lines_edited: true, refund_review: true }} /></MemoryRouter>)

    const notice = screen.getByText(/An item of this order was refunded after its lines were edited by hand/).closest('p')!
    expect(notice).toHaveAttribute('role', 'status')
    expect(within(notice).getByRole('link', { name: 'See the refunds on the order' })).toHaveAttribute('href', '/sales-orders/so-1')
  })

  it('says nothing when there is no refund to check', () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={{ ...invoice(), sales_order_id: 'so-1' }} /></MemoryRouter>)
    expect(screen.queryByText(/was refunded after its lines were edited/)).toBeNull()
  })
})
