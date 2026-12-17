// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AppProvider } from '../../context/AppContext'
import type { DashboardStatsReport, SalesComparison, TodayQueue } from '../types'
import type { FinancialOverview } from '../finance/types'

const auth = vi.hoisted(() => ({ role: 'customer_owner', financial: true }))

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: { user_id: 'u', role: auth.role }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../../modules/ModulesProvider', () => ({
  useModules: () => ({ ready: true, modules: [], setEnabled: vi.fn(), isOn: (id: string) => id !== 'financial' || auth.financial }),
}))

vi.mock('../api', () => ({
  getTodayQueue: vi.fn(),
  getDashboardStats: vi.fn(),
  getSalesComparison: vi.fn(),
}))

vi.mock('../finance/api', () => ({ getFinancialOverview: vi.fn() }))
vi.mock('../../bank/api', () => ({ getAccount: vi.fn().mockRejectedValue(new Error('offline')), listTransactions: vi.fn().mockRejectedValue(new Error('offline')) }))

vi.mock('../../inventory/api', () => ({
  listExpiringBatches: vi.fn().mockResolvedValue([]),
}))

import * as api from '../api'
import * as financeApi from '../finance/api'
import TodayPage from '../TodayPage'
import { expectHoverCard } from '../../test/hoverCard'

class ResizeObserverStub { observe() {} unobserve() {} disconnect() {} }

const queue: TodayQueue = { to_pick: 0, to_pack: 0, stock_issues: 0, unmatched_skus: 0, expiring_batches: 0, expired_batches: 0, ship_today: 0 }
const report: DashboardStatsReport = {
  total_stock_units: 0, currency_code: 'EUR', revenue_this_month_minor_units: 0,
  stock_flow_last_7_days: [], sales_by_channel_this_month: [], top_products_this_month: [],
}
const figures = { from: '', to: '', revenue_minor_units: 0, order_count: 0, by_channel: [] }
const sales: SalesComparison = { period: 'this_month', currency_code: 'EUR', change_percent: null, current: figures, previous: figures }

function overview(over: Partial<FinancialOverview> = {}): FinancialOverview {
  return {
    today: '2026-12-05', currency: 'EUR', ledger: true, unavailable: [],
    cash: { total_minor: 130000, accounts: [
      { ledger_account_id: 'l1', financial_account_id: 'f1', name: 'Main account', kind: 'bank', balance_minor: 125000, last_import_at: '2026-12-03T10:00:00Z' },
      { ledger_account_id: 'l2', name: 'Till', balance_minor: 5000 },
    ] },
    receivables: { total_minor: 30000, overdue_minor: 10000, documents: 3, overdue: 1 },
    payables: { total_minor: 0, overdue_minor: 0, documents: 0, overdue: 0 },
    vat: { period_id: 'p4', start: '2026-07-01', end: '2026-09-30', status: 'due', payable_minor: 16700, deadline: '2026-10-31' },
    profit: { from: '2026-01-01', to: '2026-12-05', compare_from: '2025-01-01', compare_to: '2025-12-05',
      revenue_minor: 90000, result_minor: 40000, compare_revenue_minor: 70000, compare_result_minor: 30000 },
    attention: { posting_problems: 2, open_transactions: 7, draft_documents: 0, rule_payment_failed: 0, missing_roles: ['stock'] },
    ...over,
  }
}

function Where() {
  const l = useLocation()
  return <p data-testid="where">{l.pathname + l.search}</p>
}

function renderToday() {
  return render(
    <MemoryRouter initialEntries={['/']}>
      <AppProvider>
        <Routes>
          <Route path="*" element={<><TodayPage /><Where /></>} />
        </Routes>
      </AppProvider>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
  auth.financial = true
  vi.stubGlobal('ResizeObserver', ResizeObserverStub)
  vi.mocked(api.getTodayQueue).mockResolvedValue(queue)
  vi.mocked(api.getDashboardStats).mockResolvedValue(report)
  vi.mocked(api.getSalesComparison).mockResolvedValue(sales)
})

