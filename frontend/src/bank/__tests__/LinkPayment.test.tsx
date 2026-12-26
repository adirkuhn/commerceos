// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { AsRole } from '../../test/sessionRole'
import { expectWritesCoveredBy } from '../../test/actionWrites'
import { bankTransaction } from './fixtures'
import { issued } from '../../invoices/__tests__/fixtures'
import type { PaymentSearchPage } from '../types'
import type { Invoice } from '../../invoices/types'

vi.mock('../../invoices/api', () => ({
  getInvoice: vi.fn(), invoicePayment: vi.fn(), deletePayment: vi.fn(), recordPayment: vi.fn(),
}))
vi.mock('../PaymentDuplicates', () => ({ PaidTwice: () => null }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
import * as invoicesApi from '../../invoices/api'
import { InvoicePayments } from '../../invoices/InvoicePayments'

const customer = bankTransaction({ id: 'tx-best', booking_date: '2026-11-04', amount_minor: 2725, counterparty_name: 'Jan Voorbeeld', description: 'thanks' })
const older = bankTransaction({ id: 'tx-old', booking_date: '2025-03-02', amount_minor: 5000, counterparty_name: 'Market stall', description: 'deposit' })
const used = bankTransaction({ id: 'tx-used', booking_date: '2026-11-02', amount_minor: 2725, linked_minor: 2725, state: 'matched',
  counterparty_name: 'Someone Else', description: 'other invoice' })

function found(over: Partial<PaymentSearchPage['data']['target']> = {}): PaymentSearchPage {
  return {
    data: {
      target: { kind: 'invoice', id: 'inv-1', label: '2026-0001', currency: 'EUR', open_minor: 2725, money_in: true, waiting_payments: [], ...over },
      suggestions: [{ transaction: customer, account_name: 'Main account', score: 50, best: true, reasons: ['amount', 'name', 'date'] }],
      results: [{ transaction: customer, account_name: 'Main account' }, { transaction: used, account_name: 'Main account' },
        { transaction: older, account_name: 'Savings' }],
    },
    meta: { total: 3, page: 1, per_page: 20 },
  }
}

const paid: Invoice = { ...issued(), settlement: { credited_minor: 0, paid_minor: 2725, balance_minor: 0, state: 'paid' },
  payments: [{ id: 'p1', paid_on: '2026-11-04', amount_minor: 2725, note: '', bank_transaction_id: 'tx-best', bank_link: 'manual', created_at: '' }] }

// fetchStub answers the bank API by path, as the server's envelope.
function fetchStub(search: PaymentSearchPage) {
  const calls: { method: string; path: string; query: string; body: unknown }[] = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    calls.push({ method, path: url.pathname, query: url.search, body: init?.body ? JSON.parse(String(init.body)) : null })
    const envelope = url.pathname.endsWith('/bank-transactions/search')
      ? { ...search, error: null }
      : url.pathname.endsWith('/bank-paid-links')
        ? { data: [], error: null }
        : { data: { transaction: customer, payments: [], allocations: [] }, error: null }
    return { ok: true, status: 200, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
  }))
  return calls
}

beforeEach(() => { vi.clearAllMocks() })
afterEach(() => { vi.unstubAllGlobals() })

