// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Chart, LedgerAccount } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: auth.role } }) }))
vi.mock('../api', () => ({ getChart: vi.fn(), setUpChart: vi.fn(), listLedgerAccounts: vi.fn(), listLedgerAccountDuplicates: vi.fn(async () => []), confirmChart: vi.fn(), resetChart: vi.fn() }))
// The stock books section has tests of its own.
vi.mock('../StockBooksSection', () => ({ StockBooksSection: () => null }))

import * as api from '../api'
import { ChartSection } from '../ChartSection'

const notSetUp: Chart = {
  setup: null,
  schemes: [{
    id: 'nl-rgs-3.8', name: 'Referentie Grootboekschema (RGS)', version: '3.8', source: 'https://example.com/rgs',
    headings: [
      { code: 'BLim', name: 'Liquide middelen', sections: [{ code: 'BLimBan', name: 'Tegoeden bij banken', accounts: 12, suggested: true }] },
      { code: 'WBed', name: 'Overige bedrijfskosten', sections: [
        { code: 'WBedKan', name: 'Kantoorkosten', accounts: 19, suggested: true },
        { code: 'WBedAut', name: 'Autokosten en andere vervoermiddelen', accounts: 22, suggested: false },
      ] },
    ],
  }],
}

const accounts: LedgerAccount[] = [
  { id: 'a1', code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank', archived: false },
  { id: 'a2', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales', archived: false },
  { id: 'a3', code: '4100', name: 'Office supplies', type: 'expenses', taxonomy: '', role: '', archived: false },
]

const setUp: Chart = { setup: { scheme: '', set_up_at: '2026-11-26T10:00:00Z', confirmed: true, reset_blocked_by: [] }, schemes: [] }

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
})

