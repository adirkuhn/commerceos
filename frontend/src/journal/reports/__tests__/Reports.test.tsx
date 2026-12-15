// @vitest-environment jsdom
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectHoverCard } from '../../../test/hoverCard'
import type { Ageing, BalanceSheet, ProfitAndLoss, StatementSection } from '../types'

vi.mock('../api', () => ({
  getBalanceSheet: vi.fn(), getProfitAndLoss: vi.fn(), getAgeing: vi.fn(),
  exportBalanceSheet: vi.fn(), exportProfitAndLoss: vi.fn(), exportAgeing: vi.fn(), exportAuditFile: vi.fn(),
  getStockValuation: vi.fn(), exportStockValuation: vi.fn(),
}))
vi.mock('../../api', () => ({ getPeriods: vi.fn() }))
vi.mock('../../../customers/api', () => ({ getCustomer: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))
import * as api from '../api'
import * as journalApi from '../../api'
import { ReportsView } from '../ReportsView'
import { today } from '../../lines'
import { balanceColumns, readFilter, untilDate } from '../reportFilter'

const BANK = '11111111-1111-4111-8111-111111111111'
const CAPITAL = '33333333-3333-4333-8333-333333333333'
const YEAR = '22222222-2222-4222-8222-222222222222'

function section(type: StatementSection['type'], amounts: number[], name = 'Bank', id = BANK, heading = 'Liquide middelen'): StatementSection {
  return { type, totals: amounts, groups: [
    { heading_code: heading ? 'BLim' : '', heading_name: heading, rows: [{ account_id: id, code: '1100', name, taxonomy: 'BLimBan', amounts }], totals: amounts },
  ] }
}

// sheet answers for any dates, the same amounts on each.
function sheet(dates: string[]): BalanceSheet {
  const each = (v: number) => dates.map(() => v)
  return {
    dates, assets: [section('liquid_assets', each(150000))], liabilities: [section('equity', each(100000), 'Capital', CAPITAL, '')],
    result: each(50000), open_years: [{ year: '2026', from: '2026-01-01', to: '2026-12-31', amounts: each(50000) }],
    total_assets: each(150000), total_liabilities: each(150000), balanced: true,
  }
}

function profit(ranges: { from: string; to: string }[]): ProfitAndLoss {
  const each = (v: number) => ranges.map(() => v)
  return {
    ranges, sections: [section('revenue', each(80000), 'Sales', 'r1', ''), section('expenses', each(30000), 'Rent', 'e1', '')],
    gross_margin: each(80000), result: each(50000),
  }
}

const ageing: Ageing = {
  side: 'debtors', date: '2026-06-30', total: 12100, totals: [0, 12100, 0, 0],
  parties: [{ party_id: 'c1', name: 'Jan Voorbeeld', buckets: [0, 12100, 0, 0], total: 12100, items: [
    { document_id: 'inv-1', document_type: 'invoice', number: '2026-0001', date: '2026-05-01', due_date: '2026-05-15', days: 60, bucket: 1, open_minor: 12100 },
  ] }],
}

const navigate = vi.fn()
const onAccount = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getBalanceSheet).mockImplementation(async (_t, dates) => sheet(dates))
  vi.mocked(api.getProfitAndLoss).mockImplementation(async (_t, ranges) => profit(ranges))
  vi.mocked(api.getAgeing).mockResolvedValue(ageing)
  vi.mocked(api.exportBalanceSheet).mockResolvedValue()
  vi.mocked(api.exportProfitAndLoss).mockResolvedValue()
  vi.mocked(api.exportAgeing).mockResolvedValue()
  vi.mocked(api.exportAuditFile).mockResolvedValue()
  vi.mocked(journalApi.getPeriods).mockResolvedValue({
    years: [{ id: YEAR, start_date: '2026-01-01', end_date: '2026-12-31', status: 'open', closable: false, reopenable: false }],
    vat_periods: [], vat_frequency: 'quarter', lock: {},
  } as never)
})

