// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import { renderAt } from '../../test/renderAt'
import { creditNote, issued } from './fixtures'

vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', trading_name: '', address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' }, chamber_of_commerce: '12345678', vat_number: 'NL123456782B01', iban: 'NL91ABNA0417164300' })) }))
vi.mock('../../customers/api', async importOriginal => ({ ...await importOriginal<object>(), getCustomer: vi.fn(async () => ({ id: 'cust-1', billing: {} })) }))
vi.mock('../api', () => ({ listInvoiceReminders: vi.fn(async () => []), sendInvoiceReminder: vi.fn(), recordPayment: vi.fn(), deletePayment: vi.fn(), creditInvoice: vi.fn(), invoicePdf: vi.fn(), sendInvoice: vi.fn(), externalOriginal: vi.fn(), invoicePayment: vi.fn(async () => ({ text: 'Please pay €30.25 by 11-12-2026, mentioning RF31 2026 0001.', reference: 'RF3120260001', workflow_id: 'wf-1', workflow_name: 'Standard' })) }))
vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { InvoiceView } from '../InvoiceView'
import type { Invoice } from '../types'

const props = () => ({ token: 't', onChange: vi.fn(), onOpen: vi.fn(), onClose: vi.fn() })

beforeEach(() => {
  vi.clearAllMocks()
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-11-26T10:00:00Z'))
})

function paidPart(): Invoice {
  return {
    ...issued(),
    payments: [{ id: 'pay-1', paid_on: '2026-11-20', amount_minor: 1000, note: 'transfer', created_at: '2026-11-20T10:00:00Z' }],
    settlement: { credited_minor: 0, paid_minor: 1000, balance_minor: 1725, state: 'overdue' },
    overdue: true,
  }
}

describe('InvoiceView reminders', () => {
  beforeEach(() => { vi.mocked(api.listInvoiceReminders).mockResolvedValue([]) })

  it('sends a payment reminder by hand while overdue, and lists those sent', async () => {
    vi.mocked(api.listInvoiceReminders).mockResolvedValue([{ id: 'rem-1', number: 1, sent_at: '2026-11-20T06:00:00Z', manual: false }])
    vi.mocked(api.sendInvoiceReminder).mockResolvedValue({ id: 'rem-2', number: 2, sent_at: '2026-11-26T10:00:00Z', manual: true })
    renderAt(<InvoiceView {...props()} invoice={paidPart()} />, '/invoices/inv-1')

    const card = await screen.findByRole('region', { name: 'Payment reminders' })
    expect(card).toHaveTextContent('Reminder 1 sent on 20/11/2026')
    await userEvent.click(within(card).getByRole('button', { name: 'Send reminder' }))

    expect(api.sendInvoiceReminder).toHaveBeenCalledWith('t', 'inv-1')
    expect(await within(card).findByText(/Reminder 2 sent on 26\/11\/2026/)).toHaveTextContent('(by hand)')
  })

  it('says why a reminder could not go', async () => {
    vi.mocked(api.sendInvoiceReminder).mockRejectedValue(new CodedApiError('INVOICE_NO_REMINDER_EMAIL', 'no address'))
    renderAt(<InvoiceView {...props()} invoice={paidPart()} />, '/invoices/inv-1')

    await userEvent.click(within(await screen.findByRole('region', { name: 'Payment reminders' })).getByRole('button', { name: 'Send reminder' }))

    expect(await screen.findByText(/There is no email address to send the reminder to/)).toBeInTheDocument()
  })

  it('offers no reminder for an invoice that is not late and has none', async () => {
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/inv-1')

    await waitFor(() => expect(api.listInvoiceReminders).toHaveBeenCalled())
    expect(screen.queryByRole('region', { name: 'Payment reminders' })).not.toBeInTheDocument()
  })
})

