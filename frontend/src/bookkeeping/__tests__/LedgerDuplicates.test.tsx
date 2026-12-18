// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { LedgerAccount } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
vi.mock('../api', () => ({
  listLedgerAccountDuplicates: vi.fn(),
  previewLedgerAccountMerge: vi.fn(),
  mergeLedgerAccount: vi.fn(),
}))
import * as api from '../api'
import { LedgerDuplicates } from '../LedgerDuplicates'

const account = (over: Partial<LedgerAccount>): LedgerAccount =>
  ({ id: 'a', code: '4500', name: 'Office', type: 'expenses', taxonomy: '', role: '', archived: false, ...over }) as LedgerAccount

const a = account({})
const b = account({ id: 'b', code: '4510', name: 'office' })

beforeEach(() => vi.clearAllMocks())

describe('LedgerDuplicates', () => {
  it('lists the accounts that may be one twice, with what to do; no Merge without editing', async () => {
    vi.mocked(api.listLedgerAccountDuplicates).mockResolvedValue([
      { a: account({}), b: account({ id: 'b', code: '4510', name: 'office', archived: true }), reasons: ['same_name'] },
    ])
    renderAt(<LedgerDuplicates accounts={[]} />, '/settings/chart')
    expect(await screen.findByText(/1 pair of accounts may be one account twice/)).toBeInTheDocument()
    expect(screen.getByTestId('ledger-duplicate')).toHaveTextContent('4500 Office')
    expect(screen.getByTestId('ledger-duplicate')).toHaveTextContent('4510 office (archived)')
    expect(screen.getByText(/can be merged while the one to remove has no bookings/)).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('shows nothing without pairs', async () => {
    vi.mocked(api.listLedgerAccountDuplicates).mockResolvedValue([])
    renderAt(<LedgerDuplicates accounts={[]} />, '/settings/chart')
    await waitFor(() => expect(api.listLedgerAccountDuplicates).toHaveBeenCalled())
    expect(screen.queryByText(/may be one account twice/)).not.toBeInTheDocument()
  })

  it('merges after a confirm that names both accounts and what moves', async () => {
    vi.mocked(api.listLedgerAccountDuplicates).mockResolvedValue([{ a, b, reasons: ['same_name'] }])
    vi.mocked(api.previewLedgerAccountMerge).mockImplementation(async (_t, from, into) => ({
      from: from === 'b' ? b : a, into: into === 'a' ? a : b,
      moves: [{ ref: 'bank_rules', count: 2 }, { ref: 'invoice_lines', count: 1 }], blocks: [], refusal: '',
    }))
    vi.mocked(api.mergeLedgerAccount).mockResolvedValue({ from: b, into: a, moves: [], blocks: [], refusal: '' })
    const onMerged = vi.fn()
    renderAt(<LedgerDuplicates accounts={[]} canEdit onMerged={onMerged} />, '/settings/chart')

    await userEvent.click(await screen.findByRole('button', { name: 'Merge 4500 Office and 4510 office' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText(/4510 office is deleted, and what names it moves to 4500 Office/)).toBeInTheDocument()
    expect(await within(dialog).findByTestId('ledger-merge-moves')).toHaveTextContent('Bank rules2')
    expect(within(dialog).getByTestId('ledger-merge-moves')).toHaveTextContent('Invoice lines1')
    expect(api.previewLedgerAccountMerge).toHaveBeenLastCalledWith('t', 'b', 'a')

    await userEvent.click(within(dialog).getByLabelText('4510 office'))
    await waitFor(() => expect(api.previewLedgerAccountMerge).toHaveBeenLastCalledWith('t', 'a', 'b'))
    await userEvent.click(within(dialog).getByLabelText('4500 Office'))
    await waitFor(() => expect(api.previewLedgerAccountMerge).toHaveBeenLastCalledWith('t', 'b', 'a'))

    await userEvent.click(await within(dialog).findByRole('button', { name: /^Merge$/ }))
    await waitFor(() => expect(api.mergeLedgerAccount).toHaveBeenCalledWith('t', 'b', 'a'))
    expect(onMerged).toHaveBeenCalled()
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
  })

  it('refuses an account with bookings and says to archive it', async () => {
    vi.mocked(api.listLedgerAccountDuplicates).mockResolvedValue([{ a, b, reasons: ['same_name'] }])
    vi.mocked(api.previewLedgerAccountMerge).mockResolvedValue({
      from: b, into: a, moves: [{ ref: 'bank_rules', count: 1 }], blocks: [{ ref: 'journal_lines', count: 4 }], refusal: 'LEDGER_MERGE_ACCOUNT_USED',
    })
    renderAt(<LedgerDuplicates accounts={[]} canEdit />, '/settings/chart')

    await userEvent.click(await screen.findByRole('button', { name: /^Merge 4500/ }))
    const dialog = await screen.findByRole('alertdialog')
    expect(await within(dialog).findByTestId('ledger-merge-blocks')).toHaveTextContent('Journal lines4')
    expect(within(dialog).getByRole('alert')).toHaveTextContent(/Archive it instead/)
    expect(within(dialog).getByRole('button', { name: /^Merge$/ })).toBeDisabled()
    expect(api.mergeLedgerAccount).not.toHaveBeenCalled()
  })
})
