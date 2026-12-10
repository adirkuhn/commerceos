// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LedgerAccount } from '../types'
import type { LedgerRoleStatus, Periods } from '../../journal/types'
import type { Oss } from '../../journal/vat/types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: auth.role } }) }))
vi.mock('../api', () => ({ listLedgerAccounts: vi.fn(), getChart: vi.fn(), confirmChart: vi.fn() }))
vi.mock('../../journal/api', () => ({ getPeriods: vi.fn(), listLedgerRoles: vi.fn(), assignLedgerRole: vi.fn(), setFiscalYearStart: vi.fn(), setVATFrequency: vi.fn() }))
vi.mock('../../journal/vat/api', () => ({ getOss: vi.fn(), setOssRegistration: vi.fn() }))
vi.mock('../../fixedassets/api', () => ({ setUpAssetAccounts: vi.fn() }))
// The stock books section has tests of its own.
vi.mock('../StockBooksSection', () => ({ StockBooksSection: () => <p>stock books</p> }))

import * as chartApi from '../api'
import * as journalApi from '../../journal/api'
import * as vatApi from '../../journal/vat/api'
import * as assetsApi from '../../fixedassets/api'
import { BookkeepingSettingsSection } from '../settings/BookkeepingSettingsSection'

const accounts: LedgerAccount[] = [
  { id: 'deb', code: '1300', name: 'Debtors', type: 'current_assets', taxonomy: '', role: 'debtors', archived: false },
  { id: 'deb2', code: '1310', name: 'Other receivables', type: 'current_assets', taxonomy: '', role: '', archived: false },
  { id: 'rev', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales', archived: false },
  { id: 'rev2', code: '8100', name: 'Services', type: 'revenue', taxonomy: '', role: '', archived: false },
]

function roles(): LedgerRoleStatus[] {
  return [
    { role: 'debtors', group: 'core', profit_and_loss: false, account: { id: 'deb', code: '1300', name: 'Debtors' }, in_use: false, rebooks: true },
    { role: 'sales', group: 'core', profit_and_loss: true, account: { id: 'rev', code: '8000', name: 'Sales' }, in_use: true, rebooks: false },
    { role: 'suspense', group: 'core', profit_and_loss: false, account: null, in_use: false, rebooks: false },
    { role: 'stock', group: 'stock', profit_and_loss: false, account: null, in_use: false, rebooks: false },
    { role: 'depreciation', group: 'assets', profit_and_loss: true, account: null, in_use: false, rebooks: false },
  ]
}

const periods: Periods = { years: [], vat_periods: [], vat_frequency: 'quarter', fiscal_year_start_month: 1, lock: {} } as unknown as Periods
const oss = { registered: false } as Oss

function show() {
  render(<MemoryRouter><BookkeepingSettingsSection /></MemoryRouter>)
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
  vi.mocked(chartApi.listLedgerAccounts).mockResolvedValue(accounts)
  vi.mocked(journalApi.listLedgerRoles).mockResolvedValue(roles())
  vi.mocked(journalApi.getPeriods).mockResolvedValue(periods)
  vi.mocked(vatApi.getOss).mockResolvedValue(oss)
  vi.mocked(chartApi.getChart).mockResolvedValue({ setup: { scheme: '', set_up_at: '2026-12-01T10:00:00Z', confirmed: true, reset_blocked_by: [] }, schemes: [] })
})