describe('Link payment on a sales invoice', () => {
  it('shows suggestions, then search results; choosing one links it and refreshes the invoice as paid', async () => {
    const calls = fetchStub(found())
    vi.mocked(invoicesApi.getInvoice).mockResolvedValue(paid)
    const onChange = vi.fn()
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={issued()} settlement={issued().settlement!} onChange={onChange} /></AsRole>, '/invoices')

    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const dialog = await screen.findByRole('dialog', { name: 'Link a bank payment' })
    const likely = await within(dialog).findByRole('region', { name: 'Likely payments' })
    expect(within(likely).getByText('best match')).toBeInTheDocument()
    expect(within(likely).getByText('same amount')).toBeInTheDocument()
    expect(within(likely).getByText('near the invoice or due date')).toBeInTheDocument()
    const all = within(dialog).getByRole('region', { name: 'All transactions' })
    expect(within(all).getByText('3 transactions')).toBeInTheDocument()
    expect(within(all).getByText(/Savings/)).toBeInTheDocument()
    expect(within(all).getByText('matched in full')).toBeInTheDocument()
    expect(within(all).getByText('Someone Else', { exact: false }).closest('button')).toBeDisabled()
    expect(calls[calls.length - 1].query).toContain('invoice_id=inv-1')

    await userEvent.click(within(likely).getByText('Jan Voorbeeld', { exact: false }).closest('button')!)
    expect(within(dialog).getByLabelText('Amount')).toHaveValue('27.25')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Link' }))

    await waitFor(() => expect(onChange).toHaveBeenCalledWith(paid))
    const link = calls.find(c => c.method === 'POST')!
    expect(link.path).toBe('/api/v1/bank-transactions/tx-best/matches')
    expect(link.body).toEqual({ invoice_id: 'inv-1', amount_minor: 2725 })
    expect(invoicesApi.getInvoice).toHaveBeenCalledWith('t', 'inv-1')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('searches with the filters typed', async () => {
    const calls = fetchStub(found())
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={issued()} settlement={issued().settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText('3 transactions')

    await userEvent.type(within(dialog).getByLabelText('Name, IBAN, description or reference'), 'market stall')
    await userEvent.type(within(dialog).getByLabelText('Amount from'), '40')
    await userEvent.type(within(dialog).getByLabelText('Amount to'), '60,50')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Search' }))

    await waitFor(() => {
      const q = new URLSearchParams(calls[calls.length - 1].query)
      expect(q.get('q')).toBe('market stall')
      expect(q.get('amount_min')).toBe('4000')
      expect(q.get('amount_max')).toBe('6050')
    })
  })

  it('says a text of fewer than 3 letters or digits is not searched', async () => {
    fetchStub(found())
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={issued()} settlement={issued().settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const dialog = await screen.findByRole('dialog')
    const text = within(dialog).getByLabelText('Name, IBAN, description or reference')
    const hint = 'Type at least 3 letters or digits to search the text'
    expect(within(dialog).queryByText(hint)).not.toBeInTheDocument()

    await userEvent.type(text, 'a-b')
    expect(within(dialog).getByText(hint)).toBeInTheDocument()
    expect(text).toHaveAccessibleDescription(hint)
    await userEvent.clear(text)
    await userEvent.type(text, '--')
    expect(within(dialog).getByText(hint)).toBeInTheDocument()
    await userEvent.type(text, 'abc')
    expect(within(dialog).queryByText(hint)).not.toBeInTheDocument()
  })

  it('links a payment typed in by hand instead of adding a second one', async () => {
    const waiting = { ...issued(), settlement: { credited_minor: 0, paid_minor: 2725, balance_minor: 0, state: 'paid' as const },
      payments: [{ id: 'p-typed', paid_on: '2026-10-30', amount_minor: 2725, note: '', bank_transaction_id: null, bank_link: '' as const, created_at: '' }] }
    const calls = fetchStub(found({ open_minor: 0, waiting_payments: [{ id: 'p-typed', paid_on: '2026-10-30', amount_minor: 2725 }] }))
    vi.mocked(invoicesApi.getInvoice).mockResolvedValue(paid)
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={waiting} settlement={waiting.settlement} onChange={vi.fn()} /></AsRole>, '/invoices')

    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const dialog = await screen.findByRole('dialog')
    const likely = await within(dialog).findByRole('region', { name: 'Likely payments' })
    await userEvent.click(within(likely).getByText('Jan Voorbeeld', { exact: false }).closest('button')!)
    expect(within(dialog).getByRole('checkbox', { name: /instead of adding one/ })).toBeChecked()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Link' }))

    await waitFor(() => expect(calls.some(c => c.method === 'POST')).toBe(true))
    expect(calls.find(c => c.method === 'POST')!.body).toEqual({ invoice_id: 'inv-1', payment_id: 'p-typed' })
  })

  it('shows the error when linking is refused', async () => {
    fetchStub(found())
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const post = (init?.method ?? 'GET') === 'POST'
      const envelope = post
        ? { data: null, error: { code: 'BANK_LINK_TOO_MUCH', message: 'too much' } }
        : String(input).includes('/search') ? { ...found(), error: null } : { data: [], error: null }
      return { ok: !post, status: post ? 422 : 200, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
    }))
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={issued()} settlement={issued().settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const dialog = await screen.findByRole('dialog')
    const likely = await within(dialog).findByRole('region', { name: 'Likely payments' })
    await userEvent.click(within(likely).getByText('Jan Voorbeeld', { exact: false }).closest('button')!)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Link' }))

    expect(await within(dialog).findByRole('alert')).toBeInTheDocument()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  // #303: a payment dated in a closed year or filed VAT period is linked all the same;
  // before confirming, the dialog says on which day it is booked.
  it('says a payment in a closed year or filed VAT period is booked on the first open day', async () => {
    const page = found()
    page.data.results[2] = { transaction: older, account_name: 'Savings', booked_on: '2025-04-01' }
    const calls = fetchStub(page)
    vi.mocked(invoicesApi.getInvoice).mockResolvedValue(paid)
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={issued()} settlement={issued().settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const dialog = await screen.findByRole('dialog')
    const all = await within(dialog).findByRole('region', { name: 'All transactions' })
    const note = /This date is in a closed year or a filed VAT period\. The payment is linked now and booked on/

    await userEvent.click(within(all).getByText('Jan Voorbeeld', { exact: false }).closest('button')!)
    expect(within(dialog).queryByText(note)).not.toBeInTheDocument()

    await userEvent.click(within(all).getByText('Market stall', { exact: false }).closest('button')!)
    const shown = within(dialog).getByRole('note')
    expect(shown).toHaveTextContent(note)
    expect(shown).toHaveTextContent(/2025/)
    expect(shown.textContent).not.toContain('2025-04-01')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Link' }))
    await waitFor(() => expect(calls.some(c => c.method === 'POST' && c.path === '/api/v1/bank-transactions/tx-old/matches')).toBe(true))
  })

  it('is not offered once paid through the bank', () => {
    fetchStub(found())
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={paid} settlement={paid.settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
    expect(screen.queryByRole('button', { name: 'Link payment' })).not.toBeInTheDocument()
  })

  it('calls only the routes its rules cover', async () => {
    const calls = fetchStub(found())
    vi.mocked(invoicesApi.getInvoice).mockResolvedValue(paid)
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={issued()} settlement={issued().settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const likely = await screen.findByRole('region', { name: 'Likely payments' })
    await userEvent.click(within(likely).getByText('Jan Voorbeeld', { exact: false }).closest('button')!)
    await userEvent.click(screen.getByRole('button', { name: 'Link' }))
    await waitFor(() => expect(calls.some(c => c.method === 'POST')).toBe(true))
    expectWritesCoveredBy('invoices.linkPayment', calls.filter(c => c.method !== 'GET').map(c => `${c.method} ${c.path}`))
  })
})
