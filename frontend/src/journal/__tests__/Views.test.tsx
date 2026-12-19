// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { entry, ledger } from './fixtures'

vi.mock('../../suppliers/api', () => ({ listSuppliers: vi.fn(() => Promise.resolve([])) }))
vi.mock('../../search/api', () => ({ globalSearch: vi.fn() }))
vi.mock('../../fixedassets/api', () => ({ getAsset: vi.fn(async () => ({ id: 'a-1', name: 'Delivery van', purchase_date: '2026-03-15', cost_minor: 1000000, book_value_minor: 775000 })) }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ default_currency: 'EUR' })) }))
vi.mock('../../bank/api', () => ({ getTransaction: vi.fn(() => new Promise(() => {})), getAccount: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../api', () => ({
  listEntries: vi.fn(), getEntry: vi.fn(), createEntry: vi.fn(), reverseEntry: vi.fn(),
  getOpening: vi.fn(), setOpening: vi.fn(), accountLines: vi.fn(), trialBalance: vi.fn(),
  getPeriodLock: vi.fn(async () => ({})), getPeriods: vi.fn(), setVATFrequency: vi.fn(), closingPreview: vi.fn(), closeYear: vi.fn(),
  reopenYear: vi.fn(),
}))
import * as api from '../api'
import { AccountPage } from '../AccountPage'
import { EntryPage } from '../EntryPage'
import type { LedgerAccount } from '../../bookkeeping/types'
import { globalSearch } from '../../search/api'
import { listSuppliers } from '../../suppliers/api'
import type { Supplier } from '../../suppliers/types'
import { OpeningBalanceView } from '../OpeningBalanceView'
import { ErrorToasts } from '../../components/common/errorToast'
import { TrialBalanceView } from '../TrialBalanceView'

beforeEach(() => vi.clearAllMocks())