describe('BookkeepingSettingsSection', () => {
  it('lists each use with its account, flags the missing ones and says why they matter', async () => {
    show()
    const debtors = await screen.findByTestId('ledger-role-debtors')
    expect(debtors).toHaveTextContent('Owed by customers')
    expect(debtors).toHaveTextContent('1300 Debtors')
    const suspense = screen.getByTestId('ledger-role-suspense')
    expect(suspense).toHaveTextContent('No account')
    expect(suspense).toHaveTextContent('anything not yet matched waits here')
    expect(screen.getByText('3 uses have no account yet.')).toBeInTheDocument()
    expect(within(screen.getByTestId('ledger-role-sales')).getByText('Has entries made by hand or brought in, so it stays on this account.')).toBeInTheDocument()
    expect(within(screen.getByTestId('ledger-role-sales')).queryByRole('combobox')).not.toBeInTheDocument()
    expect(screen.getByText('stock books')).toBeInTheDocument()
  })

  it('says moving a use with only automatic entries books them again', async () => {
    show()
    expect(await within(await screen.findByTestId('ledger-role-debtors')).findByText(/books those documents again on the new account/)).toBeInTheDocument()
    expect(within(screen.getByTestId('ledger-role-sales')).queryByText(/books those documents again/)).not.toBeInTheDocument()
  })

  it('asks to start bookkeeping while the new chart is held', async () => {
    vi.mocked(chartApi.getChart).mockResolvedValue({ setup: { scheme: '', set_up_at: '2026-12-01T10:00:00Z', confirmed: false, reset_blocked_by: [] }, schemes: [] })
    vi.mocked(chartApi.confirmChart).mockResolvedValue(undefined)
    show()
    const banner = await screen.findByTestId('chart-held')
    expect(within(banner).queryByRole('link')).not.toBeInTheDocument()
    await userEvent.click(within(banner).getByRole('button', { name: 'Start bookkeeping' }))
    await waitFor(() => expect(chartApi.confirmChart).toHaveBeenCalledWith('t'))
  })

  it('offers only free accounts of the right kind and moves a use', async () => {
    vi.mocked(journalApi.assignLedgerRole).mockResolvedValue(roles()[0])
    show()
    const pick = await screen.findByRole('combobox', { name: 'Account for Owed by customers' })
    const options = within(pick).getAllByRole('option').map(o => o.textContent)
    expect(options).toContain('1310 Other receivables')
    expect(options).not.toContain('8100 Services')
    expect(options).not.toContain('8000 Sales')
    await userEvent.selectOptions(pick, 'deb2')
    await userEvent.click(within(screen.getByTestId('ledger-role-debtors')).getByRole('button', { name: 'Use this account' }))
    await waitFor(() => expect(journalApi.assignLedgerRole).toHaveBeenCalledWith('t', 'debtors', 'deb2'))
    await waitFor(() => expect(journalApi.listLedgerRoles).toHaveBeenCalledTimes(2))
  })

  it('shows a refusal in words', async () => {
    const { CodedApiError } = await import('../../api/codedApiError')
    vi.mocked(journalApi.assignLedgerRole).mockRejectedValue(new CodedApiError('LEDGER_ROLE_IN_USE', 'x'))
    show()
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Account for Owed by customers' }), 'deb2')
    await userEvent.click(screen.getByRole('button', { name: 'Use this account' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('entries made by hand or brought in')
  })

  it('adds the fixed asset accounts', async () => {
    vi.mocked(assetsApi.setUpAssetAccounts).mockResolvedValue({ ledger: true, complete: true, accounts: [] })
    show()
    await userEvent.click(await screen.findByRole('button', { name: 'Add the fixed asset accounts' }))
    await waitFor(() => expect(assetsApi.setUpAssetAccounts).toHaveBeenCalledWith('t', {}))
  })

  it('sets the start month, the VAT frequency and OSS registration', async () => {
    vi.mocked(journalApi.setFiscalYearStart).mockResolvedValue({ ...periods, fiscal_year_start_month: 7 })
    vi.mocked(journalApi.setVATFrequency).mockResolvedValue({ ...periods, vat_frequency: 'month' })
    vi.mocked(vatApi.setOssRegistration).mockResolvedValue({ ...oss, registered: true })
    show()
    const month = await screen.findByLabelText('Financial year starts in')
    expect(within(month).getAllByRole('option')).toHaveLength(12)
    await userEvent.selectOptions(month, '7')
    await waitFor(() => expect(journalApi.setFiscalYearStart).toHaveBeenCalledWith('t', 7))
    expect(month).toHaveValue('7')
    await userEvent.selectOptions(screen.getByLabelText('VAT return'), 'month')
    await waitFor(() => expect(journalApi.setVATFrequency).toHaveBeenCalledWith('t', 'month'))
    await userEvent.click(screen.getByLabelText('Registered for the one-stop shop (OSS)'))
    await waitFor(() => expect(vatApi.setOssRegistration).toHaveBeenCalledWith('t', true))
    expect(screen.getByRole('link', { name: 'OSS rates and returns' })).toHaveAttribute('href', '/bookkeeping/vat/oss')
  })

  it('reads only for other roles', async () => {
    auth.role = 'customer_user'
    show()
    expect(await screen.findByLabelText('Financial year starts in')).toBeDisabled()
    expect(screen.getByLabelText('Registered for the one-stop shop (OSS)')).toBeDisabled()
    expect(screen.queryByRole('combobox', { name: /Account for/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Add the fixed asset accounts' })).not.toBeInTheDocument()
  })

  it('points to the chart of accounts before it is set up', async () => {
    vi.mocked(chartApi.listLedgerAccounts).mockResolvedValue([])
    show()
    expect(await screen.findByRole('link', { name: 'Go to the chart of accounts' })).toHaveAttribute('href', '/settings/chart')
    expect(journalApi.listLedgerRoles).not.toHaveBeenCalled()
  })
})
