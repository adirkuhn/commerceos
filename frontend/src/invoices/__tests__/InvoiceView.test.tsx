// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import { renderAt } from '../../test/renderAt'
import { creditNote, issued } from './fixtures'
import { expectHoverCard } from '../../test/hoverCard'

// Every module on for the tests that open a card; else as a shop that never chose.
const modules = vi.hoisted(() => ({ allOn: false }))
vi.mock('../../modules/ModulesProvider', async importOriginal => {
  const real = await importOriginal<typeof import('../../modules/ModulesProvider')>()
  return { ...real, useModules: () => (modules.allOn ? { ...real.useModules(), isOn: () => true } : real.useModules()) }
})
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
vi.mock('../recurring/api', () => ({ getRecurring: vi.fn() }))
vi.mock('../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', trading_name: '', address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' }, chamber_of_commerce: '12345678', vat_number: 'NL123456782B01', iban: 'NL91ABNA0417164300' })) }))
vi.mock('../../customers/api', async importOriginal => ({ ...await importOriginal<object>(), getCustomer: vi.fn(async () => ({ id: 'cust-1', billing: {} })) }))
vi.mock('../api', () => ({ getInvoiceReopen: vi.fn(async () => ({ allowed: true, code: null, message: null })), reopenInvoice: vi.fn(), listInvoiceReminders: vi.fn(async () => []), sendInvoiceReminder: vi.fn(), recordPayment: vi.fn(), deletePayment: vi.fn(), creditInvoice: vi.fn(), invoicePdf: vi.fn(), setInvoiceWorkflow: vi.fn(), recordInvoiceOrderPayment: vi.fn(), invoiceOrderPayment: vi.fn(async () => ({ state: 'none', method: '', method_name: '', channel: '', order_number: '', paid_on: null, amount_minor: 0, order_total_minor: 0, note: '' })), sendInvoice: vi.fn(), externalOriginal: vi.fn(), invoiceUbl: vi.fn(), listInvoiceSends: vi.fn(async () => []), cancelInvoiceSend: vi.fn(),
  invoiceEmail: vi.fn(async () => ({ to: ['jan@example.com'], subject: 'Factuur {invoice_number}', body: 'Hallo {customer}, graag {amount}.', language: 'nl',
    values: { invoice_number: '2026-0001', customer: 'Jan Voorbeeld', amount: '€ 27,25' }, workflow_id: '', workflow_name: 'Standard' })), invoicePayment: vi.fn(async () => ({ text: 'Please pay €30.25 by 11-12-2026, mentioning RF31 2026 0001.', reference: 'RF3120260001', workflow_id: 'wf-1', workflow_name: 'Standard' })) }))
vi.mock('../../bank/PaymentDuplicates', () => ({ PaidTwice: () => null }))
vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
vi.mock('../../workflows/api', async importOriginal => ({ ...await importOriginal<object>(), listWorkflows: vi.fn(async () => [
  { id: 'wf-1', name: 'Standard', is_default: true }, { id: 'wf-2', name: 'Trade', is_default: false }]) }))
vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setInvoiceSender: vi.fn(), setQuoteSender: vi.fn(), setSalesOrderSender: vi.fn(), setWorkflowSender: vi.fn() }))
vi.mock('../../journal/api', () => ({ listEntries: vi.fn(async () => ({ data: [], meta: { total: 0, page: 1, per_page: 20 } })), getPeriodLock: vi.fn(async () => ({})) }))
import * as api from '../api'
import * as recurringApi from '../recurring/api'
import { CodedApiError } from '../../api/codedApiError'
import { InvoiceView } from '../InvoiceView'
import type { Invoice } from '../types'

const props = () => ({ token: 't', onChange: vi.fn(), onOpen: vi.fn(), onClose: vi.fn() })

beforeEach(() => {
  vi.clearAllMocks()
  modules.allOn = false
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-11-26T10:00:00Z'))
})

function paidPart(): Invoice {
  return {
    ...issued(),
    payments: [{ id: 'pay-1', paid_on: '2026-11-20', amount_minor: 1000, note: 'transfer', bank_transaction_id: null, bank_link: '', created_at: '2026-11-20T10:00:00Z' }],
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

  it('says a reminder is not sent for an order paid at checkout', async () => {
    vi.mocked(api.sendInvoiceReminder).mockRejectedValue(new CodedApiError('INVOICE_PAID_AT_CHECKOUT', 'paid at checkout'))
    renderAt(<InvoiceView {...props()} invoice={paidPart()} />, '/invoices/inv-1')

    await userEvent.click(within(await screen.findByRole('region', { name: 'Payment reminders' })).getByRole('button', { name: 'Send reminder' }))

    expect(await screen.findByText(/The customer paid this order at checkout, so no reminder goes out/)).toBeInTheDocument()
  })

  it('offers no reminder for an invoice that is not late and has none', async () => {
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/inv-1')

    await waitFor(() => expect(api.listInvoiceReminders).toHaveBeenCalled())
    expect(screen.queryByRole('region', { name: 'Payment reminders' })).not.toBeInTheDocument()
  })
})

