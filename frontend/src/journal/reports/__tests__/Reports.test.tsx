// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import type { Ageing, BalanceSheet, ProfitAndLoss, StatementSection } from '../types'

vi.mock('../api', () => ({
  getBalanceSheet: vi.fn(), getProfitAndLoss: vi.fn(), getAgeing: vi.fn(),
  exportBalanceSheet: vi.fn(), exportProfitAndLoss: vi.fn(), exportAgeing: vi.fn(), exportAuditFile: vi.fn(),
  getStockValuation: vi.fn(), exportStockValuation: vi.fn(),
}))
vi.mock('../../api', () => ({ getPeriods: vi.fn() }))
import * as api from '../api'
import * as journalApi from '../../api'
import { lastYear, ReportsView } from '../ReportsView'

const BANK = '11111111-1111-4111-8111-111111111111'
const YEAR = '22222222-2222-4222-8222-222222222222'

function section(type: StatementSection['type'], amounts: number[], name = 'Bank'): StatementSection {
  return { type, totals: amounts, groups: [
    { heading_code: 'BLim', heading_name: 'Liquide middelen', rows: [{ account_id: BANK, code: '1100', name, amounts }], totals: amounts },
  ] }
}

const bs: BalanceSheet = {
  dates: ['2026-06-30'], assets: [section('liquid_assets', [150000])], liabilities: [section('equity', [100000], 'Capital')],
  result: [50000], total_assets: [150000], total_liabilities: [150000], balanced: true,
}

const pl: ProfitAndLoss = {
  ranges: [{ from: '2026-01-01', to: '2026-06-30' }], sections: [section('revenue', [80000], 'Sales'), section('expenses', [30000], 'Rent')],
  gross_margin: [80000], result: [50000],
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
  vi.mocked(api.getBalanceSheet).mockResolvedValue(bs)
  vi.mocked(api.getProfitAndLoss).mockResolvedValue(pl)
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

function show(path: string) {
  renderAt(<ReportsView token="t" currency="EUR" path={path} onTab={vi.fn()} onAccount={onAccount} navigate={navigate} />, '/bookkeeping/reports')
}

describe('ReportsView', () => {
  it('shows the balance sheet grouped by type, with the result and a balance check', async () => {
    show('')
    expect(await screen.findByText('Cash and bank')).toBeInTheDocument()
    expect(screen.getByText('Result not yet closed')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Assets equal equity and liabilities.')
    await userEvent.click(screen.getByRole('button', { name: 'Bank' }))
    expect(onAccount).toHaveBeenCalledWith(BANK)
  })

  it('compares the balance sheet with a second date and downloads it in the chosen language', async () => {
    show('')
    await screen.findByText('Cash and bank')
    await userEvent.click(screen.getByLabelText('Compare'))
    await waitFor(() => expect(api.getBalanceSheet).toHaveBeenLastCalledWith('t', expect.any(String), expect.stringMatching(/-12-31$/)))
    await userEvent.selectOptions(screen.getByLabelText('File language'), 'en')
    await userEvent.click(screen.getByRole('button', { name: 'CSV' }))
    expect(api.exportBalanceSheet).toHaveBeenCalledWith('t', expect.any(String), expect.stringMatching(/-12-31$/), 'csv', 'en')
  })

  it('shows the profit and loss with the gross margin and net result, compared with last year', async () => {
    show('profit')
    expect(await screen.findByText('Revenue')).toBeInTheDocument()
    expect(screen.getByText('Gross margin')).toBeInTheDocument()
    expect(screen.getByTestId('report-net-result')).toHaveTextContent('500.00')
    await userEvent.click(screen.getByLabelText('Compare'))
    const last = () => vi.mocked(api.getProfitAndLoss).mock.lastCall
    await waitFor(() => expect(last()?.[2]).toBeDefined())
    const [, r, cmp] = last()!
    expect(cmp).toEqual({ from: lastYear(r.from), to: lastYear(r.to) })
    await userEvent.click(screen.getByRole('button', { name: 'PDF' }))
    expect(api.exportProfitAndLoss).toHaveBeenCalledWith('t', r, cmp, 'pdf', 'nl')
  })

  it('ages the debtors per customer and opens a document', async () => {
    show('debtors')
    const row = await screen.findByRole('button', { name: /Jan Voorbeeld/ })
    expect(api.getAgeing).toHaveBeenCalledWith('t', 'debtors', expect.any(String))
    expect(screen.getByTestId('ageing-totals')).toHaveTextContent('121.00')
    await userEvent.click(row)
    await userEvent.click(await screen.findByRole('button', { name: '2026-0001' }))
    expect(navigate).toHaveBeenCalledWith('/invoices/inv-1')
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

  it('downloads a financial year as an audit file', async () => {
    show('auditfile')
    const item = (await screen.findByText(/2026/)).closest('li')!
    await userEvent.click(within(item).getByRole('button', { name: 'Download XAF' }))
    expect(api.exportAuditFile).toHaveBeenCalledWith('t', YEAR, 'nl')
  })

  it('switches report with the sub-navigation', async () => {
    show('')
    await screen.findByText('Cash and bank')
    await userEvent.click(screen.getByRole('button', { name: 'Creditors' }))
    expect(navigate).toHaveBeenCalledWith('/bookkeeping/reports/creditors')
  })

  it('shows a load error', async () => {
    vi.mocked(api.getBalanceSheet).mockRejectedValue(new Error('boom'))
    show('')
    expect(await screen.findByRole('alert')).toBeInTheDocument()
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
    await userEvent.click(screen.getByRole('button', { name: 'CSV' }))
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

describe('lastYear', () => {
  it('goes back a year and keeps the end of February', () => {
    expect(lastYear('2026-06-30')).toBe('2025-06-30')
    expect(lastYear('2024-02-29')).toBe('2023-02-28')
  })
})
