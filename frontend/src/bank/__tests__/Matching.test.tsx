// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { bankAccount, bankTransaction } from './fixtures'

vi.mock('../api', () => ({
  listAccounts: vi.fn(), getAccount: vi.fn(), listTransactions: vi.fn(), listImports: vi.fn(),
  getMatches: vi.fn(), getSuggestions: vi.fn(), linkTransaction: vi.fn(), unlinkPayment: vi.fn(), unlinkAllocation: vi.fn(),
  getPayout: vi.fn(), bookPayout: vi.fn(), createTransaction: vi.fn(), listPaidLinks: vi.fn(),
  listRules: vi.fn(), createRule: vi.fn(), updateRule: vi.fn(), deleteRule: vi.fn(),
}))
vi.mock('../../bookkeeping/api', () => ({
  listLedgerAccounts: vi.fn(() => Promise.resolve([
    { id: 'fees', code: '4400', name: 'Bank fees', type: 'expenses', taxonomy: '', role: '' },
    { id: 'sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: '' },
  ])),
}))
vi.mock('../../invoices/api', () => ({ listInvoices: vi.fn(() => Promise.resolve([])) }))
vi.mock('../../incoming/api', () => ({
  listIncoming: vi.fn(() => Promise.resolve([])),
  getIncoming: vi.fn(() => Promise.resolve({ id: 'bill-1', kind: 'purchase_invoice', status: 'booked', reference: 'INV-2026-0042', currency: 'EUR',
    supplier_name: 'Example Supplies B.V.', totals: { gross_minor: 25000 }, settlement: { state: 'open' } })),
  fetchIncomingThumbnail: vi.fn(() => Promise.resolve(null)),
}))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
import * as api from '../api'
import { MatchPanel } from '../MatchPanel'
import { BankRules } from '../BankRules'
import { PaidViaBank } from '../PaidViaBank'
import type { Matches, Suggestions } from '../types'

const tx = bankTransaction({ id: 'tx-1', amount_minor: 12100, description: 'RF31 2026 0001' })
const none: Suggestions = { documents: [], categories: [], rule: null, providers: [], batches: [] }

function matches(over: Partial<Matches> = {}): Matches {
  return { transaction: tx, payments: [], allocations: [], ...over }
}

beforeEach(() => vi.clearAllMocks())

// expectCardOnHover is test/hoverCard's expectHoverCard, closed by moving
// the pointer away: in the panel Escape closes the panel itself.
async function expectCardOnHover(anchor: HTMLElement, href: string) {
  fireEvent.pointerOver(anchor, { pointerType: 'mouse' })
  const card = await waitFor(() => {
    const id = anchor.closest('[aria-describedby]')?.getAttribute('aria-describedby')
    const el = id ? document.getElementById(id) : null
    if (!el) throw new Error('no hover card opened')
    return el
  })
  expect(within(card).getByRole('link')).toHaveAttribute('href', href)
  fireEvent.pointerOut(anchor, { pointerType: 'mouse' })
  await waitFor(() => expect(card).not.toBeInTheDocument())
}

describe('MatchPanel', () => {
  it('suggests invoices with why, and matches one by key', async () => {
    vi.mocked(api.getMatches).mockResolvedValue(matches())
    vi.mocked(api.getSuggestions).mockResolvedValue({
      ...none,
      documents: [{ kind: 'invoice', id: 'inv-1', number: '2026-0001', reference: '', open_minor: 12100, currency: 'EUR', due_date: null,
        party_name: 'Jan Voorbeeld', score: 90, best: true, reasons: ['rf', 'amount'], refund: false, batch_id: null }],
    })
    vi.mocked(api.linkTransaction).mockResolvedValue(matches({
      transaction: { ...tx, linked_minor: 12100, state: 'matched' },
      payments: [{ kind: 'invoice', payment_id: 'p1', target_id: 'inv-1', label: '2026-0001', amount_minor: 12100, via: 'manual' }],
    }))
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    expect(await screen.findByText('RF reference')).toBeInTheDocument()
    expect(screen.getByText('same amount')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '2026-0001' })).toHaveAttribute('href', '/invoices/inv-1')
    await userEvent.keyboard('1')
    await waitFor(() => expect(api.linkTransaction).toHaveBeenCalledWith('t', 'tx-1', { invoice_id: 'inv-1' }))
  })

  // #303: a transaction in a closed year or filed VAT period is matched all the same; the
  // panel says on which day the match is booked before one is taken.
  it('says a transaction in a closed year or filed VAT period is booked on the first open day', async () => {
    vi.mocked(api.getMatches).mockResolvedValue(matches({ booked_on: '2026-10-01' }))
    vi.mocked(api.getSuggestions).mockResolvedValue({
      ...none,
      documents: [{ kind: 'invoice', id: 'inv-1', number: '2026-0001', reference: '', open_minor: 12100, currency: 'EUR', due_date: null,
        party_name: 'Jan Voorbeeld', score: 90, best: true, reasons: ['rf', 'amount'], refund: false, batch_id: null }],
    })
    vi.mocked(api.linkTransaction).mockResolvedValue(matches({ transaction: { ...tx, linked_minor: 12100, state: 'matched' } }))
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    const note = await screen.findByRole('note')
    expect(note).toHaveTextContent(/This date is in a closed year or a filed VAT period\. The payment is linked now and booked on .*2026/)
    expect(note.textContent).not.toContain('2026-10-01')
    await userEvent.click(screen.getByRole('button', { name: 'Match' }))
    await waitFor(() => expect(api.linkTransaction).toHaveBeenCalledWith('t', 'tx-1', { invoice_id: 'inv-1' }))
  })

  it('says nothing about booking for a transaction on an open day', async () => {
    vi.mocked(api.getMatches).mockResolvedValue(matches())
    vi.mocked(api.getSuggestions).mockResolvedValue(none)
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')
    await screen.findByText('RF31 2026 0001')
    expect(screen.queryByRole('note')).not.toBeInTheDocument()
  })

  it('shows a clear best match first and folds the weaker ones away', async () => {
    const out = bankTransaction({ id: 'tx-1', amount_minor: -25000, description: 'Invoice payment' })
    const bill = { kind: 'incoming' as const, number: '', open_minor: 25000, currency: 'EUR', due_date: null, party_name: 'Example Software B.V.',
      refund: false, batch_id: null }
    vi.mocked(api.getMatches).mockResolvedValue({ transaction: out, payments: [], allocations: [] })
    vi.mocked(api.getSuggestions).mockResolvedValue({
      ...none,
      documents: [
        { ...bill, id: 'named', reference: '2026-985941', score: 90, best: true, reasons: ['number', 'amount', 'name', 'date'] },
        { ...bill, id: 'other', reference: '2026-985940', score: 50, best: false, reasons: ['amount', 'name', 'date'] },
      ],
    })
    vi.mocked(api.linkTransaction).mockResolvedValue({ transaction: out, payments: [], allocations: [] })
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    expect(await screen.findByText('Best match')).toBeInTheDocument()
    expect(screen.getByText(/2026-985941/)).toBeInTheDocument()
    expect(screen.queryByText(/2026-985940/)).not.toBeInTheDocument()
    await userEvent.keyboard('2')
    expect(api.linkTransaction).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Other possibilities (1)' }))
    expect(screen.getByText(/2026-985940/)).toBeInTheDocument()
    await userEvent.keyboard('2')
    await waitFor(() => expect(api.linkTransaction).toHaveBeenCalledWith('t', 'tx-1', { incoming_document_id: 'other' }))
  })

  it('links suggested and matched incoming documents with their hover card', async () => {
    const out = bankTransaction({ id: 'tx-1', amount_minor: -25000, description: 'INV-2026-0042' })
    vi.mocked(api.getMatches).mockResolvedValue({
      transaction: { ...out, linked_minor: -10000, state: 'partly' }, allocations: [],
      payments: [{ kind: 'incoming', payment_id: 'p1', target_id: 'bill-0', label: 'INV-2026-0041', amount_minor: -10000, via: 'manual' }],
    })
    vi.mocked(api.getSuggestions).mockResolvedValue({
      ...none,
      documents: [{ kind: 'incoming', id: 'bill-1', number: '', reference: 'INV-2026-0042', open_minor: 25000, currency: 'EUR', due_date: null,
        party_name: 'Example Supplies B.V.', score: 90, best: true, reasons: ['number'], refund: false, batch_id: null }],
    })
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    const suggested = await screen.findByRole('link', { name: 'INV-2026-0042' })
    expect(suggested).toHaveAttribute('href', '/incoming/bill-1')
    await expectCardOnHover(suggested, '/incoming/bill-1')
    const matched = screen.getByRole('link', { name: /INV-2026-0041/ })
    expect(matched).toHaveAttribute('href', '/incoming/bill-0')
    await expectCardOnHover(matched, '/incoming/bill-0')
  })

  it('shows matches with how they were made, and undoes one', async () => {
    vi.mocked(api.getMatches).mockResolvedValue(matches({
      transaction: { ...tx, linked_minor: 12100, state: 'matched' },
      payments: [{ kind: 'invoice', payment_id: 'p1', target_id: 'inv-1', label: '2026-0001', amount_minor: 12100, via: 'auto' }],
    }))
    vi.mocked(api.getSuggestions).mockResolvedValue(none)
    vi.mocked(api.unlinkPayment).mockResolvedValue(matches())
    const onChanged = vi.fn()
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={onChanged} />, '/bank')

    const link = await screen.findByRole('link', { name: 'Invoice 2026-0001' })
    expect(link).toHaveAttribute('href', '/invoices/inv-1')
    const row = link.closest('li')!
    expect(within(row).getByText('automatically')).toBeInTheDocument()
    expect(screen.queryByText('Book the rest')).not.toBeInTheDocument()
    await userEvent.click(within(row).getByRole('button', { name: 'Undo this match' }))
    await waitFor(() => expect(api.unlinkPayment).toHaveBeenCalledWith('t', 'tx-1', 'p1'))
    expect(onChanged).toHaveBeenCalled()
  })

  it('books part on a category, the one used before first', async () => {
    const out = bankTransaction({ id: 'tx-1', amount_minor: -5000 })
    vi.mocked(api.getMatches).mockResolvedValue({ transaction: out, payments: [], allocations: [] })
    vi.mocked(api.getSuggestions).mockResolvedValue({ ...none, categories: [{ ledger_account_id: 'fees', times: 3 }] })
    vi.mocked(api.linkTransaction).mockResolvedValue({ transaction: out, payments: [], allocations: [] })
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount()]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    const select = await screen.findByLabelText('Category')
    await waitFor(() => expect(within(select).getByRole('option', { name: /4400 Bank fees · used before/ })).toBeInTheDocument())
    await userEvent.selectOptions(select, 'fees')
    const amount = screen.getByLabelText('Amount')
    await userEvent.clear(amount)
    await userEvent.type(amount, '20.00')
    await userEvent.click(screen.getByRole('button', { name: 'Book' }))
    await waitFor(() => expect(api.linkTransaction).toHaveBeenCalledWith('t', 'tx-1',
      { ledger_account_id: 'fees', counter_account_id: undefined, amount_minor: -2000, note: '' }))
  })

  const stripe = bankAccount({ id: 'acc-s', name: 'Stripe', kind: 'payment_provider', provider: 'stripe', iban: '' })
  const booked = { split: { gross_minor: 10000, fee_minor: 300, net_minor: 9700, fee_detail: 'estimated' as const }, matches: matches() }

  it('shows a payout as gross, fee and net, and books it with the estimated fee', async () => {
    vi.mocked(api.getMatches).mockResolvedValue(matches({ transaction: { ...tx, amount_minor: 9700 } }))
    vi.mocked(api.getSuggestions).mockResolvedValue({ ...none, providers: [stripe] })
    vi.mocked(api.getPayout).mockResolvedValue({ from: null, to: '2026-11-03', gross_minor: 10000, fee_minor: 300, fee_detail: 'estimated',
      orders: [{ order_id: 'o1', number: 'CO-1', paid_at: '2026-11-01T10:00:00Z', total_minor: 10000, currency: 'EUR' }] })
    vi.mocked(api.bookPayout).mockResolvedValue(booked)
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount(), stripe]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    await userEvent.click(await screen.findByRole('button', { name: 'Stripe' }))
    expect(await screen.findByRole('link', { name: 'CO-1' })).toHaveAttribute('href', '/sales-orders/o1')
    expect(screen.getAllByText('€100.00')).toHaveLength(2)
    expect(screen.getAllByText('€97.00')).toHaveLength(2)
    expect(screen.getByLabelText('Kept by the provider')).toHaveValue('3.00')
    expect(screen.getByText(/Estimated:/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Book payout' }))
    await waitFor(() => expect(api.bookPayout).toHaveBeenCalledWith('t', 'tx-1', { provider_account_id: 'acc-s', fee_minor: null }))
  })

  it('books the fee typed in from the provider statement', async () => {
    vi.mocked(api.getMatches).mockResolvedValue(matches({ transaction: { ...tx, amount_minor: 9700 } }))
    vi.mocked(api.getSuggestions).mockResolvedValue({ ...none, providers: [stripe] })
    vi.mocked(api.getPayout).mockResolvedValue({ from: null, to: '2026-11-03', gross_minor: 0, fee_minor: 0, fee_detail: 'unknown', orders: [] })
    vi.mocked(api.bookPayout).mockResolvedValue(booked)
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[bankAccount(), stripe]} onClose={vi.fn()} onChanged={vi.fn()} />, '/bank')

    await userEvent.click(await screen.findByRole('button', { name: 'Stripe' }))
    expect(await screen.findByText(/only the net amount is booked/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Which payment methods go to this account?' })).toHaveAttribute('href', '/settings/payment-methods')
    const fee = screen.getByLabelText('Kept by the provider')
    await userEvent.clear(fee)
    await userEvent.type(fee, '2,50')
    await userEvent.click(screen.getByRole('button', { name: 'Book payout' }))
    await waitFor(() => expect(api.bookPayout).toHaveBeenCalledWith('t', 'tx-1', { provider_account_id: 'acc-s', fee_minor: 250 }))
  })

  it('goes to the next one with n and closes with Escape', async () => {
    vi.mocked(api.getMatches).mockResolvedValue(matches())
    vi.mocked(api.getSuggestions).mockResolvedValue(none)
    const onNext = vi.fn()
    const onClose = vi.fn()
    renderAt(<MatchPanel token="t" transactionId="tx-1" accounts={[]} onClose={onClose} onNext={onNext} onChanged={vi.fn()} />, '/bank')
    await screen.findByText('Invoices it likely pays')
    await userEvent.keyboard('n')
    expect(onNext).toHaveBeenCalled()
    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalled()
  })
})