describe('InvoiceView', () => {
  it('shows the rate an invoice in another currency is booked at, and its total in the shop’s currency', () => {
    renderAt(<InvoiceView {...props()} invoice={{ ...paidPart(), currency: 'USD', exchange_rate: '1.1', gross_in_shop_currency: 2200 }} />, '/invoices/inv-1')
    expect(screen.getByText('1 EUR = 1.1 USD')).toBeInTheDocument()
    expect(screen.getByText('Total in EUR')).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Exchange rate' })).not.toBeInTheDocument()
  })

  it('shows the card of the recurring invoice that made it', async () => {
    modules.allOn = true
    vi.mocked(recurringApi.getRecurring).mockResolvedValue({ id: 'rec-1', reference: 'Coffee', customer_name: 'Example Café', every: 2, unit: 'month',
      next_date: '2026-12-01', end_date: null, active: true, ended: false } as never)
    renderAt(<InvoiceView {...props()} invoice={{ ...issued(), recurring_invoice_id: 'rec-1' }} />, '/invoices/inv-1')
    const link = screen.getByRole('link', { name: 'Made by a recurring invoice' })

    await userEvent.hover(link)
    expect(await screen.findByText('Every 2 months')).toBeInTheDocument()
    await userEvent.unhover(link)
    await expectHoverCard(link, '/invoices/recurring/rec-1')
  })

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

  it('moves an issued invoice to another workflow, saying what that changes', async () => {
    const p = props()
    vi.mocked(api.setInvoiceWorkflow).mockResolvedValue({ ...issued(), workflow_id: 'wf-2' })
    renderAt(<InvoiceView {...p} invoice={issued()} />, '/invoices/inv-1')

    const card = within(screen.getByRole('region', { name: 'Workflow' }))
    expect(card.getByText('Changes the emails and reminders from now on. The number and the text on the invoice stay as issued.')).toBeInTheDocument()
    const pick = card.getByLabelText('Workflow')
    await card.findByRole('option', { name: 'Trade' })
    await userEvent.selectOptions(pick, 'wf-2')

    expect(api.setInvoiceWorkflow).toHaveBeenCalledWith('t', 'inv-1', 'wf-2')
    await waitFor(() => expect(p.onChange).toHaveBeenCalledWith(expect.objectContaining({ workflow_id: 'wf-2' })))
  })

  it('says why the workflow could not change', async () => {
    vi.mocked(api.setInvoiceWorkflow).mockRejectedValue(new CodedApiError('WORKFLOW_NOT_FOUND', 'gone'))
    renderAt(<InvoiceView {...props()} invoice={{ ...issued(), workflow_id: 'wf-2' }} />, '/invoices/inv-1')

    const card = within(screen.getByRole('region', { name: 'Workflow' }))
    await card.findByRole('option', { name: 'Trade' })
    await userEvent.selectOptions(card.getByLabelText('Workflow'), '')

    expect(api.setInvoiceWorkflow).toHaveBeenCalledWith('t', 'inv-1', null)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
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
    const dialog = await acceptConfirm()

    expect(dialog).toHaveTextContent('Only for a payment recorded by mistake')
    expect(dialog).not.toHaveTextContent('says it was already paid')
    await waitFor(() => expect(api.deletePayment).toHaveBeenCalledWith('t', 'inv-1', 'pay-1'))
    expect(p.onChange).toHaveBeenCalled()
  })

  it('warns that an invoice issued as paid asks to be paid again once its payment is removed', async () => {
    vi.mocked(api.invoicePayment).mockResolvedValueOnce({ text: 'This invoice has already been paid. Thank you!', reference: 'RF3120260001', provisional: false,
      workflow_id: 'wf-1', workflow_name: 'Standard', language: 'en', template: '', editable: false, says_paid: true })
    vi.mocked(api.deletePayment).mockResolvedValue(issued())
    renderAt(<InvoiceView {...props()} invoice={paidPart()} />, '/invoices/inv-1')
    await waitFor(() => expect(api.invoicePayment).toHaveBeenCalled())
    vi.mocked(api.invoicePayment).mockResolvedValueOnce({ text: 'This invoice has already been paid. Thank you!', reference: 'RF3120260001', provisional: false,
      workflow_id: 'wf-1', workflow_name: 'Standard', language: 'en', template: '', editable: false, says_paid: true })

    await userEvent.click(screen.getByRole('button', { name: /Remove payment/ }))
    const dialog = await acceptConfirm()

    expect(dialog).toHaveTextContent('This invoice says it was already paid. Deleting the payment switches it back to the normal text asking for payment.')
    await waitFor(() => expect(api.deletePayment).toHaveBeenCalledWith('t', 'inv-1', 'pay-1'))
  })

  it('drafts a credit note and opens it', async () => {
    vi.mocked(api.creditInvoice).mockResolvedValue({ ...creditNote(), id: 'cn-9', status: 'draft', number: '' })
    const p = props()
    renderAt(<InvoiceView {...p} invoice={issued()} />, '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Credit invoice' }))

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
  it('opens the send form straight away when sent here from a draft just issued', async () => {
    const { router } = renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1?send=email')

    expect(await screen.findByRole('dialog', { name: /Send invoice 2026-0001/ })).toBeInTheDocument()
    await waitFor(() => expect(router.state.location.search).toBe(''))
  })

  it('opens the mark-as-sent form from ?send=manual', async () => {
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1?send=manual')
    const dialog = await screen.findByRole('dialog', { name: /Send invoice 2026-0001/ })
    expect(within(dialog).getByRole('radio', { name: /Mark as sent/ })).toBeChecked()
  })

  it('emails the invoice to several addresses, the workflow email filled in for the preview', async () => {
    vi.mocked(api.sendInvoice).mockResolvedValue({ id: 's-1', method: 'email', attach_ubl: true, scheduled_for: null, sent_at: '2026-11-26T10:00:00Z',
      failed_at: null, cancelled_at: null, state: 'sent' as const, waiting: false, created_at: '2026-11-26T10:00:00Z' })
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))
    const dialog = await screen.findByRole('dialog', { name: /Send invoice 2026-0001/ })
    expect(within(dialog).getByRole('radio', { name: /Send via Peppol/ })).toBeDisabled()
    await waitFor(() => expect(within(dialog).getByLabelText('Subject')).toHaveValue('Factuur {invoice_number}'))
    expect(within(dialog).getByTestId('send-preview-subject')).toHaveTextContent('Factuur 2026-0001')
    expect(within(dialog).getByTestId('send-preview')).toHaveTextContent('Hallo Jan Voorbeeld, graag € 27,25.')
    expect(within(dialog).getByLabelText('Email address 1')).toHaveValue('jan@example.com')

    await userEvent.click(within(dialog).getByRole('button', { name: 'Add an address' }))
    await userEvent.type(within(dialog).getByLabelText('Email address 2'), 'boss@example.com')
    await userEvent.click(within(dialog).getByRole('switch', { name: 'Attach the UBL file' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Send now' }))

    await waitFor(() => expect(api.sendInvoice).toHaveBeenCalledWith('t', 'inv-1', {
      method: 'email', recipients: ['jan@example.com', 'boss@example.com'], subject: 'Factuur {invoice_number}',
      body: 'Hallo {customer}, graag {amount}.', attach_ubl: true, scheduled_for: null, idempotency_key: expect.any(String),
    }))
    expect(await screen.findByRole('status')).toHaveTextContent('Sent')
    expect(api.listInvoiceSends).toHaveBeenCalledTimes(2)
  })

  it('an email from the Message Center template links to where it is edited (#409)', async () => {
    vi.mocked(api.invoiceEmail).mockResolvedValueOnce({ to: ['jan@example.com'], subject: 'Factuur voor je bestelling #{order_number}', body: 'Hoi {customer_first_name},',
      language: 'nl', values: { order_number: 'CO-1001', customer_first_name: 'Jan' }, workflow_id: '', workflow_name: 'Standard', template_key: 'invoice_due' })
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByRole('link', { name: 'Edit it there' })).toHaveAttribute('href', '/message-center/templates')
    expect(within(dialog).getByTestId('send-preview-subject')).toHaveTextContent('Factuur voor je bestelling #CO-1001')
  })

  it('a workflow\'s own text has no Message Center link', async () => {
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))
    const dialog = await screen.findByRole('dialog')
    await waitFor(() => expect(within(dialog).getByLabelText('Subject')).toHaveValue('Factuur {invoice_number}'))
    expect(within(dialog).queryByRole('link', { name: 'Edit it there' })).not.toBeInTheDocument()
  })

  it('plans the email for later', async () => {
    vi.mocked(api.sendInvoice).mockResolvedValue({ id: 's-2', method: 'email', attach_ubl: false, scheduled_for: '2026-11-27T08:00:00Z', sent_at: null,
      failed_at: null, cancelled_at: null, state: 'planned' as const, waiting: true, created_at: '2026-11-26T10:00:00Z' })
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))
    const dialog = await screen.findByRole('dialog')
    await waitFor(() => expect(within(dialog).getByLabelText('Subject')).toHaveValue('Factuur {invoice_number}'))
    await userEvent.click(within(dialog).getByRole('radio', { name: /Later, at/ }))
    const at = within(dialog).getByLabelText('Send at')
    await userEvent.clear(at)
    await userEvent.type(at, '2026-11-27T09:00')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Plan the email' }))

    await waitFor(() => expect(api.sendInvoice).toHaveBeenCalledWith('t', 'inv-1', expect.objectContaining({
      scheduled_for: new Date('2026-11-27T09:00').toISOString(),
    })))
    expect(await screen.findByRole('status')).toHaveTextContent('Email planned')
  })

  it('marks the invoice as sent', async () => {
    vi.mocked(api.sendInvoice).mockResolvedValue({ id: 's-3', method: 'manual', attach_ubl: false, scheduled_for: null, sent_at: '2026-11-26T10:00:00Z',
      failed_at: null, cancelled_at: null, state: 'sent' as const, waiting: false, created_at: '2026-11-26T10:00:00Z' })
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Mark as sent/ }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).queryByLabelText('Subject')).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mark as sent' }))

    await waitFor(() => expect(api.sendInvoice).toHaveBeenCalledWith('t', 'inv-1', { method: 'manual', idempotency_key: expect.any(String) }))
  })

  it('lists how it was sent and cancels a planned email', async () => {
    vi.mocked(api.listInvoiceSends).mockResolvedValue([
      { id: 's-1', method: 'manual', attach_ubl: false, scheduled_for: null, sent_at: '2026-11-20T10:00:00Z', failed_at: null, cancelled_at: null, state: 'sent' as const, waiting: false, created_at: '2026-11-20T10:00:00Z' },
      { id: 's-2', method: 'email', attach_ubl: false, scheduled_for: '2026-11-27T08:00:00Z', sent_at: null, failed_at: null, cancelled_at: null, state: 'planned' as const, waiting: true,
        recipients: ['jan@example.com'], created_at: '2026-11-26T09:00:00Z' },
    ])
    vi.mocked(api.cancelInvoiceSend).mockResolvedValue({ id: 's-2', method: 'email', attach_ubl: false, scheduled_for: '2026-11-27T08:00:00Z', sent_at: null,
      failed_at: null, cancelled_at: '2026-11-26T10:00:00Z', state: 'cancelled' as const, waiting: false, created_at: '2026-11-26T09:00:00Z' })
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    const card = await screen.findByRole('region', { name: 'Sending' })
    expect(card).toHaveTextContent(/Marked as sent 20\/11\/2026/)
    expect(card).toHaveTextContent(/Planned for 27\/11\/2026.* to jan@example.com/)
    await userEvent.click(within(card).getByRole('button', { name: 'Cancel' }))

    await waitFor(() => expect(api.cancelInvoiceSend).toHaveBeenCalledWith('t', 'inv-1', 's-2'))
    expect(await within(card).findByText(/Planned email cancelled/)).toBeInTheDocument()
  })

  it('shows why the email could not go', async () => {
    vi.mocked(api.sendInvoice).mockRejectedValue(new CodedApiError('DOCUMENT_NO_EMAIL', 'x'))
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))
    const dialog = await screen.findByRole('dialog')
    await waitFor(() => expect(within(dialog).getByLabelText('Subject')).toHaveValue('Factuur {invoice_number}'))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Send now' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Connect an email account in Settings → Integrations first.')
  })

  it('downloads the PDF and the UBL file', async () => {
    vi.mocked(api.invoiceUbl).mockResolvedValue(new Blob(['<Invoice/>'], { type: 'application/xml' }))
    URL.createObjectURL = vi.fn(() => 'blob:ubl')
    URL.revokeObjectURL = vi.fn()
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Download' }))
    expect(screen.getByRole('menuitem', { name: 'PDF' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('menuitem', { name: /UBL file/ }))

    await waitFor(() => expect(api.invoiceUbl).toHaveBeenCalledWith('t', 'inv-1'))
    expect(click).toHaveBeenCalled()
    click.mockRestore()
  })

  it('closes a menu with Escape and moves through it with the arrow keys', async () => {
    renderAt(<InvoiceView {...props()} invoice={issued()} />, '/invoices/:id', '/invoices/inv-1')

    const button = screen.getByRole('button', { name: 'Download' })
    await userEvent.click(button)
    expect(screen.getByRole('menuitem', { name: 'PDF' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: /UBL file/ })).toHaveFocus()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(button).toHaveFocus()
  })

  it('shows an external invoice with its original, without printing, sending or a layout', async () => {
    vi.mocked(api.externalOriginal).mockResolvedValue(new Blob(['%PDF-1.4'], { type: 'application/pdf' }))
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign })
    URL.createObjectURL = vi.fn(() => 'blob:original')
    renderAt(<InvoiceView {...props()} invoice={{ ...issued(), external: true, number: 'OLD-17', file_name: 'factuur.pdf' }} />, '/invoices/inv-1')

    expect(screen.getByRole('heading', { level: 1, name: /External invoice OLD-17/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Send' })).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Layout' })).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Sending' })).not.toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Payments' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.getByRole('menuitem', { name: 'Credit invoice' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Edit' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')

    await userEvent.click(screen.getByRole('button', { name: 'Download' }))
    expect(screen.queryByRole('menuitem', { name: 'PDF' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('menuitem', { name: 'Open original' }))
    await waitFor(() => expect(api.externalOriginal).toHaveBeenCalledWith('t', 'inv-1'))
    open.mockRestore()
    vi.unstubAllGlobals()
  })

  it('locks an external invoice once it has payments, and still credits it', async () => {
    vi.mocked(api.creditInvoice).mockResolvedValue({ ...creditNote(), id: 'cn-9', status: 'draft', number: '' })
    const p = props()
    renderAt(<InvoiceView {...p} invoice={{ ...paidPart(), external: true, number: 'OLD-17' }} />, '/invoices/inv-1')

    expect(screen.queryByRole('button', { name: 'Download' })).not.toBeInTheDocument()
    expect(screen.getByText(/It has payments, so it can no longer be changed/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.queryByRole('menuitem', { name: 'Edit' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('menuitem', { name: 'Credit invoice' }))

    await waitFor(() => expect(api.creditInvoice).toHaveBeenCalledWith('t', 'inv-1'))
    expect(p.onOpen).toHaveBeenCalledWith('cn-9')
  })

  it('locks an external invoice once it is credited', async () => {
    const inv: Invoice = {
      ...issued(), external: true, number: 'OLD-17',
      credit_notes: [{ id: 'cn-1', number: '2026-0002', issue_date: '2026-11-20', gross_minor: -1000 }],
      settlement: { credited_minor: -1000, paid_minor: 0, balance_minor: 1725, state: 'open' },
    }
    renderAt(<InvoiceView {...props()} invoice={inv} />, '/invoices/inv-1')

    expect(screen.getByText(/It has a credit note, so it can no longer be changed/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.queryByRole('menuitem', { name: 'Edit' })).not.toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Credit invoice' })).toBeInTheDocument()
  })

  it('offers no credit note for a fully credited external invoice', () => {
    const inv: Invoice = {
      ...issued(), external: true, number: 'OLD-17',
      credit_notes: [{ id: 'cn-1', number: '2026-0002', issue_date: '2026-11-20', gross_minor: -2725 }],
      settlement: { credited_minor: -2725, paid_minor: 0, balance_minor: 0, state: 'paid' },
    }
    renderAt(<InvoiceView {...props()} invoice={inv} />, '/invoices/inv-1')

    expect(screen.queryByRole('button', { name: 'More' })).not.toBeInTheDocument()
  })
})

// #338: a line copied from an order shows its unit price to the cent; its
// total stays the amount charged.
describe('InvoiceView unit prices', () => {
  it('shows 3 for €9.55 at €3.18 a piece and €9.55 in all', async () => {
    const inv: Invoice = { ...issued(), lines: [{ id: 'l1', description: 'Product A', quantity_milli: 3000, unit_price_minor: 318, unit_price: '3.18',
      vat_code_id: 'v9', vat_rate_basis_points: 900, product_id: null, sku_id: null, ledger_account_id: null, amount_minor: 955, net_minor: 955, vat_minor: 86 }] }
    renderAt(<InvoiceView {...props()} invoice={inv} />, '/invoices/inv-1')

    const row = (await screen.findByText('Product A')).closest('li, tr, div[role="row"]') ?? (await screen.findByText('Product A')).parentElement!.parentElement!
    expect(within(row as HTMLElement).getByText('€3.18')).toBeInTheDocument()
    expect(within(row as HTMLElement).getByText('€9.55')).toBeInTheDocument()
    expect(screen.queryByText('€3.1833')).toBeNull()
  })
})
