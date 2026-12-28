// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { IncomeTaxPage } from '../IncomeTaxPage'
import { correctionsOf } from '../CorrectionsEditor'
import type { IncomeTax, PartnerTax } from '../types'
import { params2025 } from './taxFixtures'

const partner = (id: string, name: string, over: Partial<PartnerTax> = {}): PartnerTax => ({
  partner_id: id, number: 1, name, labour_fee_minor: 2000000, interest_minor: 0, share_minor: 4000000, profit_share_minor: 6000000,
  corrections: [], corrections_minor: 0, profit_minor: 6000000,
  capital: { start_minor: 2000000, profit_minor: 6000000, deposits_minor: 100000, withdrawals_minor: 700000, other_minor: 0, end_minor: 7400000 },
  facts: { meets_hours: false, starter: false },
  deductions: { kia_minor: 0, profit_minor: 6000000, self_employed_minor: 0, starter_minor: 0, entrepreneur_minor: 0, sme_exemption_minor: 762000,
    taxable_minor: 5238000, hours_not_met: true, self_employed_capped: false },
  ...over,
})

const tax = (over: Partial<IncomeTax> = {}): IncomeTax => ({
  year_id: 'y25', start_date: '2025-01-01', end_date: '2025-12-31', closed: true, legal_form: 'vof', split_problem: null,
  balance: {
    assets: [{ key: 'cash', start_minor: 2000000, end_minor: 11400000, accounts: [{ account_id: 'bank', code: '1100', name: 'Bank', by_type: false, start_minor: 2000000, end_minor: 11400000 }] }],
    liabilities: [{ key: 'equity', start_minor: 2000000, end_minor: 11400000, accounts: [] }],
    assets_start_minor: 2000000, assets_end_minor: 11400000, liabilities_start_minor: 2000000, liabilities_end_minor: 11400000,
    unclosed_result_start_minor: 0, unclosed_result_end_minor: 0,
  },
  results: { income: [{ key: 'turnover', minor: 10000000, accounts: [{ account_id: 's', code: '8000', name: 'Sales', by_type: true, minor: 10000000 }] }], costs: [], result_minor: 10000000 },
  partners: [partner('p-a', 'Anna'), partner('p-b', 'Bo', { profit_minor: 4000000 })],
  params: params2025,
  kia: { assets: [], eligible_minor: 0, deduction_minor: 0 },
  ...over,
})

const years = { years: [
  { id: 'y25', start_date: '2025-01-01', end_date: '2025-12-31', status: 'closed', closable: false, reopenable: true },
  { id: 'y26', start_date: '2026-01-01', end_date: '2026-12-31', status: 'open', closable: true, reopenable: false },
] }

type Call = { method: string; path: string; body: unknown }

function stub(answer: (method: string, path: string, body: unknown) => unknown) {
  const calls: Call[] = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    const body = init?.body ? JSON.parse(String(init.body)) : null
    calls.push({ method, path: url.pathname, body })
    const envelope = { data: answer(method, url.pathname, body) ?? null, error: null }
    return { ok: true, status: 200, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
  }))
  return calls
}

afterEach(() => { vi.unstubAllGlobals() })

describe('corrections', () => {
  it('are saved only when each has a description and an amount other than 0', () => {
    expect(correctionsOf([{ description: ' Fines ', amount: '5,00' }])).toEqual([{ description: 'Fines', amount_minor: 500 }])
    expect(correctionsOf([{ description: '', amount: '5' }])).toBeNull()
    expect(correctionsOf([{ description: 'x', amount: '0' }])).toBeNull()
    expect(correctionsOf([{ description: 'x', amount: 'abc' }])).toBeNull()
    expect(correctionsOf([])).toEqual([])
  })
})