describe('InvoiceView', () => {
  it('shows the invoice on its sheet and its payments beside it', () => {
    renderAt(<InvoiceView {...props()} invoice={paidPart()} />, '/invoices/inv-1')

    const sheet = screen.getByRole('article', { name: 'Invoice' })
    expect(within(sheet).getByRole('heading', { name: 'Invoice 2026-0001' })).toBeInTheDocument()
    expect(within(sheet).getByText('Coffee beans')).toBeInTheDocument()
    expect(within(screen.getByRole('complementary')).getByRole('region', { name: 'Payments' })).toBeInTheDocument()
  })

  it('ends the sheet with its payment text, as the PDF prints it', async () => {
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/inv-1')

    const sheet = screen.getByRole('article', { name: 'Invoice' })
    expect(await within(sheet).findByTestId('payment-text')).toHaveTextContent('mentioning RF31 2026 0001.')
    expect(within(sheet).getByRole('link', { name: 'Edit in workflow Standard' })).toHaveAttribute('href', '/settings/workflows/wf-1')
    expect(api.invoicePayment).toHaveBeenCalledWith('t', issued().id)
  })

  it('shows an issued invoice as sent, without editing its lines', () => {
    renderAt(<InvoiceView {...props()} invoice={{ ...issued(), overdue: true, sales_order_id: 'order-1', reference: 'CO-1042' }} />, '/invoices/inv-1')

    expect(screen.getByRole('heading', { level: 1, name: /Invoice 2026-0001/ })).toBeInTheDocument()
    expect(screen.getByText('Jan Voorbeeld')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'CO-1042' })).toHaveAttribute('href', '/sales-orders/order-1')
    expect(screen.queryByRole('button', { name: /Issue|Save/ })).not.toBeInTheDocument()
  })

  it('shows what is paid and what is left', () => {
    renderAt(<InvoiceView {...props()} invoice={paidPart()} />, '/invoices/inv-1')

    const payments = screen.getByRole('region', { name: 'Payments' })
    expect(within(payments).getByText('transfer')).toBeInTheDocument()
    const summary = within(payments).getByText('Still to pay').closest('dl')!
    expect(within(summary).getByText('€17.25')).toBeInTheDocument()
    expect(within(summary).getByText('€10.00')).toBeInTheDocument()
    expect(screen.getAllByText('Overdue').length).toBeGreaterThan(0)
  })

  it('records a payment, offering what is left on today', async () => {
    const after = { ...paidPart(), settlement: { credited_minor: 0, paid_minor: 2725, balance_minor: 0, state: 'paid' as const } }
    vi.mocked(api.recordPayment).mockResolvedValue(after)
    const p = props()
    renderAt(<InvoiceView {...p} invoice={paidPart()} />, '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Record payment' }))
    expect(screen.getByLabelText('Amount')).toHaveValue('17.25')
    expect(screen.getByLabelText('Paid on')).toHaveValue('2026-11-26')
    await userEvent.type(screen.getByLabelText('Note'), 'second part')
    await userEvent.click(screen.getByRole('button', { name: 'Save payment' }))

    await waitFor(() => expect(api.recordPayment).toHaveBeenCalledWith('t', 'inv-1', { paid_on: '2026-11-26', amount_minor: 1725, note: 'second part' }))
    expect(p.onChange).toHaveBeenCalledWith(after)
  })

  it('refuses an amount that is not a number', async () => {
    renderAt(<InvoiceView {...props()} invoice={paidPart()} />, '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Record payment' }))
    await userEvent.clear(screen.getByLabelText('Amount'))
    await userEvent.type(screen.getByLabelText('Amount'), 'abc')
    await userEvent.click(screen.getByRole('button', { name: 'Save payment' }))

    expect(screen.getByLabelText('Amount')).toHaveAttribute('aria-invalid', 'true')
    expect(api.recordPayment).not.toHaveBeenCalled()
  })

  it('removes a payment after asking', async () => {
    vi.mocked(api.deletePayment).mockResolvedValue(issued())
    const p = props()
    renderAt(<InvoiceView {...p} invoice={paidPart()} />, '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: /Remove payment/ }))
    await acceptConfirm()

    await waitFor(() => expect(api.deletePayment).toHaveBeenCalledWith('t', 'inv-1', 'pay-1'))
    expect(p.onChange).toHaveBeenCalled()
  })

  it('drafts a credit note and opens it', async () => {
    vi.mocked(api.creditInvoice).mockResolvedValue({ ...creditNote(), id: 'cn-9', status: 'draft', number: '' })
    const p = props()
    renderAt(<InvoiceView {...p} invoice={issued()} />, '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Credit invoice' }))

    await waitFor(() => expect(api.creditInvoice).toHaveBeenCalledWith('t', 'inv-1'))
    expect(p.onOpen).toHaveBeenCalledWith('cn-9')
  })

  it('lists the credit notes and offers no new one when fully credited', () => {
    const inv: Invoice = {
      ...issued(),
      credit_notes: [{ id: 'cn-1', number: '2026-0002', issue_date: '2026-11-20', gross_minor: -2725 }],
      settlement: { credited_minor: -2725, paid_minor: 0, balance_minor: 0, state: 'paid' },
    }
    renderAt(<InvoiceView {...props()} invoice={inv} />, '/invoices/inv-1')

    expect(screen.getByRole('link', { name: /2026-0002/ })).toHaveAttribute('href', '/invoices/cn-1')
    expect(screen.queryByRole('button', { name: 'Credit invoice' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Record payment' })).not.toBeInTheDocument()
  })

  it('offers a refund when more was paid than is owed', async () => {
    const inv: Invoice = { ...issued(), settlement: { credited_minor: -2725, paid_minor: 2725, balance_minor: -2725, state: 'refund_due' } }
    renderAt(<InvoiceView {...props()} invoice={inv} />, '/invoices/inv-1')

    expect(screen.getByText('To pay back')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Record refund' }))
    expect(screen.getByLabelText('Amount')).toHaveValue('-27.25')
  })

  it('shows a credit note with the invoice it credits and no payments', () => {
    renderAt(<InvoiceView {...props()} invoice={creditNote()} />, '/invoices/cn-1')

    expect(screen.getByRole('heading', { level: 1, name: /Credit note 2026-0002/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '2026-0001' })).toHaveAttribute('href', '/invoices/inv-1')
    expect(screen.queryByRole('region', { name: 'Payments' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Credit invoice' })).not.toBeInTheDocument()
  })
})

describe('InvoiceView documents', () => {
  it('sends the invoice by email, the text in the invoice language', async () => {
    vi.mocked(api.sendInvoice).mockResolvedValue()
    const inv = { ...issued(), language: 'nl' as const, bill_to: { ...issued().bill_to, name: 'Jan Voorbeeld', email: 'jan@example.com' } }
    renderAt(<InvoiceView {...props()} invoice={inv} />, '/invoices/:id', `/invoices/${inv.id}`)

    await userEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    const dialog = await screen.findByRole('dialog', { name: 'Send by email' })
    expect(within(dialog).getByLabelText('To')).toHaveValue('jan@example.com')
    await waitFor(() => expect(within(dialog).getByLabelText('Subject')).toHaveValue(`Factuur ${inv.number} van Example Shop B.V.`))
    const message = (within(dialog).getByLabelText('Message') as HTMLTextAreaElement).value
    expect(message).toContain('Beste Jan Voorbeeld,')
    expect(message).toContain('In de bijlage vind je factuur')

    await userEvent.click(within(dialog).getByRole('button', { name: 'Send' }))

    await waitFor(() => expect(api.sendInvoice).toHaveBeenCalledWith('t', inv.id, expect.objectContaining({ to: 'jan@example.com' })))
    expect(await screen.findByText('Sent to jan@example.com')).toBeInTheDocument()
  })

  it('shows why the email could not go', async () => {
    vi.mocked(api.sendInvoice).mockRejectedValue(new CodedApiError('DOCUMENT_NO_EMAIL', 'x'))
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.clear(within(dialog).getByLabelText('To'))
    await userEvent.type(within(dialog).getByLabelText('To'), 'jan@example.com')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Send' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Connect an email account in Settings → Integrations first.')
  })

  it('shows an external invoice with its original, without printing, sending, crediting or a layout', async () => {
    vi.mocked(api.externalOriginal).mockResolvedValue(new Blob(['%PDF-1.4'], { type: 'application/pdf' }))
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign })
    URL.createObjectURL = vi.fn(() => 'blob:original')
    renderAt(<InvoiceView {...props()} invoice={{ ...issued(), external: true, number: 'OLD-17', file_name: 'factuur.pdf' }} />, '/invoices/inv-1')

    expect(screen.getByRole('heading', { level: 1, name: /External invoice OLD-17/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'PDF' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Send by email' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Credit invoice' })).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Layout' })).not.toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Payments' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Edit' })).toHaveAttribute('href', '/invoices/external/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Open original' }))
    await waitFor(() => expect(api.externalOriginal).toHaveBeenCalledWith('t', 'inv-1'))
    open.mockRestore()
    vi.unstubAllGlobals()
  })

  it('locks an external invoice once it has payments', () => {
    renderAt(<InvoiceView {...props()} invoice={{ ...paidPart(), external: true, number: 'OLD-17' }} />, '/invoices/inv-1')

    expect(screen.queryByRole('link', { name: 'Edit' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Open original' })).not.toBeInTheDocument()
    expect(screen.getByText(/It has payments, so it can no longer be changed/)).toBeInTheDocument()
  })
})
