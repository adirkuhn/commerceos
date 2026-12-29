// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import { renderAt } from '../../test/renderAt'
import { bankAccount, bankTransaction } from './fixtures'

vi.mock('../../integrations/api/connections', () => ({ listConnections: vi.fn(async () => []) }))
vi.mock('../api', () => ({
  listAccounts: vi.fn(), getAccount: vi.fn(), createAccount: vi.fn(), updateAccount: vi.fn(), deleteAccount: vi.fn(),
  listTransactions: vi.fn(), createTransaction: vi.fn(), updateTransaction: vi.fn(), deleteTransaction: vi.fn(),
  listImports: vi.fn(), undoImport: vi.fn(), getMapping: vi.fn(), saveMapping: vi.fn(), previewStatement: vi.fn(), importStatement: vi.fn(),
  listProposals: vi.fn(), searchProposals: vi.fn(), confirmProposal: vi.fn(), confirmProposals: vi.fn(), rejectProposal: vi.fn(),
  listDuplicates: vi.fn(), mergeTransactions: vi.fn(), getBalanceCheck: vi.fn(),
  listPayouts: vi.fn(async () => ({ data: [], meta: { total: 0, page: 1, per_page: 20 } })), importPayouts: vi.fn(),
  getPayoutSync: vi.fn(async () => null), setPayoutSync: vi.fn(), deletePayoutSync: vi.fn(), runPayoutSync: vi.fn(),
}))
import * as api from '../api'
import { BankAccounts } from '../BankAccounts'
import { BankAccountPage } from '../BankAccountPage'
import { mappingOf } from '../ImportDialog'
import type { MatchProposal } from '../types'

const noProposals = { data: [], meta: { total: 0, page: 1, per_page: 50 } }

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listProposals).mockResolvedValue(noProposals)
  vi.mocked(api.listDuplicates).mockResolvedValue([])
  vi.mocked(api.getBalanceCheck).mockResolvedValue({ check: null, unusable_balance_types: [] })
})

describe('BankAccounts', () => {
  it('offers no new account or import when the user may not make them (#210)', async () => {
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])

    renderAt(<BankAccounts token="t" onOpen={vi.fn()} canAdd={false} canImport={false} />, '/bank')

    await screen.findByText('Main account')
    expect(screen.queryByRole('button', { name: 'New account' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Import statement' })).not.toBeInTheDocument()
  })

  it('lists accounts with balance, kind and IBAN, and totals per currency', async () => {
    vi.mocked(api.listAccounts).mockResolvedValue([
      bankAccount(),
      bankAccount({ id: 'acc-2', name: 'Till', kind: 'cash', iban: '', balance_minor: 5000, transactions: 0 }),
      bankAccount({ id: 'acc-3', name: 'Stripe balance', kind: 'payment_provider', provider: 'stripe', iban: '', currency: 'USD', balance_minor: 700 }),
    ])
    const onOpen = vi.fn()
    renderAt(<BankAccounts token="t" onOpen={onOpen} />, '/bank')

    const main = (await screen.findByText('Main account')).closest('button')!
    expect(within(main).getByText('€1,250.00')).toBeInTheDocument()
    expect(within(main).getByText(/NL91ABNA0417164300/)).toBeInTheDocument()
    expect(screen.getByText('Stripe')).toBeInTheDocument()
    expect(screen.getByText('€1,300.00')).toBeInTheDocument()
    expect(screen.getAllByText(/\$7\.00/).length).toBeGreaterThan(0)

    await userEvent.click(main)
    expect(onOpen).toHaveBeenCalledWith('acc-1')
  })

  it('shows the statement beside the books when part of it is not booked', async () => {
    vi.mocked(api.listAccounts).mockResolvedValue([
      bankAccount({ ledger_account_id: 'la-1', balance_minor: 125000, statement_balance_minor: 124550, unbooked_minor: -450 }),
      bankAccount({ id: 'acc-2', name: 'Savings', iban: '', ledger_account_id: 'la-2', balance_minor: 5000, statement_balance_minor: 5000 }),
    ])
    renderAt(<BankAccounts token="t" onOpen={vi.fn()} />, '/bank')

    const main = (await screen.findByText('Main account')).closest('button')!
    expect(within(main).getByText('€1,245.50')).toBeInTheDocument()
    expect(within(main).getByText(/not booked/)).toHaveTextContent('-€4.50 not booked')
    const savings = screen.getByText('Savings').closest('button')!
    expect(within(savings).queryByText(/not booked/)).toBeNull()
    expect(within(savings).queryByText(/Per statement/)).toBeNull()
  })

  // #327: all since the books start is booked; the gap is from before it.
  it('says an opening balance is missing, not that something is unbooked', async () => {
    vi.mocked(api.listAccounts).mockResolvedValue([
      bankAccount({ ledger_account_id: 'la-1', balance_minor: 1500, statement_balance_minor: 51500, missing_opening_minor: 50000, unbooked_minor: 0 }),
      bankAccount({ id: 'acc-2', name: 'Savings', iban: '', ledger_account_id: 'la-2', balance_minor: 1500, statement_balance_minor: 50800, missing_opening_minor: 50000, unbooked_minor: -700 }),
    ])
    renderAt(<BankAccounts token="t" onOpen={vi.fn()} />, '/bank')

    const main = (await screen.findByText('Main account')).closest('button')!
    expect(within(main).getByText(/no opening balance/)).toHaveTextContent('€500.00 no opening balance: from before the books start')
    expect(within(main).queryByText(/not booked/)).toBeNull()
    expect(within(main).queryByRole('link')).toBeNull()
    const savings = screen.getByText('Savings').closest('button')!
    expect(within(savings).getByText(/no opening balance/)).toHaveTextContent('€500.00')
    expect(within(savings).getByText(/not booked/)).toHaveTextContent('-€7.00 not booked')
  })

  it('adds an account', async () => {
    vi.mocked(api.listAccounts).mockResolvedValue([])
    vi.mocked(api.createAccount).mockResolvedValue(bankAccount({ id: 'new' }))
    const onOpen = vi.fn()
    renderAt(<BankAccounts token="t" onOpen={onOpen} />, '/bank')

    await userEvent.click(await screen.findByRole('button', { name: 'New account' }))
    const dialog = screen.getByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Name'), 'Main account')
    await userEvent.type(within(dialog).getByLabelText('IBAN'), 'NL91 ABNA 0417 1643 00')
    await userEvent.type(within(dialog).getByLabelText('Opening balance'), '100,50')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.createAccount).toHaveBeenCalledWith('t', expect.objectContaining({
      name: 'Main account', kind: 'bank', iban: 'NL91 ABNA 0417 1643 00', currency: 'EUR', opening_balance_minor: 10050, provider: '',
    })))
    expect(onOpen).toHaveBeenCalledWith('new')
  })
})

