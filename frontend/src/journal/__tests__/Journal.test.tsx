// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { entry, ledger } from './fixtures'

vi.mock('../api', () => ({
  listEntries: vi.fn(), getEntry: vi.fn(), createEntry: vi.fn(), reverseEntry: vi.fn(),
  getOpening: vi.fn(), setOpening: vi.fn(), accountLines: vi.fn(), trialBalance: vi.fn(),
  getPeriodLock: vi.fn(async () => ({})), getPeriods: vi.fn(), setVATFrequency: vi.fn(), closingPreview: vi.fn(), closeYear: vi.fn(),
  reopenYear: vi.fn(),
}))
vi.mock('../posting', async importOriginal => ({
  ...await importOriginal<object>(),
  getPostingStatus: vi.fn(), listPostingProblems: vi.fn(), retryPostingProblem: vi.fn(), requestPostingCatchUp: vi.fn(),
}))
import * as api from '../api'
import * as posting from '../posting'
import { JournalList } from '../JournalList'

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(posting.getPostingStatus).mockResolvedValue({ ledger: true, moneybird_auto_sync: false, problems: 0 })
  vi.mocked(posting.listPostingProblems).mockResolvedValue([])
  vi.mocked(api.listEntries).mockResolvedValue({ data: [entry(), entry({ id: 'e2', kind: 'reversal', description: '', reverses_entry_id: 'e0', lines: entry().lines })], meta: { total: 2, page: 1, per_page: 50 } })
})

function show(canPost = true) {
  const onOpen = vi.fn()
  renderAt(<JournalList token="t" accounts={ledger} currency="EUR" canPost={canPost} onTab={vi.fn()} onOpen={onOpen} />, '/bookkeeping')
  return onOpen
}

async function pick(dialog: HTMLElement, n: number, account: string, side: 'Debit' | 'Credit', amount: string) {
  await userEvent.selectOptions(within(dialog).getByLabelText(`Account of line ${n}`), account)
  await userEvent.type(within(dialog).getByLabelText(`${side} of line ${n}`), amount)
}

describe('JournalList', () => {
  it('lists entries with their kind, accounts and amount', async () => {
    const onOpen = show()
    const row = (await screen.findByText('Cash sale')).closest('tr')!
    expect(within(row).getByText('By hand')).toBeInTheDocument()
    expect(within(row).getByText('1100 Bank, 8000 Sales, 1600 VAT to pay')).toBeInTheDocument()
    expect(within(row).getByText('€121.00')).toBeInTheDocument()
    const reversal = screen.getAllByText('Reversal')
    expect(reversal.length).toBeGreaterThan(0)
    expect(screen.getByText('till')).toBeInTheDocument()

    await userEvent.click(within(row).getByRole('button', { name: 'Cash sale' }))
    expect(onOpen).toHaveBeenCalledWith('e1')
  })

  it('filters by kind and text, back to page 1', async () => {
    show()
    await screen.findByText('Cash sale')
    await userEvent.selectOptions(screen.getByLabelText('Kind'), 'opening')
    await waitFor(() => expect(api.listEntries).toHaveBeenLastCalledWith('t', expect.objectContaining({ kind: 'opening', page: 1 })))
    expect(screen.getByLabelText('Account')).toHaveDisplayValue('All accounts')
    await userEvent.selectOptions(screen.getByLabelText('Account'), '4000 Rent')
    await waitFor(() => expect(api.listEntries).toHaveBeenLastCalledWith('t', expect.objectContaining({ account_id: 'rent' })))
    await userEvent.type(screen.getByLabelText('Search descriptions'), 'rent')
    await waitFor(() => expect(api.listEntries).toHaveBeenLastCalledWith('t', expect.objectContaining({ q: 'rent' })))
  })

  it('posts an entry once it balances', async () => {
    vi.mocked(api.createEntry).mockResolvedValue(entry({ id: 'new' }))
    const onOpen = show()
    await userEvent.click(await screen.findByRole('button', { name: 'New entry' }))
    const dialog = screen.getByRole('dialog')
    await userEvent.type(within(dialog).getByLabelText('Description'), 'Accrual')
    await pick(dialog, 1, '4000 Rent', 'Debit', '500')
    await pick(dialog, 2, '1100 Bank', 'Credit', '450')
    expect(within(dialog).getByRole('status')).toHaveTextContent('Off by €50.00')

    await userEvent.click(within(dialog).getByRole('button', { name: 'Post entry' }))
    expect(within(dialog).getByRole('alert')).toHaveTextContent('Debits and credits must be equal.')
    expect(api.createEntry).not.toHaveBeenCalled()

    await userEvent.clear(within(dialog).getByLabelText('Credit of line 2'))
    await userEvent.type(within(dialog).getByLabelText('Credit of line 2'), '500,00')
    expect(within(dialog).getByRole('status')).toHaveTextContent('Balanced')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Post entry' }))

    await waitFor(() => expect(api.createEntry).toHaveBeenCalledWith('t', expect.objectContaining({
      description: 'Accrual',
      lines: [
        { ledger_account_id: 'rent', debit_minor: 50000, credit_minor: 0, description: '' },
        { ledger_account_id: 'bank', debit_minor: 0, credit_minor: 50000, description: '' },
      ],
    })))
    expect(onOpen).toHaveBeenCalledWith('new')
  })

  it('adds lines, and a debit clears the credit on the same line', async () => {
    show()
    await userEvent.click(await screen.findByRole('button', { name: 'New entry' }))
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByRole('button', { name: 'Remove line 1' })).toBeDisabled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add line' }))
    expect(within(dialog).getByLabelText('Account of line 3')).toBeInTheDocument()
    await userEvent.type(within(dialog).getByLabelText('Credit of line 3'), '5')
    await userEvent.type(within(dialog).getByLabelText('Debit of line 3'), '7')
    expect(within(dialog).getByLabelText('Credit of line 3')).toHaveValue('')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove line 3' }))
    expect(within(dialog).queryByLabelText('Account of line 3')).not.toBeInTheDocument()
  })

  it('shows the API error when posting fails', async () => {
    const { CodedApiError } = await import('../../api/codedApiError')
    vi.mocked(api.createEntry).mockRejectedValue(new CodedApiError('CHART_NOT_SET_UP', 'x'))
    show()
    await userEvent.click(await screen.findByRole('button', { name: 'New entry' }))
    const dialog = screen.getByRole('dialog')
    await pick(dialog, 1, '4000 Rent', 'Debit', '1')
    await pick(dialog, 2, '1100 Bank', 'Credit', '1')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Post entry' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Set up your chart of accounts first')
  })

  it('has no New entry for read-only users', async () => {
    show(false)
    await screen.findByText('Cash sale')
    expect(screen.queryByRole('button', { name: 'New entry' })).not.toBeInTheDocument()
  })
})
