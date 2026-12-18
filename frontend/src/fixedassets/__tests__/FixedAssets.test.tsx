// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LedgerAccount } from '../../bookkeeping/types'

vi.mock('../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../api')>()),
  listAssets: vi.fn(), getAsset: vi.fn(), createAsset: vi.fn(), updateAsset: vi.fn(), deleteAsset: vi.fn(),
  disposeAsset: vi.fn(), restoreAsset: vi.fn(), getAssetAccounts: vi.fn(), setUpAssetAccounts: vi.fn(),
}))

import * as api from '../api'
import { AssetForm } from '../AssetForm'
import { AssetList } from '../AssetList'
import { AssetPage } from '../AssetPage'
import { draftFrom } from '../../pages/Assets'
import { sourcePath } from '../../journal/posting'
import { makeAssetPath } from '../../incoming/IncomingDocumentPage'
import { expectHoverCard } from '../../test/hoverCard'

vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../journal/api', async importOriginal => ({ ...(await importOriginal<object>()), getEntry: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../incoming/api', async importOriginal => ({ ...(await importOriginal<object>()), getIncoming: vi.fn(() => new Promise(() => {})), fetchIncomingThumbnail: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ default_currency: 'EUR' })) }))

const accounts: LedgerAccount[] = [
  { id: 'cost', code: '0200', name: 'Fixed assets', type: 'fixed_assets', taxonomy: '', role: 'fixed_assets', archived: false },
  { id: 'dep', code: '0210', name: 'Accumulated depreciation', type: 'fixed_assets', taxonomy: '', role: 'accumulated_depreciation', archived: false },
  { id: 'exp', code: '4800', name: 'Depreciation', type: 'expenses', taxonomy: '', role: 'depreciation', archived: false },
  { id: 'bank', code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank', archived: false },
]

const van: api.FixedAssetDetail = {
  id: 'a1', name: 'Delivery van', description: '', asset_account_id: 'cost', depreciation_account_id: 'dep', expense_account_id: 'exp',
  purchase_date: '2026-03-15', cost_minor: 1000000, residual_minor: 100000, life_months: 36, start_month: '2026-04-01', monthly_minor: 25000,
  accumulated_minor: 25000, book_value_minor: 975000, created_at: '2026-03-16T08:00:00Z',
  schedule: [
    { month: '2026-04-01', amount_minor: 25000, written: true, accumulated_minor: 25000, entry_id: 'entry-1' },
    { month: '2026-05-01', amount_minor: 25000, written: false, accumulated_minor: 50000, entry_id: null },
  ],
}

beforeEach(() => vi.clearAllMocks())

describe('AssetList', () => {
  it('lists the assets in use with their totals, and switches to those sold or scrapped', async () => {
    vi.mocked(api.listAssets).mockResolvedValue([van, { ...van, id: 'a2', name: 'Till', cost_minor: 120000, accumulated_minor: 0, book_value_minor: 120000 }])
    const open = vi.fn()
    render(<AssetList token="t" currency="EUR" canEdit onOpen={open} onNew={vi.fn()} />)

    expect(await screen.findByText('Delivery van')).toBeInTheDocument()
    expect(api.listAssets).toHaveBeenCalledWith('t', 'active')
    expect(within(screen.getByTestId('asset-total')).getByText('€10,950.00')).toBeInTheDocument()
    await userEvent.click(screen.getByText('Till'))
    expect(open).toHaveBeenCalledWith('a2')
    await userEvent.click(screen.getByRole('tab', { name: 'Sold or scrapped' }))
    await waitFor(() => expect(api.listAssets).toHaveBeenLastCalledWith('t', 'disposed'))
  })
})

describe('AssetForm', () => {
  it('adds an asset from a purchase line, leaving the accounts and first month to their defaults', async () => {
    vi.mocked(api.createAsset).mockResolvedValue(van)
    const saved = vi.fn()
    render(<AssetForm token="t" accounts={accounts} onSaved={saved} onCancel={vi.fn()}
      draft={{ name: 'Delivery van', purchaseDate: '2026-03-15', costMinor: 1000000, purchaseLine: { document_id: 'doc-1', position: 2 } }} />)

    expect(screen.getByText(/Made from a booked purchase line/)).toBeInTheDocument()
    await userEvent.clear(screen.getByLabelText('Useful life (months)'))
    await userEvent.type(screen.getByLabelText('Useful life (months)'), '36')
    await userEvent.clear(screen.getByLabelText('Residual value'))
    await userEvent.type(screen.getByLabelText('Residual value'), '1000')
    expect(screen.getByTestId('asset-monthly')).toHaveTextContent('250.00 a month')
    await userEvent.click(screen.getByRole('button', { name: 'Add asset' }))

    await waitFor(() => expect(api.createAsset).toHaveBeenCalledWith('t', {
      name: 'Delivery van', description: '', purchase_date: '2026-03-15', cost_minor: 1000000, residual_minor: 100000, life_months: 36,
      purchase_line: { document_id: 'doc-1', position: 2 },
      start_month: null, asset_account_id: null, depreciation_account_id: null, expense_account_id: null,
    }))
    expect(saved).toHaveBeenCalledWith(van)
  })

  it('picks the first month written off from month and year lists, none before the month it was bought', async () => {
    vi.mocked(api.createAsset).mockResolvedValue(van)
    render(<AssetForm token="t" accounts={accounts} onSaved={vi.fn()} onCancel={vi.fn()}
      draft={{ name: 'Delivery van', purchaseDate: '2026-03-15', costMinor: 1000000 }} />)

    const start = screen.getByRole('group', { name: 'First month written off' })
    expect(start.querySelector('input')).toBeNull()
    const month = within(start).getByRole('combobox', { name: 'Month' })
    const year = within(start).getByRole('combobox', { name: 'Year' })
    expect(within(year).queryByRole('option', { name: '2025' })).toBeNull()
    await userEvent.selectOptions(year, '2026')
    expect(within(month).getByRole('option', { name: 'February' })).toBeDisabled()
    await userEvent.selectOptions(month, 'May')
    await userEvent.click(screen.getByRole('button', { name: 'Add asset' }))
    await waitFor(() => expect(api.createAsset).toHaveBeenCalledWith('t', expect.objectContaining({ start_month: '2026-05-01' })))
  })

  it('says why the server refused', async () => {
    vi.mocked(api.createAsset).mockRejectedValue(new Error('boom'))
    render(<AssetForm token="t" accounts={accounts} onSaved={vi.fn()} onCancel={vi.fn()} />)
    await userEvent.type(screen.getByLabelText('Name'), 'Till')
    await userEvent.type(screen.getByLabelText('Bought on'), '2026-01-10')
    await userEvent.type(screen.getByLabelText('Cost (excl. VAT)'), '1200')
    await userEvent.click(screen.getByRole('button', { name: 'Add asset' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})

describe('AssetPage', () => {
  it('shows the schedule with the posted month linked, and records a sale on an account', async () => {
    vi.mocked(api.getAsset).mockResolvedValue(van)
    vi.mocked(api.disposeAsset).mockResolvedValue({ ...van, disposed_on: '2026-10-15', proceeds_minor: 900000, proceeds_account_id: 'bank', result_minor: 50000 })
    render(<MemoryRouter><AssetPage token="t" id="a1" accounts={accounts} currency="EUR" canEdit onBack={vi.fn()} /></MemoryRouter>)

    const schedule = await screen.findByTestId('asset-schedule')
    expect(within(schedule).getByRole('link', { name: 'Posted' })).toHaveAttribute('href', '/bookkeeping/entries/entry-1')
    expect(within(schedule).getByText('Planned')).toBeInTheDocument()
    await expectHoverCard(within(schedule).getByRole('link', { name: 'Posted' }), '/bookkeeping/entries/entry-1')

    await userEvent.click(screen.getByRole('button', { name: 'Sold or scrapped' }))
    const dialog = screen.getByRole('form', { name: 'Asset sold or scrapped' })
    await userEvent.clear(within(dialog).getByLabelText('Gone on'))
    await userEvent.type(within(dialog).getByLabelText('Gone on'), '2026-10-15')
    await userEvent.clear(within(dialog).getByLabelText('Sold for (0 when scrapped)'))
    await userEvent.type(within(dialog).getByLabelText('Sold for (0 when scrapped)'), '9000')
    const submit = within(dialog).getByRole('button', { name: 'Sold or scrapped' })
    expect(submit).toBeDisabled()
    await userEvent.selectOptions(within(dialog).getByRole('combobox', { name: 'Proceeds booked on' }), 'bank')
    await userEvent.click(submit)

    await waitFor(() => expect(api.disposeAsset).toHaveBeenCalledWith('t', 'a1', { disposed_on: '2026-10-15', proceeds_minor: 900000, proceeds_account_id: 'bank' }))
    expect(await screen.findByTestId('asset-result')).toHaveTextContent('Gain')
    expect(screen.getByRole('button', { name: 'Undo disposal' })).toBeInTheDocument()
  })

  it('links the purchase it came from to the incoming document, with its card', async () => {
    vi.mocked(api.getAsset).mockResolvedValue({ ...van, purchase_line: { document_id: 'doc-1', position: 2 } })
    render(<MemoryRouter><AssetPage token="t" id="a1" accounts={accounts} currency="EUR" canEdit={false} onBack={vi.fn()} /></MemoryRouter>)
    await screen.findByTestId('asset-schedule')

    await expectHoverCard(screen.getByRole('link', { name: 'Bought with this purchase' }), '/incoming/doc-1')
  })

  it('reads only for a user who cannot change it', async () => {
    vi.mocked(api.getAsset).mockResolvedValue(van)
    render(<MemoryRouter><AssetPage token="t" id="a1" accounts={accounts} currency="EUR" canEdit={false} onBack={vi.fn()} /></MemoryRouter>)
    await screen.findByTestId('asset-schedule')
    expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument()
  })
})

describe('links', () => {
  it('reads a new asset from a purchase line in the URL', () => {
    expect(draftFrom('?document=d1&position=0&name=Till&cost=120000&date=2026-01-10')).toEqual({
      name: 'Till', purchaseDate: '2026-01-10', costMinor: 120000, purchaseLine: { document_id: 'd1', position: 0 },
    })
    expect(draftFrom('?name=x')).toBeUndefined()
  })

  it('opens a new asset from a booked line at its amount before VAT', () => {
    const doc = { id: 'd1', document_date: '2026-01-10' } as Parameters<typeof makeAssetPath>[0]
    const line = { key: 'l', description: 'Till', quantity: '1', price: '1452.00', vat_code_id: 'p21', ledger_account_id: null }
    const codes = [{ id: 'p21', rate_basis_points: 2100 }] as Parameters<typeof makeAssetPath>[3]
    const q = new URLSearchParams(makeAssetPath(doc, line, 1, codes, true).split('?')[1])
    expect(Object.fromEntries(q)).toEqual({ document: 'd1', position: '1', name: 'Till', cost: '120000', date: '2026-01-10' })
    expect(new URLSearchParams(makeAssetPath(doc, line, 1, codes, false).split('?')[1]).get('cost')).toBe('145200')
  })

  it('links asset entries to the asset', () => {
    expect(sourcePath('fixed_asset', 'a1')).toBe('/assets/a1')
    expect(sourcePath('asset_disposal', 'a1')).toBe('/assets/a1')
    expect(sourcePath('asset_depreciation', 'm1', 'a1')).toBe('/assets/a1')
    expect(sourcePath('asset_depreciation', 'm1')).toBeNull()
  })
})
