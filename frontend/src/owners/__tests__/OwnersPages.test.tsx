// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { LedgerAccount } from '../../bookkeeping/types'
import type { LegalFormState, Partner, ProfitSplit } from '../types'
import { PartnersPage } from '../PartnersPage'
import { PartnerPage } from '../PartnerPage'
import { ProfitSplitPage } from '../ProfitSplitPage'

const vof: LegalFormState = { legal_form: 'vof', splits_profit: true, max_partners: 5 }
const anna: Partner = { id: 'p-a', number: 1, name: 'Anna', joined_on: '2024-01-01', left_on: null,
  capital_account_id: 'cap', deposits_account_id: 'dep', withdrawals_account_id: 'wd', archived_at: null }
const bo: Partner = { ...anna, id: 'p-b', number: 2, name: 'Bo', joined_on: null }
const split: ProfitSplit = {
  year_id: 'y25', start_date: '2025-01-01', end_date: '2025-12-31', closed: false, legal_form: 'vof', set: false,
  problem: { code: 'OWNERS_SPLIT_MISSING', message: 'set it' }, result_minor: 100000,
  partners: [{ partner_id: 'p-a', name: 'Anna', capital_at_start_minor: 20000 }, { partner_id: 'p-b', name: 'Bo', capital_at_start_minor: 0 }],
  shares: [], allocations: [],
}

type Call = { method: string; path: string; body: unknown }

// stub answers the API by method and path, as the server's envelope.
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

const writes = (calls: Call[]) => calls.filter(c => c.method !== 'GET').map(c => `${c.method} ${c.path}`)

beforeEach(() => { vi.clearAllMocks() })
afterEach(() => { vi.unstubAllGlobals() })

describe('Partners page', () => {
  const answer = (method: string, path: string, body: unknown) => {
    if (path.endsWith('/legal-form')) return method === 'PUT' ? { legal_form: (body as { legal_form: string }).legal_form, splits_profit: false, max_partners: 0 } : vof
    if (path.endsWith('/partners')) return method === 'POST' ? bo : [anna]
    if (path.endsWith('/periods')) return { years: [{ id: 'y25', start_date: '2025-01-01', end_date: '2025-12-31', status: 'open', closable: true, reopenable: false }] }
    return null
  }

  it('lists the partners, each opening its page, and the years to split', async () => {
    stub(answer)
    renderAt(<PartnersPage token="t" canPost />, '/bookkeeping/partners')
    const link = await screen.findByRole('link', { name: 'Anna' })
    expect(link).toHaveAttribute('href', '/bookkeeping/partners/p-a')
    expect(screen.getByRole('link', { name: /^Profit split/ })).toHaveAttribute('href', '/bookkeeping/profit-split/y25')
    expect(screen.getByLabelText('Legal form')).toHaveValue('vof')
  })

  it('adds a partner and opens their page', async () => {
    const calls = stub(answer)
    const { router } = renderAt(<PartnersPage token="t" canPost />, '/bookkeeping/partners')
    await userEvent.click(await screen.findByRole('button', { name: 'Add partner' }))
    const dialog = screen.getByRole('dialog', { name: 'New partner' })
    await userEvent.type(within(dialog).getByLabelText('Name'), 'Bo')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add partner' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/bookkeeping/partners/p-b'))
    expect(calls.find(c => c.method === 'POST')!.body).toEqual({ name: 'Bo', joined_on: null })
  })

  it('changes the legal form', async () => {
    const calls = stub(answer)
    renderAt(<PartnersPage token="t" canPost />, '/bookkeeping/partners')
    await userEvent.selectOptions(await screen.findByLabelText('Legal form'), 'bv')
    await screen.findByText('Legal form saved.')
    expect(writes(calls)).toEqual(['PUT /api/v1/legal-form'])
    expect(screen.queryByRole('link', { name: 'Anna' })).not.toBeInTheDocument()
  })

  it('offers a read-only user no changes', async () => {
    stub(answer)
    renderAt(<PartnersPage token="t" canPost={false} />, '/bookkeeping/partners')
    expect(await screen.findByLabelText('Legal form')).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Add partner' })).not.toBeInTheDocument()
  })
})

