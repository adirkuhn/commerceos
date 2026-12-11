// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { entry, ledger } from '../../journal/__tests__/fixtures'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'tok', user: { role: auth.role } }),
}))
vi.mock('../../bookkeeping/api', () => ({
  listLedgerAccounts: vi.fn(),
  getChart: vi.fn(async () => ({ setup: { scheme: '', set_up_at: '2026-01-01T00:00:00Z', confirmed: true, reset_blocked_by: [] }, schemes: [] })),
  confirmChart: vi.fn(),
}))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn() }))
vi.mock('../../journal/api', () => ({
  listEntries: vi.fn(), getEntry: vi.fn(), createEntry: vi.fn(), reverseEntry: vi.fn(),
  getOpening: vi.fn(), setOpening: vi.fn(), accountLines: vi.fn(), trialBalance: vi.fn(),
  getPeriodLock: vi.fn(async () => ({})), getPeriods: vi.fn(), setVATFrequency: vi.fn(), closingPreview: vi.fn(), closeYear: vi.fn(),
  reopenYear: vi.fn(),
}))
vi.mock('../../journal/vat/api', () => ({ listVatReturns: vi.fn(async () => []) }))
vi.mock('../../journal/reports/api', async importOriginal => ({
  ...await importOriginal<object>(),
  getProfitAndLoss: vi.fn(() => new Promise(() => {})),
}))
vi.mock('../../journal/posting', async importOriginal => ({
  ...await importOriginal<object>(),
  getPostingStatus: vi.fn(async () => ({ ledger: true, problems: 0 })),
  listPostingProblems: vi.fn(async () => []), retryPostingProblem: vi.fn(), requestPostingCatchUp: vi.fn(),
}))
import * as bookkeepingApi from '../../bookkeeping/api'
import * as settingsApi from '../../settings/api'
import * as journalApi from '../../journal/api'
import * as vatApi from '../../journal/vat/api'
import Bookkeeping from '../Bookkeeping'

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
  vi.mocked(bookkeepingApi.listLedgerAccounts).mockResolvedValue(ledger)
  vi.mocked(settingsApi.getTenantSettings).mockResolvedValue({ default_currency: 'EUR' } as Awaited<ReturnType<typeof settingsApi.getTenantSettings>>)
  vi.mocked(journalApi.listEntries).mockResolvedValue({ data: [entry()], meta: { total: 1, page: 1, per_page: 50 } })
  vi.mocked(journalApi.trialBalance).mockResolvedValue({ rows: [], totals: { opening_minor: 0, debit_minor: 0, credit_minor: 0, closing_minor: 0 } })
  vi.mocked(journalApi.getEntry).mockResolvedValue(entry())
})

describe('Bookkeeping page', () => {
  it('points to the chart of accounts until it is set up', async () => {
    vi.mocked(bookkeepingApi.listLedgerAccounts).mockResolvedValue([])
    renderAt(<Bookkeeping />, '/bookkeeping')
    expect(await screen.findByRole('link', { name: 'Set up the chart of accounts' })).toHaveAttribute('href', '/settings/chart')
    expect(journalApi.listEntries).not.toHaveBeenCalled()
  })

  it('opens the VAT returns first, with Advanced folded', async () => {
    renderAt(<Bookkeeping />, '/bookkeeping')
    expect(await screen.findByRole('heading', { level: 1, name: 'VAT returns' })).toBeInTheDocument()
    await waitFor(() => expect(vatApi.listVatReturns).toHaveBeenCalled())
    const nav = screen.getByRole('navigation', { name: 'Bookkeeping sections' })
    expect(within(nav).getByRole('button', { name: 'VAT returns' })).toHaveAttribute('aria-current', 'page')
    expect(within(nav).getByRole('button', { name: /Advanced/ })).toHaveAttribute('aria-expanded', 'false')
    expect(within(nav).queryByRole('button', { name: /^Journal/ })).not.toBeInTheDocument()
    expect(journalApi.listEntries).not.toHaveBeenCalled()
  })

  it('switches pages from the side navigation', async () => {
    const { router } = renderAt(<Bookkeeping />, '/bookkeeping')
    const nav = await screen.findByRole('navigation', { name: 'Bookkeeping sections' })
    await userEvent.click(within(nav).getByRole('button', { name: 'Profit and loss' }))
    expect(router.state.location.pathname).toBe('/bookkeeping/reports/profit')
    await userEvent.click(within(nav).getByRole('button', { name: /Advanced/ }))
    await userEvent.click(within(nav).getByRole('button', { name: /^Journal/ }))
    expect(router.state.location.pathname).toBe('/bookkeeping/journal')
    expect(await screen.findByText('€121.00')).toBeInTheDocument()
  })

  it('opens the journal, an entry and the other views', async () => {
    const { router } = renderAt(<Bookkeeping />, '/bookkeeping', '/bookkeeping/journal')
    expect(await screen.findByText('€121.00')).toBeInTheDocument()
    const nav = screen.getByRole('navigation', { name: 'Bookkeeping sections' })
    expect(within(nav).getByRole('button', { name: /Advanced/ })).toHaveAttribute('aria-expanded', 'true')
    await userEvent.click(screen.getByRole('button', { name: 'Cash sale' }))
    expect(router.state.location.pathname).toBe('/bookkeeping/entries/e1')
    await waitFor(() => expect(journalApi.getEntry).toHaveBeenCalledWith('tok', 'e1'))
    expect(within(nav).getByRole('button', { name: /^Journal/ })).toHaveAttribute('aria-current', 'page')

    await userEvent.click(within(nav).getByRole('button', { name: /^Trial balance/ }))
    expect(router.state.location.pathname).toBe('/bookkeeping/trial-balance')
    expect(await screen.findByText('Nothing posted up to the end of this period.')).toBeInTheDocument()
  })

  it('opens an account with the period from the URL', async () => {
    vi.mocked(journalApi.accountLines).mockResolvedValue({ data: { opening_minor: 0, debit_minor: 0, credit_minor: 0, closing_minor: 0, lines: [] }, meta: { total: 0, page: 1, per_page: 100 } })
    renderAt(<Bookkeeping />, '/bookkeeping', '/bookkeeping/accounts/bank?from=2026-02-01&to=2026-02-28')
    expect(await screen.findByRole('heading', { name: '1100 Bank' })).toBeInTheDocument()
    await waitFor(() => expect(journalApi.accountLines).toHaveBeenCalledWith('tok', 'bank', expect.objectContaining({ from: '2026-02-01', to: '2026-02-28' })))
  })

  it('opens the periods with close for the owner', async () => {
    vi.mocked(journalApi.getPeriods).mockResolvedValue({
      years: [{ id: 'y25', start_date: '2025-01-01', end_date: '2025-12-31', status: 'closed', closable: false, reopenable: true }],
      vat_periods: [], vat_frequency: 'quarter', fiscal_year_start_month: 1, lock: { locked_until: '2025-12-31', first_open_date: '2026-01-01' },
    })
    renderAt(<Bookkeeping />, '/bookkeeping', '/bookkeeping/periods')
    expect(await screen.findByRole('heading', { level: 1, name: 'Years & periods' })).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Reopen' })).toBeInTheDocument()
  })

  it('reads only for users', async () => {
    auth.role = 'customer_user'
    renderAt(<Bookkeeping />, '/bookkeeping', '/bookkeeping/journal')
    await screen.findByText('€121.00')
    expect(screen.queryByRole('button', { name: 'New entry' })).not.toBeInTheDocument()
  })
})