describe('BankAccountPage', () => {
  it('shows transactions; only typed-in ones can be changed', async () => {
    vi.mocked(api.getAccount).mockResolvedValue(bankAccount())
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
    vi.mocked(api.listImports).mockResolvedValue([{ id: 'imp-1', account_id: 'acc-1', format: 'camt', file_name: 'x.xml', added: 2, skipped: 1, adopted: 0, created_at: '2026-11-03T10:00:00Z' }])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [
      bankTransaction(),
      bankTransaction({ id: 'tx-2', source: 'manual', amount_minor: -450, counterparty_name: '', description: 'coffee beans', import_id: null }),
    ], meta: { total: 2, page: 1, per_page: 50 } })
    vi.mocked(api.deleteTransaction).mockResolvedValue()
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    const fromFile = (await screen.findByText('Example Client B.V.')).closest('tr')!
    expect(within(fromFile).getByText('From a statement')).toBeInTheDocument()
    expect(within(fromFile).queryByRole('button', { name: 'Edit' })).toBeNull()
    const typed = screen.getByText('coffee beans').closest('tr')!
    expect(within(typed).getByText('-€4.50')).toBeInTheDocument()
    expect(screen.getByText(/CAMT \(ISO 20022\): 2 added, 1 already there/)).toBeInTheDocument()
    expect(screen.getByText(/set up the chart of accounts/)).toBeInTheDocument()

    await userEvent.click(within(typed).getByRole('button', { name: 'Delete' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(api.deleteTransaction).toHaveBeenCalledWith('t', 'tx-2'))

    vi.mocked(api.undoImport).mockResolvedValue()
    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    const ask = await screen.findByRole('alertdialog')
    expect(within(ask).getByText('Undo this import? Its 2 transactions are removed.')).toBeInTheDocument()
    await userEvent.click(within(ask).getByRole('button', { name: 'Undo import' }))
    await waitFor(() => expect(api.undoImport).toHaveBeenCalledWith('t', 'imp-1'))
  })

  it('says why an account with bookings cannot be deleted', async () => {
    vi.mocked(api.getAccount).mockResolvedValue(bankAccount({ transactions: 0 }))
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
    vi.mocked(api.listImports).mockResolvedValue([])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
    vi.mocked(api.deleteAccount).mockRejectedValue(new CodedApiError('BANK_ACCOUNT_HAS_BOOKINGS', 'this account has bookings in the ledger'))
    const onBack = vi.fn()
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={onBack} />, '/bank/acc-1')

    await userEvent.click(await screen.findByRole('button', { name: 'Delete account' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Delete account' }))

    expect(await screen.findByText('This account has bookings in the ledger, so it cannot be deleted. Make it inactive instead.')).toBeInTheDocument()
    expect(onBack).not.toHaveBeenCalled()
  })

  it('links a booked account to its movements in the books', async () => {
    const stripe = bankAccount({ id: 'acc-3', name: 'Stripe balance', kind: 'payment_provider', provider: 'stripe', iban: '',
      ledger_account_id: 'la-3', balance_minor: 2400, transactions: 3 })
    vi.mocked(api.getAccount).mockResolvedValue(stripe)
    vi.mocked(api.listAccounts).mockResolvedValue([stripe])
    vi.mocked(api.listImports).mockResolvedValue([])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
    renderAt(<BankAccountPage token="t" id="acc-3" onBack={vi.fn()} />, '/bank/acc-3')

    const link = await screen.findByRole('link', { name: /In the books/ })
    expect(link).toHaveAttribute('href', '/bookkeeping/accounts/la-3')
    expect(screen.getByText('€24.00')).toBeInTheDocument()
    expect(screen.queryByText(/not booked/)).toBeNull()
  })

  it('reads payout reports into a payment provider account, and only there', async () => {
    const stripe = bankAccount({ id: 'acc-3', name: 'Stripe balance', kind: 'payment_provider', provider: 'stripe', iban: '' })
    vi.mocked(api.getAccount).mockResolvedValue(stripe)
    vi.mocked(api.listAccounts).mockResolvedValue([stripe])
    vi.mocked(api.listImports).mockResolvedValue([])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
    const { unmount } = renderAt(<BankAccountPage token="t" id="acc-3" onBack={vi.fn()} />, '/bank/acc-3')

    await userEvent.click(await screen.findByRole('button', { name: /Import payouts/ }))
    expect(screen.getByRole('heading', { name: 'Import a payout report' })).toBeInTheDocument()
    expect(api.listPayouts).toHaveBeenCalledWith('t', 'acc-3', { page: 1, per_page: 20 })
    unmount()

    vi.mocked(api.getAccount).mockResolvedValue(bankAccount())
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')
    await screen.findByRole('button', { name: /Import statement/ })
    expect(screen.queryByRole('button', { name: /Import payouts/ })).toBeNull()
  })

  it('filters by direction and types in a cash payment', async () => {
    vi.mocked(api.getAccount).mockResolvedValue(bankAccount({ kind: 'cash', iban: '' }))
    vi.mocked(api.listAccounts).mockResolvedValue([])
    vi.mocked(api.listImports).mockResolvedValue([])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
    vi.mocked(api.createTransaction).mockResolvedValue(bankTransaction({ source: 'manual' }))
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    await screen.findByText(/No transactions yet/)
    await userEvent.click(within(screen.getByRole('group', { name: 'Show' })).getByRole('button', { name: 'Money out' }))
    await waitFor(() => expect(api.listTransactions).toHaveBeenLastCalledWith('t', expect.objectContaining({ direction: 'out', account_id: 'acc-1' })))

    await userEvent.click(screen.getByRole('button', { name: 'Add transaction' }))
    const dialog = screen.getByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Amount'), '12,50')
    await userEvent.type(within(dialog).getByLabelText('Description'), 'milk')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.createTransaction).toHaveBeenCalledWith('t', 'acc-1', expect.objectContaining({ amount_minor: -1250, description: 'milk' })))
  })
})

