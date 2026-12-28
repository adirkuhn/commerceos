// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { AsRole } from '../../../test/sessionRole'
import { expectWritesCoveredBy } from '../../../test/actionWrites'
import { bankTransaction } from '../../__tests__/fixtures'
import type { LedgerAccount } from '../../../bookkeeping/types'
import type { SuspenseSummary, WaitingPayment } from '../types'

vi.mock('../../../iam/api', () => ({ getMyPermissions: vi.fn().mockResolvedValue([]) }))
vi.mock('../../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
vi.mock('../../LinkPaymentDialog', () => ({
  LinkPaymentDialog: ({ documentId }: { documentId: string }) => <div role="dialog" aria-label="Link a bank payment">{documentId}</div>,
}))
import { ToClassifyPage } from '../ToClassifyPage'

const summary: SuspenseSummary = {
  account_id: 'susp', balance_minor: -9000, bank: { count: 1, money_in_minor: 5000 }, payments: { count: 2, money_in_minor: 4000 },
  other_minor: 0, clear: false,
}
const open = bankTransaction({ id: 'tx-open', account_id: 'acc-1', booking_date: '2026-11-04', amount_minor: 5000, counterparty_name: 'Market stall' })
const matched: WaitingPayment = {
  kind: 'invoice', id: 'pay-1', document_id: 'inv-1', document_label: '2026-0007', party_id: 'cust-1', party_name: 'Jan Voorbeeld',
  paid_on: '2026-11-03', amount_minor: 2725, money_in_minor: 2725, currency: 'EUR', note: '',
  match: { id: 'tx-best', account_id: 'acc-1', account_name: 'Main account', booking_date: '2026-11-04', amount_minor: 2725, open_minor: 2725,
    counterparty_name: 'J. Voorbeeld', description: '2026-0007', reasons: ['number', 'amount'], booked_on: null },
}
const bill: WaitingPayment = {
  kind: 'incoming', id: 'pay-2', document_id: 'doc-1', document_label: 'B-42', party_id: 'sup-1', party_name: 'Supplier BV',
  paid_on: '2026-11-01', amount_minor: 1275, money_in_minor: -1275, currency: 'EUR', note: 'paid by card', match: null,
}
const chart: LedgerAccount[] = [
  { id: 'private', code: '1800', name: 'Private Anna', type: 'equity', taxonomy: 'BEivKapPrv', role: '', archived: false },
  { id: 'bank', code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: 'BLimBan', role: 'bank', archived: false },
  { id: 'debtors', code: '1300', name: 'Debtors', type: 'current_assets', taxonomy: 'BVorDeb', role: 'debtors', archived: false },
]

// fetchStub answers the API by path, as the server's envelope, and
// records every call.
function fetchStub() {
  const calls: { method: string; path: string; query: string; body: unknown }[] = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    calls.push({ method, path: url.pathname, query: url.search, body: init?.body ? JSON.parse(String(init.body)) : null })
    const p = url.pathname
    const envelope = method === 'PUT' ? null
      : p.endsWith('/suspense-account') ? { data: summary, error: null }
        : p.endsWith('/waiting-payments') ? { data: [matched, bill], meta: { page: 1, per_page: 20, total: 2 }, error: null }
          : p.endsWith('/bank-transactions') ? { data: [open], meta: { page: 1, per_page: 20, total: 1 }, error: null }
            : p.endsWith('/bank-accounts') ? { data: [{ id: 'acc-1', name: 'Main account', currency: 'EUR' }], error: null }
              : p.endsWith('/ledger-accounts') ? { data: chart, error: null }
                : { data: { transaction: open, payments: [], allocations: [] }, error: null }
    const status = envelope === null ? 204 : 200
    return { ok: true, status, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
  }))
  return calls
}

const writes = (calls: ReturnType<typeof fetchStub>) => calls.filter(c => c.method !== 'GET').map(c => `${c.method} ${c.path}`)

beforeEach(() => { vi.clearAllMocks() })
afterEach(() => { vi.unstubAllGlobals() })

function renderPage(url = '/bank/to-classify', role = 'customer_owner') {
  return renderAt(<AsRole role={role}><ToClassifyPage token="t" onBack={() => {}} /></AsRole>, '/bank/to-classify', url)
}

