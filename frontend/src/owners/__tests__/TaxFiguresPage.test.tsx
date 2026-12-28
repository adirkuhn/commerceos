// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { TaxFiguresPage } from '../TaxFiguresPage'
import type { IncomeTax, TaxParams } from '../types'
import { params2025 } from './taxFixtures'

type Call = { method: string; path: string; body: unknown }

function stub(params: (method: string, body: unknown) => TaxParams) {
  const calls: Call[] = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    const body = init?.body ? JSON.parse(String(init.body)) : null
    calls.push({ method, path: url.pathname, body })
    const envelope = { data: { year_id: 'y25', params: params(method, body) } as Partial<IncomeTax>, error: null }
    return { ok: true, status: 200, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
  }))
  return calls
}

afterEach(() => { vi.unstubAllGlobals() })

describe('Tax figures page', () => {
  it("shows the app's figures with their source, and saves the shop's own", async () => {
    const calls = stub((m, body) => (m === 'PUT' ? { ...params2025, ...(body as { params: TaxParams }).params, source: 'shop' } : params2025))
    renderAt(<TaxFiguresPage token="t" canPost />, '/bookkeeping/income-tax/figures', '/bookkeeping/income-tax/figures?year=y25')
    expect(await screen.findByRole('heading', { name: 'Tax figures 2025' })).toBeInTheDocument()
    expect(screen.getByText("The app's figures for this year")).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'https://www.belastingdienst.nl/kia-2025' })).toBeInTheDocument()
    const field = screen.getByLabelText('Zelfstandigenaftrek (€)')
    expect(field).toHaveValue('2470.00')
    await userEvent.clear(field)
    await userEvent.type(field, '2000')
    await userEvent.click(screen.getByRole('button', { name: 'Save these figures' }))
    expect(await screen.findByText('Figures saved.')).toBeInTheDocument()
    const put = calls.find(c => c.method === 'PUT')!
    expect(put.path).toBe('/api/v1/financial-years/y25/income-tax/params')
    expect((put.body as { params: { self_employed_minor: number } }).params.self_employed_minor).toBe(200000)
    expect(screen.getByText('Your own figures')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: "Use the app's figures" }))
    await waitFor(() => expect(calls.filter(c => c.method === 'PUT')).toHaveLength(2))
    expect(calls[calls.length - 1].body).toEqual({ params: null })
  })

  it('says when the app does not know the year, and refuses a figure that is not one', async () => {
    stub(() => ({ ...params2025, year: 2030, source: 'estimated' }))
    renderAt(<TaxFiguresPage token="t" canPost />, '/bookkeeping/income-tax/figures', '/bookkeeping/income-tax/figures?year=y30')
    expect(await screen.findByText(/doesn't know this year's figures yet/)).toBeInTheDocument()
    await userEvent.clear(screen.getByLabelText('MKB-winstvrijstelling (%)'))
    await userEvent.type(screen.getByLabelText('MKB-winstvrijstelling (%)'), '120')
    expect(screen.getByRole('button', { name: 'Save these figures' })).toBeDisabled()
  })
})