describe('BankAccountPage duplicates and balance check', () => {
  it('says when a pair agrees on amount and date only (#127)', async () => {
    vi.mocked(api.getAccount).mockResolvedValue(bankAccount())
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
    vi.mocked(api.listImports).mockResolvedValue([])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
    const keep = bankTransaction({ id: 'tx-keep', source: 'api', description: '', counterparty_name: '' })
    const drop = bankTransaction({ id: 'tx-drop', source: 'manual', import_id: null, description: '', counterparty_name: '' })
    vi.mocked(api.listDuplicates).mockResolvedValue([{ keep, drop, reason: 'amount_and_date' }])
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    const panel = await screen.findByRole('region', { name: 'Possible duplicates' })
    await userEvent.click(within(panel).getByRole('button', { name: 'Show' }))
    expect(within(panel).getByTestId('duplicate-reason')).toHaveTextContent('Only amount and date agree: check before merging')
  })


  beforeEach(() => {
    vi.mocked(api.getAccount).mockResolvedValue(bankAccount())
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
    vi.mocked(api.listImports).mockResolvedValue([])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
  })

  it('lists possible duplicates and merges a pair after confirming', async () => {
    const keep = bankTransaction({ id: 'tx-keep', source: 'manual', import_id: null, linked_minor: 2500, state: 'matched' })
    const drop = bankTransaction({ id: 'tx-drop', source: 'api', booking_date: '2026-11-04', counterparty_name: 'EXAMPLE CLIENT' })
    vi.mocked(api.listDuplicates).mockResolvedValueOnce([{ keep, drop, reason: 'alike_text' }]).mockResolvedValue([])
    vi.mocked(api.mergeTransactions).mockResolvedValue(keep)
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    const panel = await screen.findByRole('region', { name: 'Possible duplicates' })
    expect(within(panel).getByText('Possible duplicates (1)')).toBeInTheDocument()
    await userEvent.click(within(panel).getByRole('button', { name: 'Show' }))
    const pair = within(panel).getByTestId('duplicate-pair')
    expect(within(pair).getByText('Keep')).toBeInTheDocument()
    expect(within(pair).getByText('Remove')).toBeInTheDocument()
    expect(within(pair).getAllByRole('link')[1]).toHaveAttribute('href', '/bank/acc-1?tx=tx-drop')
    expect(within(pair).getByTestId('duplicate-reason')).toHaveTextContent('Alike name and description')

    await userEvent.click(within(pair).getByRole('button', { name: 'Merge' }))
    const ask = await screen.findByRole('alertdialog')
    expect(within(ask).getByText('Merge these two transactions?')).toBeInTheDocument()
    await userEvent.click(within(ask).getByRole('button', { name: 'Merge' }))
    await waitFor(() => expect(api.mergeTransactions).toHaveBeenCalledWith('t', 'tx-keep', 'tx-drop'))
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Possible duplicates' })).not.toBeInTheDocument())
  })

  it('shows the difference with the balance the bank reported', async () => {
    vi.mocked(api.getBalanceCheck).mockResolvedValue({ check: { reported_minor: 100000, reported_on: '2026-11-30', own_minor: 125000, difference_minor: 25000 }, unusable_balance_types: [] })
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    const note = (await screen.findByText('Balance differs from the bank.')).closest('p')!
    expect(within(note).getByText('€250.00')).toBeInTheDocument()
    expect(within(note).getByText('€1,000.00')).toBeInTheDocument()
  })

  it('links a missing opening balance to the Opening balance page (#327)', async () => {
    vi.mocked(api.getAccount).mockResolvedValue(bankAccount({ ledger_account_id: 'la-1', balance_minor: 1500, statement_balance_minor: 51500, missing_opening_minor: 50000 }))
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    const link = await screen.findByRole('link', { name: 'Set the opening balance' })
    expect(link).toHaveAttribute('href', '/bookkeeping/opening-balance')
  })

  it('says nothing when the balances agree', async () => {
    vi.mocked(api.getBalanceCheck).mockResolvedValue({ check: { reported_minor: 125000, reported_on: '2026-11-30', own_minor: 125000, difference_minor: 0 }, unusable_balance_types: [] })
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')
    await screen.findByText(/No transactions yet/)
    expect(screen.queryByText('Balance differs from the bank.')).not.toBeInTheDocument()
  })

  it('says when the bank gives no booked balance, with its types (#328)', async () => {
    vi.mocked(api.getBalanceCheck).mockResolvedValue({ check: null, unusable_balance_types: ['ITAV', 'XPCD'] })
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    expect(await screen.findByText(/the bank gives no booked balance, only ITAV, XPCD/)).toBeInTheDocument()
  })
})