describe('EntryPage', () => {
  function show(e = entry(), canPost = true) {
    vi.mocked(api.getEntry).mockResolvedValue(e)
    const props = { onBack: vi.fn(), onOpen: vi.fn(), onAccount: vi.fn() }
    renderAt(<EntryPage token="t" id={e.id} accounts={ledger} currency="EUR" canPost={canPost} {...props} />, '/bookkeeping')
    return props
  }

  it('shows the lines, debits and credits', async () => {
    const props = show()
    const table = (await screen.findByRole('table'))
    const rows = within(table).getAllByRole('row')
    expect(within(rows[1]).getByText('1100 Bank')).toBeInTheDocument()
    expect(within(rows[1]).getByText('till')).toBeInTheDocument()
    expect(within(rows[2]).getByText('€100.00')).toBeInTheDocument()
    await userEvent.click(within(rows[2]).getByRole('button', { name: '8000 Sales' }))
    expect(props.onAccount).toHaveBeenCalledWith('sales')
  })

  it('links the customer or supplier a line is booked on', async () => {
    show(entry({ lines: [
      { id: 'l1', position: 0, ledger_account_id: 'bank', debit_minor: 100, credit_minor: 0, description: '', customer_id: 'c1', party_name: 'Jan Voorbeeld' },
      { id: 'l2', position: 1, ledger_account_id: 'sales', debit_minor: 0, credit_minor: 100, description: '', supplier_id: 's1', party_name: 'Groothandel' },
      { id: 'l3', position: 2, ledger_account_id: 'vat', debit_minor: 0, credit_minor: 0, description: '', party_name: 'Removed party' },
    ] }))
    expect(await screen.findByRole('link', { name: 'Jan Voorbeeld' })).toHaveAttribute('href', '/customers/c1')
    expect(screen.getByRole('link', { name: 'Groothandel' })).toHaveAttribute('href', '/suppliers/s1')
    expect(screen.getByText('Removed party').closest('a')).toBeNull()
  })

  it('reverses an entry made by hand', async () => {
    vi.mocked(api.reverseEntry).mockResolvedValue(entry({ id: 'rev', kind: 'reversal', reverses_entry_id: 'e1' }))
    const props = show()
    await userEvent.click(await screen.findByRole('button', { name: 'Reverse' }))
    const dialog = screen.getByRole('dialog')
    const date = within(dialog).getByLabelText('Date of the reversal')
    expect(date).toHaveAttribute('min', '2026-03-31')
    await userEvent.clear(date)
    await userEvent.type(date, '2026-04-15')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Post reversal' }))
    await waitFor(() => expect(api.reverseEntry).toHaveBeenCalledWith('t', 'e1', '2026-04-15'))
    expect(props.onOpen).toHaveBeenCalledWith('rev')
  })

  it('moves the reversal of an entry in a locked period to the first open day', async () => {
    vi.mocked(api.getPeriodLock).mockResolvedValueOnce({ locked_until: '2026-06-30', first_open_date: '2026-07-01' })
    show()
    await userEvent.click(await screen.findByRole('button', { name: 'Reverse' }))
    const dialog = screen.getByRole('dialog')
    const date = within(dialog).getByLabelText('Date of the reversal')
    await waitFor(() => expect(date).toHaveAttribute('min', '2026-07-01'))
    expect((date as HTMLInputElement).value >= '2026-07-01').toBe(true)
    expect(within(dialog).getByText(/so the reversal goes on/)).toBeInTheDocument()
  })

  it('offers no reversal for reversed, automatic or read-only entries, and links both ways', async () => {
    const props = show(entry({ reversed_by_entry_id: 'rev' }))
    await screen.findByText('This entry is reversed and no longer counts.')
    expect(screen.queryByRole('button', { name: 'Reverse' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Open the reversal' }))
    expect(props.onOpen).toHaveBeenCalledWith('rev')
  })

  it('shows the cards of the entry it reverses and of its reversal', async () => {
    show(entry({ reverses_entry_id: 'e0', reversed_by_entry_id: 'rev' }))
    await expectHoverCard(await screen.findByRole('button', { name: 'Open the reversal' }), '/bookkeeping/entries/rev')
    await expectHoverCard(screen.getByRole('button', { name: 'Open the reversed entry' }), '/bookkeeping/entries/e0')
  })

  it('says a late document in a filed VAT period is booked as a correction of that return', async () => {
    show(entry({ kind: 'auto', entry_date: '2026-04-01', document_date: '2026-03-20',
      corrects_vat_period: { id: 'vp1', start_date: '2026-01-01', end_date: '2026-03-31' },
      source: { type: 'sales_invoice', id: 'i', version: 1, parent_id: null } }))
    const note = await screen.findByTestId('entry-document-date')
    expect(note).toHaveTextContent(/already filed/)
    expect(note).toHaveTextContent(/as a correction of that return/)
  })

  it('says why an entry is booked after its document date when no VAT return is involved', async () => {
    show(entry({ kind: 'auto', entry_date: '2026-04-01', document_date: '2026-03-20',
      source: { type: 'sales_invoice', id: 'i', version: 1, parent_id: null } }))
    expect(await screen.findByTestId('entry-document-date')).toHaveTextContent(/a date already closed/)
  })

  it('shows the card of the asset an entry comes from', async () => {
    show(entry({ kind: 'auto', source: { type: 'asset_depreciation', id: 'dep-1', version: 1, parent_id: 'a-1' } }))
    await expectHoverCard(await screen.findByRole('link', { name: 'Open the document' }), '/assets/a-1')
  })

  it('names the document an automatic entry comes from, with a way to it', async () => {
    show(entry({ kind: 'auto', source: { type: 'sales_invoice', id: 'i', version: 2, parent_id: null } }))
    expect(await screen.findByText(/Posted from a Sales invoice \(version 2\)/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open the document' })).toHaveAttribute('href', '/invoices/i')
    expect(screen.queryByRole('button', { name: 'Reverse' })).not.toBeInTheDocument()
  })

  it('finds a bank transaction through its account', async () => {
    show(entry({ kind: 'auto', source: { type: 'bank_transaction', id: 'tx', version: 1, parent_id: 'acc' } }))
    expect(await screen.findByRole('link', { name: 'Open the document' })).toHaveAttribute('href', '/bank/acc?tx=tx')
    await expectHoverCard(screen.getByRole('link', { name: 'Open the document' }), '/bank/transactions/tx')
  })

  it('has no Reverse for read-only users', async () => {
    show(entry(), false)
    await screen.findByRole('table')
    expect(screen.queryByRole('button', { name: 'Reverse' })).not.toBeInTheDocument()
  })
})

describe('TrialBalanceView', () => {
  it('shows balances, totals and that the books balance', async () => {
    vi.mocked(api.trialBalance).mockResolvedValue({
      rows: [
        { ledger_account_id: 'bank', code: '1100', name: 'Bank', type: 'liquid_assets', opening_minor: 1000, debit_minor: 12100, credit_minor: 0, closing_minor: 13100 },
        { ledger_account_id: 'sales', code: '8000', name: 'Sales', type: 'revenue', opening_minor: -1000, debit_minor: 0, credit_minor: 12100, closing_minor: -13100 },
      ],
      totals: { opening_minor: 0, debit_minor: 12100, credit_minor: 12100, closing_minor: 0 },
    })
    const onAccount = vi.fn()
    renderAt(<TrialBalanceView token="t" currency="EUR" onAccount={onAccount} />, '/bookkeeping')
    const year = new Date().getFullYear()
    await waitFor(() => expect(api.trialBalance).toHaveBeenCalledWith('t', { from: `${year}-01-01`, to: `${year}-12-31` }))
    const bank = (await screen.findByRole('button', { name: 'Bank' })).closest('tr')!
    expect(within(bank).getByText('€131.00')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Debits equal credits.')
    await userEvent.click(within(bank).getByRole('button', { name: 'Bank' }))
    expect(onAccount).toHaveBeenCalledWith('bank', { from: `${year}-01-01`, to: `${year}-12-31` })
  })

  it('says when nothing is posted', async () => {
    vi.mocked(api.trialBalance).mockResolvedValue({ rows: [], totals: { opening_minor: 0, debit_minor: 0, credit_minor: 0, closing_minor: 0 } })
    renderAt(<TrialBalanceView token="t" currency="EUR" onAccount={vi.fn()} />, '/bookkeeping')
    expect(await screen.findByText('Nothing posted up to the end of this period.')).toBeInTheDocument()
  })
})

describe('AccountPage', () => {
  it('shows the period summary and the running balance', async () => {
    vi.mocked(api.accountLines).mockResolvedValue({
      data: {
        opening_minor: 1000, debit_minor: 12100, credit_minor: 500, closing_minor: 12600,
        lines: [
          { entry_id: 'e1', entry_kind: 'manual', entry_date: '2026-03-02', entry_description: 'Cash sale', description: 'till', debit_minor: 12100, credit_minor: 0, balance_minor: 13100 },
          { entry_id: 'e2', entry_kind: 'opening', entry_date: '2026-03-05', entry_description: '', description: '', debit_minor: 0, credit_minor: 500, balance_minor: 12600 },
        ],
      },
      meta: { total: 2, page: 1, per_page: 100 },
    })
    const onEntry = vi.fn()
    renderAt(<AccountPage token="t" id="bank" accounts={ledger} currency="EUR" initial={{ from: '2026-03-01', to: '2026-03-31' }} onBack={vi.fn()} onEntry={onEntry} />, '/bookkeeping')
    expect(await screen.findByRole('heading', { name: '1100 Bank' })).toBeInTheDocument()
    await waitFor(() => expect(api.accountLines).toHaveBeenCalledWith('t', 'bank', expect.objectContaining({ from: '2026-03-01', to: '2026-03-31', page: 1 })))
    const row = (await screen.findByText('Cash sale')).closest('tr')!
    expect(within(row).getByText('€131.00')).toBeInTheDocument()
    expect(screen.getByText('Opening balance')).toBeInTheDocument()
    await userEvent.click(row)
    expect(onEntry).toHaveBeenCalledWith('e1')
    await expectHoverCard(within(row).getByText('Cash sale'), '/bookkeeping/entries/e1')
  })
})

describe('OpeningBalanceView', () => {
  it('starts from the current opening balance and replaces it', async () => {
    vi.mocked(api.getOpening).mockResolvedValue(entry({ id: 'o1', kind: 'opening', entry_date: '2026-01-01' }))
    vi.mocked(api.setOpening).mockResolvedValue(entry({ id: 'o2', kind: 'opening', entry_date: '2026-01-01' }))
    renderAt(<OpeningBalanceView token="t" accounts={ledger} currency="EUR" canPost />, '/bookkeeping')
    expect(await screen.findByText(/Current opening balance, posted/)).toBeInTheDocument()
    expect(screen.getByLabelText('Account of line 1')).toHaveValue('bank')
    expect(screen.getByLabelText('Debit of line 1')).toHaveValue('121.00')
    expect(screen.getByLabelText('Start date')).toHaveValue('2026-01-01')

    await userEvent.clear(screen.getByLabelText('Debit of line 1'))
    await userEvent.type(screen.getByLabelText('Debit of line 1'), '100')
    await userEvent.click(screen.getByRole('button', { name: 'Remove line 3' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save opening balance' }))
    await waitFor(() => expect(api.setOpening).toHaveBeenCalledWith('t', '2026-01-01', [
      { ledger_account_id: 'bank', debit_minor: 10000, credit_minor: 0, description: 'till' },
      { ledger_account_id: 'sales', debit_minor: 0, credit_minor: 10000, description: '' },
    ]))
    expect(await screen.findByText('Opening balance saved.')).toBeInTheDocument()
  })

  // #210: a failed lock read is not "no lock": the shop sees it failed.
  it('says when the lock on the books could not be read', async () => {
    vi.mocked(api.getOpening).mockResolvedValue(null)
    vi.mocked(api.getPeriodLock).mockRejectedValueOnce(new Error('Lock unavailable'))
    renderAt(<><OpeningBalanceView token="t" accounts={ledger} currency="EUR" canPost /><ErrorToasts /></>, '/bookkeeping')
    expect(await screen.findByRole('alert')).toHaveTextContent('Lock unavailable')
    expect(screen.getByLabelText('Start date')).toHaveValue(`${new Date().getFullYear()}-01-01`)
  })

  it('splits what is owed by customer and supplier', async () => {
    vi.mocked(listSuppliers).mockResolvedValue([{ id: 's1', name: 'Groothandel' }] as Supplier[])
    vi.mocked(globalSearch).mockResolvedValue({ customers: [{ id: 'c1', display_name: 'Jan Voorbeeld', first_name: '', last_name: '', email: '' }] } as unknown as Awaited<ReturnType<typeof globalSearch>>)
    const opening = entry({ id: 'o1', kind: 'opening', entry_date: '2026-01-01', lines: [
      { id: 'l1', position: 0, ledger_account_id: 'debtors', debit_minor: 500, credit_minor: 0, description: '', customer_id: 'c0', party_name: 'Piet' },
      { id: 'l2', position: 1, ledger_account_id: 'creditors', debit_minor: 0, credit_minor: 500, description: '' },
    ] })
    vi.mocked(api.getOpening).mockResolvedValue(opening)
    vi.mocked(api.setOpening).mockResolvedValue(opening)
    const accounts: LedgerAccount[] = [...ledger,
      { id: 'debtors', code: '1300', name: 'Debtors', type: 'current_assets', taxonomy: '', role: 'debtors', archived: false },
      { id: 'creditors', code: '1400', name: 'Creditors', type: 'current_liabilities', taxonomy: '', role: 'creditors', archived: false }]
    renderAt(<OpeningBalanceView token="t" accounts={accounts} currency="EUR" canPost />, '/bookkeeping')

    const customer = await screen.findByRole('group', { name: 'Customer of line 1' })
    expect(within(customer).getByText('Piet')).toBeInTheDocument()
    await userEvent.click(within(customer).getByRole('button'))
    await userEvent.type(within(customer).getByRole('textbox'), 'jan')
    await userEvent.click(await within(customer).findByRole('button', { name: /Jan Voorbeeld/ }))
    await userEvent.click(screen.getByRole('combobox', { name: 'Supplier of line 2' }))
    await userEvent.click(screen.getByRole('option', { name: 'Groothandel' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save opening balance' }))
    await waitFor(() => expect(api.setOpening).toHaveBeenLastCalledWith('t', '2026-01-01', [
      { ledger_account_id: 'debtors', debit_minor: 500, credit_minor: 0, description: '', customer_id: 'c1' },
      { ledger_account_id: 'creditors', debit_minor: 0, credit_minor: 500, description: '', supplier_id: 's1' },
    ]))

    // Another account is nobody's: the customer goes with the old one.
    await userEvent.selectOptions(screen.getByLabelText('Account of line 1'), 'bank')
    expect(screen.queryByRole('group', { name: 'Customer of line 1' })).not.toBeInTheDocument()
  })

  it('dates a new opening balance on the day the books start', async () => {
    vi.mocked(api.getOpening).mockResolvedValue(null)
    vi.mocked(api.getPeriodLock).mockResolvedValueOnce({ books_from: '2026-07-01' })
    renderAt(<OpeningBalanceView token="t" accounts={ledger} currency="EUR" canPost />, '/bookkeeping')
    await waitFor(() => expect(screen.getByLabelText('Start date')).toHaveValue('2026-07-01'))
  })

  it('keeps 1 January when the books have no start day', async () => {
    vi.mocked(api.getOpening).mockResolvedValue(null)
    renderAt(<OpeningBalanceView token="t" accounts={ledger} currency="EUR" canPost />, '/bookkeeping')
    expect(await screen.findByText('No opening balance yet.')).toBeInTheDocument()
    expect(screen.getByLabelText('Start date')).toHaveValue(`${new Date().getFullYear()}-01-01`)
  })

  it('keeps the date of the current opening balance over the books start', async () => {
    vi.mocked(api.getOpening).mockResolvedValue(entry({ id: 'o1', kind: 'opening', entry_date: '2026-01-01' }))
    vi.mocked(api.getPeriodLock).mockResolvedValueOnce({ books_from: '2026-07-01' })
    renderAt(<OpeningBalanceView token="t" accounts={ledger} currency="EUR" canPost />, '/bookkeeping')
    expect(await screen.findByText(/Current opening balance, posted/)).toBeInTheDocument()
    expect(screen.getByLabelText('Start date')).toHaveValue('2026-01-01')
  })

  it('clears it after asking', async () => {
    vi.mocked(api.getOpening).mockResolvedValue(entry({ id: 'o1', kind: 'opening', entry_date: '2026-01-01' }))
    vi.mocked(api.setOpening).mockResolvedValue(null)
    renderAt(<OpeningBalanceView token="t" accounts={ledger} currency="EUR" canPost />, '/bookkeeping')
    await userEvent.click(await screen.findByRole('button', { name: 'Clear opening balance' }))
    const confirm = screen.getByRole('alertdialog')
    await userEvent.click(within(confirm).getByRole('button', { name: 'Clear opening balance' }))
    await waitFor(() => expect(api.setOpening).toHaveBeenCalledWith('t', '2026-01-01', []))
    expect(await screen.findByText('Opening balance cleared.')).toBeInTheDocument()
    expect(screen.getByText('No opening balance yet.')).toBeInTheDocument()
  })

  it('is read-only without rights', async () => {
    vi.mocked(api.getOpening).mockResolvedValue(null)
    renderAt(<OpeningBalanceView token="t" accounts={ledger} currency="EUR" canPost={false} />, '/bookkeeping')
    expect(await screen.findByText('Only owners and admins can post entries.')).toBeInTheDocument()
    expect(screen.getByLabelText('Account of line 1')).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Save opening balance' })).not.toBeInTheDocument()
  })
})