describe('Income tax page', () => {
  it('opens the latest closed year and the first partner, with the business figures', async () => {
    const calls = stub((_m, path) => (path.endsWith('/periods') ? years : tax()))
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax')
    expect(await screen.findByRole('heading', { name: 'Profit from the business' })).toBeInTheDocument()
    expect(calls.some(c => c.path === '/api/v1/financial-years/y25/income-tax')).toBe(true)
    expect(screen.getByLabelText('Partner')).toHaveValue('p-a')
    expect(screen.getByRole('link', { name: 'Anna' })).toHaveAttribute('href', '/bookkeeping/partners/p-a')
    expect(screen.getByText('Cash and bank (Liquide middelen)')).toBeInTheDocument()
    expect(screen.getByText('Net turnover (Netto-omzet)')).toBeInTheDocument()
    expect(screen.getByText('by type (no RGS code)')).toBeInTheDocument()
  })

  it('keeps the year and partner in the URL', async () => {
    stub((_m, path) => (path.endsWith('/periods') ? years : tax()))
    const { router } = renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax', '/bookkeeping/income-tax?year=y25&partner=p-b')
    expect(await screen.findByLabelText('Partner')).toHaveValue('p-b')
    await userEvent.selectOptions(screen.getByLabelText('Partner'), 'p-a')
    expect(router.state.location.search).toContain('partner=p-a')
    await userEvent.selectOptions(screen.getByLabelText('Year'), 'y26')
    expect(router.state.location.search).toContain('year=y26')
  })

  it('adds a fiscal correction and saves it', async () => {
    const saved = tax({ partners: [partner('p-a', 'Anna', { corrections: [{ description: 'Fines', amount_minor: 50000 }], corrections_minor: 50000, profit_minor: 6050000 }), partner('p-b', 'Bo')] })
    const calls = stub((method, path) => (path.endsWith('/periods') ? years : method === 'PUT' ? saved : tax()))
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax')
    await userEvent.click(await screen.findByRole('button', { name: 'Add correction' }))
    expect(screen.getByRole('button', { name: 'Save corrections' })).toBeDisabled()
    await userEvent.type(screen.getByLabelText('Description of correction 1'), 'Fines')
    await userEvent.type(screen.getByLabelText('Amount of correction 1'), '500')
    await userEvent.click(screen.getByRole('button', { name: 'Save corrections' }))
    await screen.findByText('Corrections saved.')
    const put = calls.find(c => c.method === 'PUT')!
    expect(put.path).toBe('/api/v1/financial-years/y25/income-tax/partners/p-a/corrections')
    expect(put.body).toEqual({ corrections: [{ description: 'Fines', amount_minor: 50000 }] })
  })

  it('copies an amount in whole euros', async () => {
    stub((_m, path) => (path.endsWith('/periods') ? years : tax()))
    const writeText = vi.fn(() => Promise.resolve())
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax')
    await userEvent.click(await screen.findByRole('button', { name: 'Copy Profit from the business (before deductions)' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('60000'))
  })

  it('says why there is no share yet, with the way to the split', async () => {
    stub((_m, path) => (path.endsWith('/periods') ? years : tax({ split_problem: { code: 'OWNERS_SPLIT_MISSING', message: 'x' } })))
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax')
    expect(await screen.findByRole('link', { name: 'Profit split' })).toHaveAttribute('href', '/bookkeeping/profit-split/y25')
  })

  it('shows a read-only user nothing', async () => {
    const calls = stub(() => null)
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost={false} />, '/bookkeeping/income-tax')
    expect(screen.getByText("Only owners and admins see the partners' tax figures.")).toBeInTheDocument()
    expect(calls).toHaveLength(0)
  })
})

describe('Income tax deductions', () => {
  it('ticks the hours criterion and shows the deductions it gives', async () => {
    const after = tax({ partners: [partner('p-a', 'Anna', {
      facts: { meets_hours: true, starter: false },
      deductions: { kia_minor: 70000, profit_minor: 5930000, self_employed_minor: 247000, starter_minor: 0, entrepreneur_minor: 247000,
        sme_exemption_minor: 721740, taxable_minor: 4961260, hours_not_met: false, self_employed_capped: false },
    })] })
    const calls = stub((m, path) => (path.endsWith('/periods') ? years : m === 'PUT' ? after : tax()))
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax')
    expect(await screen.findByText(/Without the hours criterion/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('checkbox', { name: /Worked at least 1225 hours/ }))
    await screen.findByRole('button', { name: 'Copy − Zelfstandigenaftrek' })
    const put = calls.find(c => c.method === 'PUT')!
    expect(put.path).toBe('/api/v1/financial-years/y25/income-tax/partners/p-a/facts')
    expect(put.body).toEqual({ meets_hours: true, starter: false })
    expect(screen.getByRole('checkbox', { name: /Worked at least/ })).toBeChecked()
    expect(screen.queryByText(/Without the hours criterion/)).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Copy Taxable profit from the business' })).toBeInTheDocument()
  })

  it('lists the assets bought, and leaves one out of the KIA', async () => {
    const kia = (excluded: boolean) => ({
      assets: [
        { asset_id: 'car', name: 'Car', cost_minor: 2000000, counted: !excluded, not_counted: excluded ? 'excluded' as const : null },
        { asset_id: 'mouse', name: 'Mouse', cost_minor: 2000, counted: false, not_counted: 'below_minimum' as const },
      ],
      eligible_minor: excluded ? 0 : 2000000, deduction_minor: excluded ? 0 : 560000,
    })
    const calls = stub((m, path) => (path.endsWith('/periods') ? years : tax({ kia: kia(m === 'PUT') })))
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax')
    expect(await screen.findByRole('link', { name: 'Car' })).toHaveAttribute('href', '/assets/car')
    expect(screen.getByText('below the minimum')).toBeInTheDocument()
    expect(screen.queryByRole('checkbox', { name: 'Leave Mouse out of the KIA' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Check or change the figures' })).toHaveAttribute('href', '/bookkeeping/income-tax/figures?year=y25')
    await userEvent.click(screen.getByRole('checkbox', { name: 'Leave Car out of the KIA' }))
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Leave Car out of the KIA' })).toBeChecked())
    const put = calls.find(c => c.method === 'PUT')!
    expect(put.path).toBe('/api/v1/financial-years/y25/income-tax/kia')
    expect(put.body).toEqual({ excluded_asset_ids: ['car'] })
  })
})

describe('Income tax ticks', () => {
  it('show at once, and go back when the save fails', async () => {
    let fail = false
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), 'http://localhost').pathname
      if ((init?.method ?? 'GET') === 'PUT' && fail) {
        const envelope = { data: null, error: { code: 'INTERNAL_ERROR', message: 'down' } }
        return { ok: false, status: 500, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
      }
      const envelope = { data: path.endsWith('/periods') ? years : tax(), error: null }
      return { ok: true, status: 200, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
    }))
    fail = true
    renderAt(<IncomeTaxPage token="t" currency="EUR" canPost />, '/bookkeeping/income-tax')
    const box = await screen.findByRole('checkbox', { name: /Worked at least/ })
    await userEvent.click(box)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(box).not.toBeChecked()
  })
})