describe('To classify', () => {
  it('shows the suspense balance and what explains it, the rest linked to the account in the journal', async () => {
    fetchStub()
    renderPage()
    const summaryList = await screen.findByLabelText('Suspense account')
    expect(within(summaryList).getByText('1 open bank transaction')).toBeInTheDocument()
    expect(within(summaryList).getByText('2 waiting payments')).toBeInTheDocument()
    expect(within(summaryList).getByRole('link')).toHaveAttribute('href', '/bookkeeping/accounts/susp')
  })

  it('lists the open bank transactions, each opening on its account to match', async () => {
    const calls = fetchStub()
    renderPage()
    const link = await screen.findByRole('link', { name: /2026|11/ })
    expect(link).toHaveAttribute('href', '/bank/acc-1?tx=tx-open')
    expect(screen.getByText('Market stall')).toBeInTheDocument()
    expect(calls.find(c => c.path.endsWith('/bank-transactions'))!.query).toContain('state=open')
  })

  it('keeps the tab in the URL', async () => {
    fetchStub()
    const { router } = renderPage()
    await userEvent.click(await screen.findByRole('tab', { name: 'Waiting payments' }))
    expect(router.state.location.search).toBe('?tab=payments')
    expect(await screen.findByText('Jan Voorbeeld')).toBeInTheDocument()
  })

  it('matches a waiting payment with its likely bank transaction in one click', async () => {
    const calls = fetchStub()
    renderPage('/bank/to-classify?tab=payments')
    await userEvent.click(await screen.findByRole('button', { name: 'Match 2026-0007 with this bank transaction' }))

    await waitFor(() => expect(writes(calls)).toEqual(['POST /api/v1/bank-transactions/tx-best/matches']))
    expect(calls.find(c => c.method === 'POST')!.body).toEqual({ invoice_id: 'inv-1', payment_id: 'pay-1' })
    expectWritesCoveredBy('bank.toClassify.match', writes(calls))
    // The page reads the summary again.
    await waitFor(() => expect(calls.filter(c => c.path.endsWith('/suspense-account'))).toHaveLength(2))
  })

  it('offers no one-click match without a likely transaction, but finding one by hand', async () => {
    fetchStub()
    renderPage('/bank/to-classify?tab=payments')
    const row = (await screen.findByText('Supplier BV')).closest('tr')!
    expect(within(row).getByText('none found')).toBeInTheDocument()
    expect(within(row).queryByRole('button', { name: /^Match/ })).not.toBeInTheDocument()
    await userEvent.click(within(row).getByRole('button', { name: 'Find transaction' }))
    expect(screen.getByRole('dialog', { name: 'Link a bank payment' })).toHaveTextContent('doc-1')
  })

  it('books a waiting payment elsewhere, offering only accounts that take it', async () => {
    const calls = fetchStub()
    renderPage('/bank/to-classify?tab=payments')
    const row = (await screen.findByText('Supplier BV')).closest('tr')!
    await userEvent.click(within(row).getByRole('button', { name: 'Book elsewhere' }))
    const dialog = screen.getByRole('dialog', { name: 'Book elsewhere' })
    const select = within(dialog).getByLabelText('Account')
    const options = within(select).getAllByRole('option').map(o => o.textContent)
    expect(options.some(o => o?.includes('Private Anna'))).toBe(true)
    expect(options.some(o => o?.includes('Debtors') || o?.includes('Bank'))).toBe(false)

    await userEvent.selectOptions(select, 'private')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Book' }))

    await waitFor(() => expect(writes(calls)).toEqual(['PUT /api/v1/waiting-payments/incoming/pay-2/account']))
    expect(calls.find(c => c.method === 'PUT')!.body).toEqual({ ledger_account_id: 'private' })
    expectWritesCoveredBy('bank.toClassify.bookElsewhere', writes(calls))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('shows a read-only user the lists without the actions', async () => {
    fetchStub()
    renderPage('/bank/to-classify?tab=payments', 'customer_user')
    await screen.findByText('Supplier BV')
    expect(screen.queryByRole('button', { name: 'Book elsewhere' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Find transaction' })).not.toBeInTheDocument()
  })
})