describe('BankAccountPage review', () => {
  const proposal: MatchProposal = {
    id: 'prop-1', kind: 'incoming', document_id: 'doc-1', label: '2026-985941', party_name: 'Example Software B.V.',
    reasons: ['number', 'amount'], created_at: '2026-12-01T10:00:00Z',
    transaction: bankTransaction({ id: 'tx-9', amount_minor: -25000, counterparty_name: 'Example Software BV', description: 'Invoice payment' }),
  }
  function page(...data: MatchProposal[]) { return { data, meta: { total: data.length, page: 1, per_page: 50 } } }

  beforeEach(() => {
    vi.mocked(api.getAccount).mockResolvedValue(bankAccount())
    vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
    vi.mocked(api.listImports).mockResolvedValue([])
    vi.mocked(api.listTransactions).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
  })

  it('counts what is to review and confirms or rejects a proposal', async () => {
    vi.mocked(api.listProposals).mockResolvedValue(page(proposal, { ...proposal, id: 'prop-2', label: '2026-0002' }))
    vi.mocked(api.confirmProposal).mockResolvedValue({ transaction: proposal.transaction, payments: [], allocations: [] })
    vi.mocked(api.rejectProposal).mockResolvedValue()
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    const tab = within(screen.getByRole('group', { name: 'Matched' })).getByRole('button', { name: /To review/ })
    await waitFor(() => expect(tab).toHaveTextContent('2'))
    await userEvent.click(tab)

    const row = (await screen.findByText(/2026-985941/)).closest('tr')!
    expect(within(row).getByText('Example Software BV')).toBeInTheDocument()
    expect(within(row).getByText('number in the text')).toBeInTheDocument()
    expect(within(row).getByText('same amount')).toBeInTheDocument()
    await userEvent.click(within(row).getByRole('button', { name: 'Confirm 2026-985941' }))
    await waitFor(() => expect(api.confirmProposal).toHaveBeenCalledWith('t', 'prop-1'))

    await userEvent.click(screen.getByRole('button', { name: 'Reject 2026-0002' }))
    await waitFor(() => expect(api.rejectProposal).toHaveBeenCalledWith('t', 'prop-2'))
  })

  it('confirms all on the page and says what was skipped', async () => {
    vi.mocked(api.listProposals).mockResolvedValue(page(proposal, { ...proposal, id: 'prop-2', label: '2026-0002' }))
    vi.mocked(api.confirmProposals).mockResolvedValue({ confirmed: 1, skipped: 1 })
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    await userEvent.click(await screen.findByRole('button', { name: /To review/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Confirm all (2)' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Confirm' }))

    await waitFor(() => expect(api.confirmProposals).toHaveBeenCalledWith('t', ['prop-1', 'prop-2']))
    expect(await screen.findByText('1 match confirmed. 1 no longer fitted and was taken away.')).toBeInTheDocument()
  })

  it('looks for matches among the open transactions', async () => {
    vi.mocked(api.searchProposals).mockResolvedValue({ checked: 40, added: 3, dropped: 0, open: 5 })
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')

    await userEvent.click(await screen.findByRole('button', { name: 'Look for matches' }))

    expect(await screen.findByText('Looked at 40 open transactions: 3 new proposals, 5 to review.')).toBeInTheDocument()
    expect(api.searchProposals).toHaveBeenCalledWith('t')
  })

  it('shows an empty review list', async () => {
    renderAt(<BankAccountPage token="t" id="acc-1" onBack={vi.fn()} />, '/bank/acc-1')
    await userEvent.click(await screen.findByRole('button', { name: /To review/ }))
    expect(await screen.findByText(/Nothing to review/)).toBeInTheDocument()
  })
})

describe('mappingOf', () => {
  it('needs a date and either an amount or debit and credit', () => {
    expect(mappingOf({ 0: 'date' }, 'comma', false, 'yyyy-mm-dd', 1)).toBeNull()
    expect(mappingOf({ 0: 'date', 1: 'debit' }, 'comma', false, 'yyyy-mm-dd', 1)).toBeNull()
    expect(mappingOf({ 0: 'date', 1: 'amount', 2: 'debit', 3: 'credit' }, 'comma', false, 'yyyy-mm-dd', 1)).toBeNull()
    expect(mappingOf({ 0: 'date', 2: 'amount', 1: 'description' }, 'semicolon', true, 'dd-mm-yyyy', 1)).toEqual({
      delimiter: 'semicolon', decimal_comma: true, date_format: 'dd-mm-yyyy', skip_rows: 1, date_column: 0, amount_column: 2,
      debit_column: null, credit_column: null, counterparty_column: null, iban_column: null, description_column: 1, reference_column: null, payout_column: null, fee_column: null, type_column: null,
    })
  })
})