describe('BankRules', () => {
  it('lists rules and adds one', async () => {
    vi.mocked(api.listRules).mockResolvedValue([{ id: 'r1', name: 'Bank fees', position: 0, active: true, direction: 'out',
      counterparty_contains: '', counterparty_iban: '', description_contains: 'fee', min_amount_minor: null, max_amount_minor: null,
      ledger_account_id: 'fees', counter_account_id: null, auto: true }])
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
    vi.mocked(api.createRule).mockResolvedValue({} as never)
    renderAt(<BankRules token="t" onBack={vi.fn()} />, '/bank')

    expect(await screen.findByText('Bank fees')).toBeInTheDocument()
    expect(screen.getByText('books by itself')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByText(/text has “fee” → 4400 Bank fees/)).toBeInTheDocument())

    await userEvent.click(screen.getByRole('button', { name: 'New rule' }))
    const dialog = screen.getByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Name'), 'Rent')
    await userEvent.type(within(dialog).getByLabelText('Description contains'), 'rent')
    await userEvent.selectOptions(within(dialog).getByLabelText('Category'), 'fees')
    await userEvent.type(within(dialog).getByLabelText('Amount up to'), '1500')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.createRule).toHaveBeenCalledWith('t', expect.objectContaining({
      name: 'Rent', description_contains: 'rent', ledger_account_id: 'fees', max_amount_minor: 150000, min_amount_minor: null, auto: false,
    })))
  })
})

describe('PaidViaBank', () => {
  it('links to the transaction on its account', () => {
    renderAt(<PaidViaBank link={{ payment_id: 'p1', transaction_id: 'tx-9', account_id: 'acc-1', account_name: 'Main', booking_date: '2026-11-03' }} />, '/x')
    const a = screen.getByRole('link')
    expect(a).toHaveAttribute('href', '/bank/acc-1?tx=tx-9')
    expect(a.textContent).toMatch(/Paid via bank: Main/)
  })

  it('shows the transaction’s card', async () => {
    renderAt(<PaidViaBank link={{ payment_id: 'p1', transaction_id: 'tx-9', account_id: 'acc-1', account_name: 'Main', booking_date: '2026-11-03' }} />, '/x')
    await expectHoverCard(screen.getByRole('link'), '/bank/transactions/tx-9')
  })
})
