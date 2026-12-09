// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { bankAccount, bankTransaction } from './fixtures'

vi.mock('../api', () => ({
  listAccounts: vi.fn(), getAccount: vi.fn(), createAccount: vi.fn(), updateAccount: vi.fn(), deleteAccount: vi.fn(),
  listTransactions: vi.fn(), createTransaction: vi.fn(), updateTransaction: vi.fn(), deleteTransaction: vi.fn(),
  listImports: vi.fn(), undoImport: vi.fn(), getMapping: vi.fn(), saveMapping: vi.fn(), previewStatement: vi.fn(), importStatement: vi.fn(),
}))
import * as api from '../api'
import { BankAccounts } from '../BankAccounts'
import { BankAccountPage } from '../BankAccountPage'
import { mappingOf } from '../ImportDialog'

beforeEach(() => vi.clearAllMocks())

describe('BankAccounts', () => {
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
    vi.mocked(api.listImports).mockResolvedValue([{ id: 'imp-1', account_id: 'acc-1', format: 'camt', file_name: 'x.xml', added: 2, skipped: 1, created_at: '2026-11-03T10:00:00Z' }])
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

describe('mappingOf', () => {
  it('needs a date and either an amount or debit and credit', () => {
    expect(mappingOf({ 0: 'date' }, 'comma', false, 'yyyy-mm-dd', 1)).toBeNull()
    expect(mappingOf({ 0: 'date', 1: 'debit' }, 'comma', false, 'yyyy-mm-dd', 1)).toBeNull()
    expect(mappingOf({ 0: 'date', 1: 'amount', 2: 'debit', 3: 'credit' }, 'comma', false, 'yyyy-mm-dd', 1)).toBeNull()
    expect(mappingOf({ 0: 'date', 2: 'amount', 1: 'description' }, 'semicolon', true, 'dd-mm-yyyy', 1)).toEqual({
      delimiter: 'semicolon', decimal_comma: true, date_format: 'dd-mm-yyyy', skip_rows: 1, date_column: 0, amount_column: 2,
      debit_column: null, credit_column: null, counterparty_column: null, iban_column: null, description_column: 1, reference_column: null,
    })
  })
})