describe('Today page money', () => {
  it('shows cash, what is owed, the VAT to file and the result', async () => {
    vi.mocked(financeApi.getFinancialOverview).mockResolvedValue(overview())
    renderToday()

    const cash = await screen.findByRole('region', { name: 'Cash and bank' })
    expect(within(cash).getByText('€1,300.00')).toBeTruthy()
    expect(within(cash).getByRole('link', { name: 'Main account' }).getAttribute('href')).toBe('/bank/f1')
    await expectHoverCard(within(cash).getByText('Main account'), '/bank/f1')
    expect(within(cash).getByText('Till')).toBeTruthy()

    const owed = screen.getByRole('region', { name: 'Customers owe you' })
    expect(within(owed).getByText('€300.00')).toBeTruthy()
    expect(within(owed).getByText(/1 overdue/)).toBeTruthy()
    expect(within(owed).getByRole('link', { name: 'Debtors by age' }).getAttribute('href')).toBe('/bookkeeping/reports/debtors')

    const vat = screen.getByRole('region', { name: 'VAT' })
    expect(within(vat).getByText('€167.00')).toBeTruthy()
    expect(within(vat).getByText(/Late: due/)).toBeTruthy()
    expect(within(vat).getByRole('link', { name: 'Open the VAT return' }).getAttribute('href')).toBe('/bookkeeping/vat/p4')

    const profit = screen.getByRole('region', { name: 'Result this year' })
    expect(within(profit).getByText('€400.00')).toBeTruthy()
    expect(within(profit).getByText('€300.00')).toBeTruthy()
  })

  it('lists what the books need under Needs attention', async () => {
    vi.mocked(financeApi.getFinancialOverview).mockResolvedValue(overview())
    renderToday()

    const attention = await screen.findByRole('region', { name: 'Needs attention' })
    expect(await within(attention).findByText('2 documents could not be booked')).toBeTruthy()
    expect(within(attention).getByText('7 bank transactions to match')).toBeTruthy()
    expect(within(attention).getByText('Stock is kept in the books without all its ledger accounts')).toBeTruthy()
    await userEvent.click(within(attention).getByRole('button', { name: 'Match transactions' }))
    expect(screen.getByTestId('where').textContent).toBe('/bank')
  })

  it('shows skeletons while loading, and a part the server could not work out', async () => {
    let resolve: (o: FinancialOverview) => void = () => {}
    vi.mocked(financeApi.getFinancialOverview).mockReturnValue(new Promise(r => { resolve = r }))
    renderToday()
    expect((await screen.findAllByTestId('finance-skeleton')).length).toBe(5)

    resolve(overview({ payables: undefined, unavailable: ['payables'] }))
    const payables = await screen.findByRole('region', { name: 'You owe suppliers' })
    expect(within(payables).getByText('This figure could not be worked out just now.')).toBeTruthy()
    expect(screen.queryAllByTestId('finance-skeleton')).toHaveLength(0)
  })

  it('points to the chart of accounts until it is set up', async () => {
    vi.mocked(financeApi.getFinancialOverview).mockResolvedValue({ today: '2026-12-05', currency: 'EUR', ledger: false, unavailable: [],
      attention: { posting_problems: 0, open_transactions: 0, draft_documents: 1, rule_payment_failed: 0, missing_roles: [] } })
    renderToday()
    const link = await screen.findByRole('link', { name: 'Set up the chart of accounts' })
    expect(link.getAttribute('href')).toBe('/settings/chart')
    expect(screen.queryByRole('region', { name: 'Cash and bank' })).toBeNull()
    expect(await screen.findByText('1 purchase document to book')).toBeTruthy()
  })

  it('lists the invoices a rule issued without recording their payment (#121)', async () => {
    vi.mocked(financeApi.getFinancialOverview).mockResolvedValue({ today: '2026-12-05', currency: 'EUR', ledger: false, unavailable: [],
      attention: { posting_problems: 0, open_transactions: 0, draft_documents: 0, rule_payment_failed: 2, missing_roles: [] } })
    renderToday()
    const row = (await screen.findByText('2 invoices from paid orders without their payment recorded')).closest('li')!
    expect(within(row).getByRole('button', { name: 'Record the payments' })).toBeTruthy()
  })

  it('is not shown or loaded for staff, nor with Financial off', async () => {
    auth.role = 'customer_user'
    const { unmount } = renderToday()
    await screen.findByRole('region', { name: 'Needs attention' })
    expect(screen.queryByText('Money')).toBeNull()
    unmount()

    auth.role = 'customer_owner'
    auth.financial = false
    renderToday()
    await screen.findByRole('region', { name: 'Needs attention' })
    expect(screen.queryByText('Money')).toBeNull()
    expect(financeApi.getFinancialOverview).not.toHaveBeenCalled()
  })
})