function show(path: string, query = '') {
  return renderAt(<ReportsView token="t" currency="EUR" path={path} onAccount={onAccount} navigate={navigate} />, '/bookkeeping/reports',
    `/bookkeeping/reports${path ? `/${path}` : ''}${query}`)
}

async function exportAs(format: 'PDF' | 'CSV') {
  await userEvent.click(screen.getByRole('button', { name: 'Export' }))
  await userEvent.click(await screen.findByRole('menuitem', { name: format }))
}

const Q1 = '?period=202601..202603'

describe('balance sheet', () => {
  it('opens on this quarter per month: the start and each month end', async () => {
    show('')
    await screen.findByText('Cash and bank')
    const dates = balanceColumns(readFilter(new URLSearchParams(''), 'granular', today())).map(c => c.date)
    expect(dates).toHaveLength(4)
    expect(api.getBalanceSheet).toHaveBeenLastCalledWith('t', dates)
    expect(screen.getByTestId('report-filter')).toHaveTextContent(/^Balance sheet for quarter \d \d{4} per month$/)
  })

  it('puts what is owned on the debit side and equity with the open years on the credit side', async () => {
    show('', Q1)
    const debit = within(await screen.findByTestId('balance-debit'))
    const credit = within(screen.getByTestId('balance-credit'))
    expect(debit.getByText('Cash and bank')).toBeInTheDocument()
    expect(debit.getByText('Liquide middelen')).toBeInTheDocument()
    expect(debit.getByRole('button', { name: 'Bank' })).toBeInTheDocument()
    expect(debit.getByTestId('report-total-debit')).toHaveTextContent('Total debit')
    expect(credit.getByText('Equity')).toBeInTheDocument()
    expect(credit.getByText('Current year results')).toBeInTheDocument()
    expect(credit.getByText('2026')).toBeInTheDocument()
    expect(credit.getByTestId('report-total-credit')).toHaveTextContent('1,500.00')
    expect(debit.getAllByRole('columnheader')).toHaveLength(1 + 4)
    expect(screen.getByText('All amounts are in EUR.')).toBeInTheDocument()
  })

  it('lines the credit amounts up under the debit ones and keeps long names out of them', async () => {
    show('', Q1)
    const debit = await screen.findByTestId('balance-debit')
    const credit = screen.getByTestId('balance-credit')
    const widths = (side: HTMLElement) => [...side.querySelectorAll('table > colgroup > col')].map(c => (c as HTMLElement).style.width)
    // Both sides: the name takes what is left, each amount column the same fixed width.
    expect(widths(debit)).toEqual(['', ...Array(4).fill(widths(debit)[1])])
    expect(widths(debit)[1]).not.toBe('')
    expect(widths(credit)).toEqual(widths(debit))
    for (const side of [debit, credit]) {
      const table = side.querySelector('table')!
      expect(table).toHaveClass('table-fixed')
      // Too many columns for the screen: the table scrolls inside its card, the names stay.
      expect(table.parentElement).toHaveClass('overflow-x-auto')
      side.querySelectorAll('th[scope="row"]').forEach(th => expect(th).toHaveClass('sticky'))
      expect(side.querySelectorAll('th[scope="row"]').length).toBeGreaterThan(0)
    }
    const name = within(debit).getByRole('button', { name: 'Bank' })
    expect(name).toHaveClass('truncate')
    expect(name).toHaveAttribute('title', 'Bank')
  })

  it('opens an account over the period, or over the part a column closes', async () => {
    show('', Q1)
    const debit = within(await screen.findByTestId('balance-debit'))
    await userEvent.click(debit.getByRole('button', { name: 'Bank' }))
    expect(onAccount).toHaveBeenLastCalledWith(BANK, { from: '2026-01-01', to: '2026-03-31' })
    const row = debit.getByRole('button', { name: 'Bank' }).closest('tr')!
    await userEvent.click(within(row).getAllByRole('button', { name: '1,500.00' })[2])
    expect(onAccount).toHaveBeenLastCalledWith(BANK, { from: '2026-02-01', to: '2026-02-28' })
  })

  it('folds a heading and everything at once', async () => {
    show('', Q1)
    const debit = within(await screen.findByTestId('balance-debit'))
    await userEvent.click(debit.getByRole('button', { name: 'Collapse Liquide middelen' }))
    expect(debit.queryByRole('button', { name: 'Bank' })).not.toBeInTheDocument()
    await userEvent.click(debit.getByRole('button', { name: 'Expand Liquide middelen' }))
    expect(debit.getByRole('button', { name: 'Bank' })).toBeInTheDocument()
    await userEvent.click(debit.getByRole('button', { name: 'Collapse all' }))
    expect(screen.queryByText('2026')).not.toBeInTheDocument()
    await userEvent.click(debit.getByRole('button', { name: 'Expand all' }))
    expect(screen.getByText('2026')).toBeInTheDocument()
  })

  it('filters on a range of months per quarter, kept in the address, and downloads the same columns', async () => {
    const { router } = show('', Q1)
    await screen.findByText('Cash and bank')
    expect(screen.getByTestId('report-filter')).toHaveTextContent('Balance sheet for quarter 1 2026 per month')
    await userEvent.click(screen.getByTestId('report-filter'))
    const filter = within(screen.getByRole('search', { name: 'Report filters' }))
    expect(filter.getByRole('button', { name: 'Filter' })).toBeDisabled()
    await userEvent.click(filter.getByRole('button', { name: 'January 2026' }))
    await userEvent.click(filter.getByRole('button', { name: 'June 2026' }))
    await userEvent.click(filter.getByLabelText('Quarter'))
    await userEvent.click(filter.getByRole('button', { name: 'Filter' }))
    const dates = ['2025-12-31', '2026-03-31', '2026-06-30']
    await waitFor(() => expect(api.getBalanceSheet).toHaveBeenLastCalledWith('t', dates))
    expect(router.state.location.search).toBe('?period=202601..202606&granularity=quarter')
    expect(screen.getByTestId('report-filter')).toHaveTextContent('Balance sheet for Jan 2026 – Jun 2026 per quarter')
    await userEvent.selectOptions(screen.getByLabelText('File language'), 'en')
    await exportAs('CSV')
    expect(api.exportBalanceSheet).toHaveBeenCalledWith('t', dates, 'csv', 'en')
  })

  it('shows one column at the end without comparison', async () => {
    show('', `${Q1}&granularity=none`)
    await screen.findByText('Cash and bank')
    expect(api.getBalanceSheet).toHaveBeenLastCalledWith('t', ['2026-03-31'])
    expect(screen.getByTestId('report-filter')).toHaveTextContent('Balance sheet for quarter 1 2026')
  })

  it('steps the period back and forward, and Back undoes it', async () => {
    const { router } = show('', Q1)
    await screen.findByText('Cash and bank')
    await userEvent.click(screen.getByRole('button', { name: 'Go to quarter 4 2025' }))
    expect(screen.getByTestId('report-filter')).toHaveTextContent('quarter 4 2025')
    await waitFor(() => expect(api.getBalanceSheet).toHaveBeenLastCalledWith('t', ['2025-09-30', '2025-10-31', '2025-11-30', '2025-12-31']))
    await act(() => router.navigate(-1))
    expect(screen.getByTestId('report-filter')).toHaveTextContent('quarter 1 2026')
  })

  it('sorts the accounts by code', async () => {
    const { router } = show('', `${Q1}&order=code`)
    await screen.findByText('Cash and bank')
    await userEvent.click(screen.getByTestId('report-filter'))
    expect(screen.getByLabelText('Account code')).toBeChecked()
    expect(router.state.location.search).toContain('order=code')
  })

  it('explains itself behind More information', async () => {
    show('', Q1)
    await screen.findByText('Cash and bank')
    await userEvent.click(screen.getByRole('button', { name: 'More information' }))
    expect(screen.getByText('Both sides always add up to the same total.')).toBeInTheDocument()
  })

  it('says when there is nothing for the period', async () => {
    vi.mocked(api.getBalanceSheet).mockImplementation(async (_t, dates) => ({ ...sheet(dates), assets: [], liabilities: [], open_years: [],
      result: dates.map(() => 0) }))
    show('', Q1)
    expect(await screen.findByText('No information found for quarter 1 2026')).toBeInTheDocument()
  })

  it('shows a load error', async () => {
    vi.mocked(api.getBalanceSheet).mockRejectedValue(new Error('boom'))
    show('')
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})

describe('profit and loss', () => {
  it('adds up revenue, gross profit, expenses, operating and net profit, a column per month', async () => {
    show('profit', Q1)
    expect(await screen.findByText('Total revenue')).toBeInTheDocument()
    expect(api.getProfitAndLoss).toHaveBeenLastCalledWith('t', [
      { from: '2026-01-01', to: '2026-01-31' }, { from: '2026-02-01', to: '2026-02-28' }, { from: '2026-03-01', to: '2026-03-31' },
    ])
    expect(screen.getAllByRole('columnheader').slice(1).map(h => h.textContent)).toEqual(['Jan 2026', 'Feb 2026', 'Mar 2026'])
    expect(screen.getByText('Gross profit')).toBeInTheDocument()
    expect(screen.getByText('Operating profit')).toBeInTheDocument()
    expect(screen.getByTestId('report-net-result')).toHaveTextContent('Net profit500.00')
    expect(screen.getByText('All amounts are in EUR and excluding VAT.')).toBeInTheDocument()
    await exportAs('PDF')
    expect(api.exportProfitAndLoss).toHaveBeenCalledWith('t', expect.any(Array), 'pdf', 'nl')
  })

  it('shows per quarter without offering no comparison, and shares of revenue', async () => {
    show('profit', '?period=this_year&granularity=quarter')
    await screen.findByText('Total revenue')
    expect(screen.getAllByRole('columnheader').slice(1).map(h => h.textContent)).toEqual([
      expect.stringMatching(/^Q1 \d{4}$/), expect.stringMatching(/^Q2/), expect.stringMatching(/^Q3/), expect.stringMatching(/^Q4/),
    ])
    await userEvent.click(screen.getByTestId('report-filter'))
    expect(screen.getByText('Show per')).toBeInTheDocument()
    expect(screen.queryByLabelText('No comparison')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show percentages of revenue' }))
    const sales = screen.getByRole('button', { name: 'Sales' }).closest('tr')!
    expect(within(sales).getAllByText('100%')).toHaveLength(4)
  })
})

describe('debtors and creditors', () => {
  it('ages the debtors per customer up to this month and opens a document', async () => {
    show('debtors')
    const row = await screen.findByRole('button', { name: /Jan Voorbeeld/ })
    expect(api.getAgeing).toHaveBeenCalledWith('t', 'debtors', untilDate(readFilter(new URLSearchParams(''), 'until', today()), today()))
    expect(screen.getByTestId('report-filter')).toHaveTextContent(/^Debtors up to and including \w+ \d{4}$/)
    expect(screen.queryByRole('button', { name: /^Go to/ })).not.toBeInTheDocument()
    expect(screen.getByTestId('ageing-totals')).toHaveTextContent('121.00')
    await expectHoverCard(within(row).getByText('Jan Voorbeeld'), '/customers/c1')
    await userEvent.click(row)
    await userEvent.click(await screen.findByRole('button', { name: '2026-0001' }))
    expect(navigate).toHaveBeenCalledWith('/invoices/inv-1')
  })

  it('takes a past month at its end, the last of a range', async () => {
    show('debtors', '?period=202504..202506')
    await screen.findByRole('button', { name: /Jan Voorbeeld/ })
    expect(api.getAgeing).toHaveBeenLastCalledWith('t', 'debtors', '2025-06-30')
    expect(screen.getByTestId('report-filter')).toHaveTextContent('Debtors up to and including June 2025')
  })

  it('scrolls a wide ageing table inside its card', async () => {
    show('debtors')
    const table = await screen.findByRole('table', { name: 'Debtors' })
    expect(table.parentElement).toHaveClass('overflow-x-auto')
  })

  it('ages the creditors and links purchases', async () => {
    vi.mocked(api.getAgeing).mockResolvedValue({ ...ageing, side: 'creditors', parties: [{ ...ageing.parties[0], name: 'Beispiel GmbH',
      items: [{ ...ageing.parties[0].items[0], document_type: 'incoming_document', document_id: 'doc-1', number: 'F-1' }] }] })
    show('creditors')
    await userEvent.click(await screen.findByRole('button', { name: /Beispiel GmbH/ }))
    expect(screen.getByText('Supplier')).toBeInTheDocument()
    await userEvent.click(await screen.findByRole('button', { name: 'F-1' }))
    expect(navigate).toHaveBeenCalledWith('/incoming/doc-1')
  })

  it('heads the page with the report shown', async () => {
    show('creditors')
    expect(await screen.findByRole('heading', { level: 1, name: 'Creditors' })).toBeInTheDocument()
  })
})

describe('stock valuation', () => {
  it('links each SKU code to its SKU with the SKU’s card', async () => {
    vi.mocked(api.getStockValuation).mockResolvedValue({ date: '2026-12-31', total: 900, unvalued: 0,
      rows: [{ sku_id: 'sku-1', sku_code: 'FAR-500', name: 'Farofa', quantity: 2, unit_cost: 450, value: 900 }] })
    show('stock')
    const link = await screen.findByRole('link', { name: 'FAR-500' })
    expect(link).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(link, '/skus/sku-1')
  })
})

describe('audit file', () => {
  it('downloads a financial year as an audit file', async () => {
    show('auditfile')
    const item = (await screen.findByText(/2026/)).closest('li')!
    await userEvent.click(within(item).getByRole('button', { name: 'Download XAF' }))
    expect(api.exportAuditFile).toHaveBeenCalledWith('t', YEAR, 'nl')
  })
})

describe('stock valuation', () => {
  it('lists the stock on hand at cost against the stock account and downloads it', async () => {
    vi.mocked(api.getStockValuation).mockResolvedValue({
      date: '2026-06-30', total: 1000, unvalued: 1, booked: 900, difference: 100,
      rows: [
        { sku_id: 's1', sku_code: 'CS-1', name: 'Carne Seca', quantity: 4, unit_cost: 250, value: 1000 },
        { sku_id: 's2', sku_code: 'CS-2', name: 'Farofa', quantity: 2, unit_cost: null, value: 0 },
      ],
    })
    vi.mocked(api.exportStockValuation).mockResolvedValue()
    show('stock')
    expect(await screen.findByText('Carne Seca')).toBeInTheDocument()
    expect(screen.getByText('No cost price')).toBeInTheDocument()
    expect(screen.getByTestId('stock-total')).toHaveTextContent('10.00')
    expect(screen.getByTestId('stock-difference')).toHaveTextContent('1.00')
    expect(screen.getByText('1 product has no cost price and is not valued.')).toBeInTheDocument()
    await exportAs('CSV')
    expect(api.exportStockValuation).toHaveBeenCalledWith('t', expect.any(String), 'csv', 'nl')
  })

  it('says there is nothing to compare with while stock is not in the books', async () => {
    vi.mocked(api.getStockValuation).mockResolvedValue({ date: '2026-06-30', total: 0, unvalued: 0, booked: null, difference: null, rows: [] })
    show('stock')
    expect(await screen.findByText('Nothing on hand on this date.')).toBeInTheDocument()
    expect(screen.getByText(/does not keep its stock value in the books/)).toBeInTheDocument()
    expect(screen.queryByTestId('stock-difference')).not.toBeInTheDocument()
  })
})