describe('Partner page', () => {
  const accounts = [{ id: 'cap', code: '0510', name: 'Kapitaal Anna' }] as LedgerAccount[]

  it('shows the partner with their accounts, and archives after asking', async () => {
    const calls = stub((method) => (method === 'POST' ? { ...anna, archived_at: '2026-01-02T10:00:00Z' } : anna))
    renderAt(<PartnerPage token="t" id="p-a" editing={false} accounts={accounts} canPost />, '/bookkeeping/partners/p-a')
    expect(await screen.findByRole('link', { name: '0510 Kapitaal Anna' })).toHaveAttribute('href', '/bookkeeping/accounts/cap')
    await userEvent.click(screen.getByRole('button', { name: 'Archive' }))
    const ask = screen.getByRole('alertdialog')
    await userEvent.click(within(ask).getByRole('button', { name: 'Archive' }))
    await screen.findByText(/Archived on/)
    expect(writes(calls)).toEqual(['POST /api/v1/partners/p-a/archive'])
  })

  // A partner just added: their accounts were made after the chart was
  // read, so it is read again (once) to show them by name.
  it('reads the chart again when it lacks the partner\'s accounts', async () => {
    stub(() => anna)
    const onAccountsStale = vi.fn()
    renderAt(<PartnerPage token="t" id="p-a" editing={false} accounts={[]} canPost onAccountsStale={onAccountsStale} />, '/bookkeeping/partners/p-a')
    await waitFor(() => expect(onAccountsStale).toHaveBeenCalledTimes(1))
    await screen.findByRole('heading', { name: 'Anna' })
    expect(onAccountsStale).toHaveBeenCalledTimes(1)
  })

  it('edits at its own URL and goes back to the page', async () => {
    const calls = stub((method, _p, body) => (method === 'PUT' ? { ...anna, ...(body as object) } : anna))
    const { router } = renderAt(<PartnerPage token="t" id="p-a" editing accounts={accounts} canPost />, '/bookkeeping/partners', '/bookkeeping/partners/p-a/edit')
    const name = await screen.findByLabelText('Name')
    await userEvent.clear(name)
    await userEvent.type(name, 'Anna V.')
    await userEvent.type(screen.getByLabelText('Left on'), '2026-01-31')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/bookkeeping/partners/p-a'))
    expect(calls.find(c => c.method === 'PUT')!.body).toEqual({ name: 'Anna V.', joined_on: '2024-01-01', left_on: '2026-01-31' })
  })
})

describe('Profit split page', () => {
  it('starts with equal shares, warns until they add up to 100%, and saves', async () => {
    const saved: ProfitSplit = { ...split, set: true, problem: null,
      shares: [{ partner_id: 'p-a', labour_fee_minor: 150000, interest_basis_points: 0, share_basis_points: 6000 },
        { partner_id: 'p-b', labour_fee_minor: 0, interest_basis_points: 0, share_basis_points: 4000 }],
      allocations: [{ partner_id: 'p-a', labour_fee_minor: 150000, interest_minor: 0, share_minor: -30000, total_minor: 120000 },
        { partner_id: 'p-b', labour_fee_minor: 0, interest_minor: 0, share_minor: -20000, total_minor: -20000 }] }
    const calls = stub(method => (method === 'PUT' ? saved : split))
    renderAt(<ProfitSplitPage token="t" yearId="y25" currency="EUR" canPost />, '/bookkeeping/profit-split/y25')

    expect(await screen.findByRole('alert')).toHaveTextContent('Set how the year')
    const annaShare = screen.getByLabelText('Share % Anna')
    expect(annaShare).toHaveValue('50')
    await userEvent.clear(annaShare)
    await userEvent.type(annaShare, '70')
    expect(screen.getByText('Shares add up to 120%; they must add up to 100%.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save split' })).toBeDisabled()

    await userEvent.clear(annaShare)
    await userEvent.type(annaShare, '60')
    await userEvent.clear(screen.getByLabelText('Share % Bo'))
    await userEvent.type(screen.getByLabelText('Share % Bo'), '40')
    await userEvent.type(screen.getByLabelText('Labour fee Anna'), '1500')
    await userEvent.click(screen.getByRole('button', { name: 'Save split' }))

    await screen.findByText('Profit split saved.')
    expect(writes(calls)).toEqual(['PUT /api/v1/financial-years/y25/profit-split'])
    expect(calls.find(c => c.method === 'PUT')!.body).toEqual({ shares: [
      { partner_id: 'p-a', labour_fee_minor: 150000, interest_basis_points: 0, share_basis_points: 6000 },
      { partner_id: 'p-b', labour_fee_minor: 0, interest_basis_points: 0, share_basis_points: 4000 }] })
  })

  it('shows a closed year read-only', async () => {
    stub(() => ({ ...split, closed: true, set: true, problem: null,
      shares: [{ partner_id: 'p-a', labour_fee_minor: 0, interest_basis_points: 0, share_basis_points: 5000 },
        { partner_id: 'p-b', labour_fee_minor: 0, interest_basis_points: 0, share_basis_points: 5000 }] }))
    renderAt(<ProfitSplitPage token="t" yearId="y25" currency="EUR" canPost />, '/bookkeeping/profit-split/y25')
    await screen.findByText(/The year is closed/)
    expect(screen.queryByRole('button', { name: 'Save split' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Share % Anna')).not.toBeInTheDocument()
  })
})