describe('ChartSection', () => {
  it('offers the standard chart with common sections ticked', async () => {
    vi.mocked(api.getChart).mockResolvedValue(notSetUp)

    render(<MemoryRouter><ChartSection /></MemoryRouter>)

    expect(await screen.findByRole('radio', { name: /Referentie Grootboekschema \(RGS\) 3.8/ })).toBeChecked()
    expect(screen.getByRole('radio', { name: /Start empty/ })).not.toBeChecked()
    const costs = screen.getByRole('group', { name: 'Overige bedrijfskosten' })
    expect(within(costs).getByRole('checkbox', { name: /Kantoorkosten/ })).toBeChecked()
    expect(within(costs).getByRole('checkbox', { name: /Autokosten/ })).not.toBeChecked()
    expect(within(costs).getByText('19 accounts')).toBeInTheDocument()
  })

  it('sets up the chart with the ticked sections, then lists the accounts', async () => {
    vi.mocked(api.getChart).mockResolvedValueOnce(notSetUp).mockResolvedValue({ ...setUp, setup: { ...setUp.setup!, confirmed: false } })
    vi.mocked(api.setUpChart).mockResolvedValue(accounts)
    vi.mocked(api.listLedgerAccounts).mockResolvedValue(accounts)
    render(<MemoryRouter><ChartSection /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('checkbox', { name: /Autokosten/ }))
    await userEvent.click(screen.getByRole('checkbox', { name: /Kantoorkosten/ }))

    await userEvent.click(screen.getByRole('button', { name: 'Set up chart of accounts' }))

    await waitFor(() => expect(api.setUpChart).toHaveBeenCalledWith('t', 'nl-rgs-3.8', ['BLimBan', 'WBedAut']))
    expect(await screen.findByRole('table', { name: 'Liquid assets' })).toBeInTheDocument()
    expect(await screen.findByText('Bookkeeping has not started yet')).toBeInTheDocument()
  })

  it('can start empty: no sections to pick', async () => {
    vi.mocked(api.getChart).mockResolvedValue(notSetUp)
    vi.mocked(api.setUpChart).mockResolvedValue(accounts)
    render(<MemoryRouter><ChartSection /></MemoryRouter>)

    await userEvent.click(await screen.findByRole('radio', { name: /Start empty/ }))
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Set up chart of accounts' }))

    await waitFor(() => expect(api.setUpChart).toHaveBeenCalledWith('t', '', []))
  })

  it('lists the accounts by type once set up, marking the ones the books rely on', async () => {
    auth.role = 'customer_user'
    vi.mocked(api.getChart).mockResolvedValue(setUp)
    vi.mocked(api.listLedgerAccounts).mockResolvedValue([...accounts, { id: 'a4', code: '4900', name: 'Old costs', type: 'expenses', taxonomy: '', role: '', archived: true }])

    render(<MemoryRouter><ChartSection /></MemoryRouter>)

    const liquid = await screen.findByRole('table', { name: 'Liquid assets' })
    expect(within(liquid).getByRole('row', { name: /1100 Bank Bank account/ })).toBeInTheDocument()
    expect(screen.getByRole('table', { name: 'Expenses' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Set up chart of accounts' })).not.toBeInTheDocument()
    expect(screen.queryByText('Old costs')).not.toBeInTheDocument()
    expect(api.listLedgerAccounts).toHaveBeenCalledWith('t', { usage: false })
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  })

  it('lets owners edit the chart, asking what refers to each account', async () => {
    vi.mocked(api.getChart).mockResolvedValue(setUp)
    vi.mocked(api.listLedgerAccounts).mockResolvedValue(accounts)

    render(<MemoryRouter><ChartSection /></MemoryRouter>)

    expect(await screen.findByRole('textbox', { name: 'Name of 4100 Office supplies' })).toHaveValue('Office supplies')
    expect(api.listLedgerAccounts).toHaveBeenCalledWith('t', { usage: true })
  })

  it('shows a setup error and stays on the form', async () => {
    vi.mocked(api.getChart).mockResolvedValue(notSetUp)
    vi.mocked(api.setUpChart).mockRejectedValue(new Error('nope'))
    render(<MemoryRouter><ChartSection /></MemoryRouter>)

    await userEvent.click(await screen.findByRole('button', { name: 'Set up chart of accounts' }))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Set up chart of accounts' })).toBeEnabled()
  })

  it('only owners and admins can set it up', async () => {
    auth.role = 'customer_user'
    vi.mocked(api.getChart).mockResolvedValue(notSetUp)

    render(<MemoryRouter><ChartSection /></MemoryRouter>)

    expect(await screen.findByText(/Only owners and admins/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Set up chart of accounts' })).not.toBeInTheDocument()
  })
})

describe('ChartSection review and reset', () => {
  it('asks a newly set up chart to be checked and started', async () => {
    vi.mocked(api.getChart).mockResolvedValue({ ...setUp, setup: { ...setUp.setup!, confirmed: false } })
    vi.mocked(api.listLedgerAccounts).mockResolvedValue(accounts)
    render(<MemoryRouter><ChartSection /></MemoryRouter>)
    expect(await screen.findByText('Bookkeeping has not started yet')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Check account uses' })).toHaveAttribute('href', '/settings/bookkeeping')
  })

  it('resets the chart and offers the setup again', async () => {
    vi.mocked(api.getChart).mockResolvedValueOnce(setUp).mockResolvedValueOnce(setUp).mockResolvedValue(notSetUp)
    vi.mocked(api.listLedgerAccounts).mockResolvedValue(accounts)
    vi.mocked(api.resetChart).mockResolvedValue(undefined)
    render(<MemoryRouter><ChartSection /></MemoryRouter>)

    await userEvent.click(await screen.findByRole('button', { name: 'Reset chart of accounts…' }))
    await userEvent.type(screen.getByRole('textbox', { name: /Type reset/ }), 'reset')
    await userEvent.click(screen.getByRole('button', { name: 'Reset chart' }))

    await waitFor(() => expect(api.resetChart).toHaveBeenCalledWith('t'))
    expect(await screen.findByRole('button', { name: 'Set up chart of accounts' })).toBeInTheDocument()
  })

  it('says why a chart cannot be reset', async () => {
    vi.mocked(api.getChart).mockResolvedValue({ ...setUp, setup: { ...setUp.setup!, reset_blocked_by: ['year_closed'] } })
    vi.mocked(api.listLedgerAccounts).mockResolvedValue(accounts)
    render(<MemoryRouter><ChartSection /></MemoryRouter>)
    expect(await screen.findByText('A financial year is closed.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Reset chart of accounts…' })).not.toBeInTheDocument()
  })

  it('offers no reset to other roles', async () => {
    auth.role = 'customer_user'
    vi.mocked(api.getChart).mockResolvedValue(setUp)
    vi.mocked(api.listLedgerAccounts).mockResolvedValue(accounts)
    render(<MemoryRouter><ChartSection /></MemoryRouter>)
    await screen.findByRole('table', { name: 'Liquid assets' })
    expect(screen.queryByText('Start over')).not.toBeInTheDocument()
  })
})
