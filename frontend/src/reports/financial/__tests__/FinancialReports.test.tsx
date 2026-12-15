// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectHoverCard } from '../../../test/hoverCard'
import type { CashFlow, PartyTotals, RevenueAndCosts, StatementSection, VatByCode } from '../../../journal/reports/types'

vi.mock('../../../journal/reports/api', () => ({
  getCashFlow: vi.fn(), exportCashFlow: vi.fn(), getRevenueAndCosts: vi.fn(), exportRevenueAndCosts: vi.fn(),
  getPartyTotals: vi.fn(), exportPartyTotals: vi.fn(), getVatByCode: vi.fn(), exportVatByCode: vi.fn(),
}))
vi.mock('../../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ default_currency: 'EUR' })) }))
vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../../journal/api', () => ({ getEntry: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../../invoices/api', () => ({ getInvoice: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../../customers/api', () => ({ getCustomer: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
const books = { accounts: [{ id: 'a' }] as unknown[] | null, currency: 'EUR', error: '' }
vi.mock('../../../journal/useBooks', () => ({ useBooks: () => books }))
import * as api from '../../../journal/reports/api'
import { CashFlowPage, PartyTotalsPage, RevenueCostsPage, VatByCodePage } from '../FinancialReports'

const BANK = '11111111-1111-4111-8111-111111111111'

const cf: CashFlow = {
  range: { from: '2026-01-01', to: '2026-03-31' },
  accounts: [{ account_id: BANK, code: '1100', name: 'Bank', opening: 50000, in: 12100, out: 2100, closing: 60000,
    lines: [{ category: 'customers', in: 12100, out: 0 }, { category: 'vat', in: 0, out: 2100 }] }],
  total: { account_id: '', code: '', name: '', opening: 50000, in: 12100, out: 2100, closing: 60000, lines: [] },
}

function section(type: StatementSection['type'], amounts: number[], name: string): StatementSection {
  return { type, totals: amounts, groups: [{ heading_code: '', heading_name: '', rows: [{ account_id: BANK, code: '8000', name, taxonomy: '', amounts }], totals: amounts }] }
}

const trend: RevenueAndCosts = {
  grain: 'quarter', buckets: [{ from: '2026-01-01', to: '2026-03-31' }, { from: '2026-04-01', to: '2026-06-30' }],
  compare: [{ from: '2025-01-01', to: '2025-03-31' }, { from: '2025-04-01', to: '2025-06-30' }],
  sections: [section('revenue', [1000, 2000, 500, 700], 'Sales')], gross_margin: [1000, 2000, 500, 700], result: [1000, 2000, 500, 700],
}

const parties: PartyTotals = {
  side: 'customers', range: { from: '2026-01-01', to: '2026-12-31' }, total: 30000,
  parties: [
    { party_id: 'c1', name: 'Example Shop B.V.', amount: 20000, documents: [{ type: 'invoice', id: 'inv-1', date: '2026-01-05', amount: 20000 },
      { type: 'journal_entry', id: 'e-1', date: '2026-01-06', amount: 0 }] },
    { party_id: 'c2', name: '', amount: 10000, documents: [] },
  ],
}

const vat: VatByCode = {
  range: { from: '2026-01-01', to: '2026-03-31' }, owed: 2195, reclaim: 840,
  rows: [
    { code_id: 'v1', name: 'Hoog', kind: 'sales', rate_basis_points: 2100, country: '', boxes: ['1a'], base: 10000, owed: 2100, reclaim: 0 },
    { code_id: 'v2', name: 'Standard', kind: 'sales', rate_basis_points: 1900, country: 'DE', boxes: [], base: 500, owed: 95, reclaim: 0 },
  ],
}

beforeEach(() => {
  vi.clearAllMocks()
  books.accounts = [{ id: 'a' }]
  vi.mocked(api.getCashFlow).mockResolvedValue(cf)
  vi.mocked(api.getRevenueAndCosts).mockResolvedValue(trend)
  vi.mocked(api.getPartyTotals).mockResolvedValue(parties)
  vi.mocked(api.getVatByCode).mockResolvedValue(vat)
  vi.mocked(api.exportCashFlow).mockResolvedValue()
  vi.mocked(api.exportPartyTotals).mockResolvedValue()
})

describe('CashFlowPage', () => {
  it('shows each account with its opening, money by category and closing', async () => {
    const { router } = renderAt(<CashFlowPage />, '/reports/cash-flow')
    expect(await screen.findByText('From and to customers')).toBeInTheDocument()
    const row = screen.getByTestId('cash-1100-vat')
    expect(within(row).getByText('VAT')).toBeInTheDocument()
    expect(screen.getByText('Closing balance')).toBeInTheDocument()
    expect(screen.queryByText('All cash and bank accounts')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Bank' }))
    expect(router.state.location.pathname).toBe(`/bookkeeping/accounts/${BANK}`)
  })

  it('downloads in the chosen file language', async () => {
    renderAt(<CashFlowPage />, '/reports/cash-flow')
    await screen.findByText('From and to customers')
    await userEvent.selectOptions(screen.getByLabelText('File language'), 'en')
    await userEvent.click(screen.getByRole('button', { name: /CSV/ }))
    expect(api.exportCashFlow).toHaveBeenCalledWith('t', expect.objectContaining({ from: expect.any(String) }), 'csv', 'en')
  })

  it('points to setting up a chart when there is none', async () => {
    books.accounts = []
    renderAt(<CashFlowPage />, '/reports/cash-flow')
    expect(screen.getByRole('link', { name: /chart of accounts/i })).toHaveAttribute('href', '/settings/chart')
    expect(api.getCashFlow).not.toHaveBeenCalled()
  })
})

describe('RevenueCostsPage', () => {
  it('shows a column per quarter, the total and last year, and asks again on change', async () => {
    renderAt(<RevenueCostsPage />, '/reports/revenue-and-costs')
    expect(await screen.findByText('Q1 2026')).toBeInTheDocument()
    expect(screen.getByText('Q2 2026')).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Previous year' })).toBeInTheDocument()
    const result = screen.getByTestId('trend-net-result')
    expect(within(result).getAllByRole('cell').map(c => c.textContent)).toEqual(['', 'Net result', '€10.00', '€20.00', '€30.00', '€12.00'])

    await userEvent.selectOptions(screen.getByLabelText('Columns'), 'quarter')
    await userEvent.click(screen.getByLabelText('Compare'))
    await waitFor(() => expect(api.getRevenueAndCosts).toHaveBeenLastCalledWith('t', expect.anything(), 'quarter', true))
  })
})

describe('PartyTotalsPage', () => {
  it('lists customers largest first with their share and documents', async () => {
    const { router } = renderAt(<PartyTotalsPage />, '/reports/customers-and-suppliers')
    expect(await screen.findByText('Example Shop B.V.')).toBeInTheDocument()
    expect(screen.getByText('66.7%')).toBeInTheDocument()
    expect(screen.getByText('Removed customer or supplier')).toBeInTheDocument()
    await expectHoverCard(screen.getByText('Example Shop B.V.'), '/customers/c1')

    await userEvent.click(screen.getByRole('button', { name: /Example Shop B.V./ }))
    await expectHoverCard(screen.getByRole('button', { name: 'Invoice' }), '/invoices/inv-1')
    await expectHoverCard(screen.getByRole('button', { name: 'Journal entry' }), '/bookkeeping/entries/e-1')
    await userEvent.click(screen.getByRole('button', { name: 'Invoice' }))
    expect(router.state.location.pathname).toBe('/invoices/inv-1')
  })

  it('switches to suppliers', async () => {
    renderAt(<PartyTotalsPage />, '/reports/customers-and-suppliers')
    await screen.findByText('Example Shop B.V.')
    await userEvent.click(screen.getByRole('button', { name: 'Costs per supplier' }))
    await waitFor(() => expect(api.getPartyTotals).toHaveBeenLastCalledWith('t', 'suppliers', expect.anything()))
  })
})

describe('VatByCodePage', () => {
  it('shows each code with its rate, boxes and amounts, OSS codes marked', async () => {
    renderAt(<VatByCodePage />, '/reports/vat-by-code')
    expect(await screen.findByText('Hoog')).toBeInTheDocument()
    expect(screen.getByText('21%')).toBeInTheDocument()
    expect(screen.getByText('OSS DE')).toBeInTheDocument()
    const totals = screen.getByTestId('vat-totals')
    expect(within(totals).getByText('€21.95')).toBeInTheDocument()
    expect(within(totals).getByText('€8.40')).toBeInTheDocument()
  })
})
