// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LedgerAccount, VatCode } from '../types'

const auth: { token: string; user?: { role: string } } = { token: 't' }
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => auth }))
vi.mock('../api', () => ({
  listVatCodes: vi.fn(),
  importVatCodes: vi.fn(),
  listTaxCountries: vi.fn().mockResolvedValue([{ country: 'NL', vat_codes: true, chart_schemes: ['nl-rgs-3.8'] }]),
  listLedgerAccounts: vi.fn(),
  setVatCodeRevenueAccount: vi.fn(),
}))
const settings = { default_tax_country: '' }
vi.mock('../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings, refresh: vi.fn() }) }))

import * as api from '../api'
import { VatCodesSection } from '../VatCodesSection'

const code = (over: Partial<VatCode>): VatCode => ({
  id: 'v', key: '', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: ['1a'], active: true, position: 0, is_default: false, ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  settings.default_tax_country = ''
  auth.user = undefined
  vi.mocked(api.listLedgerAccounts).mockRejectedValue(new Error('Financial is off'))
})

const account = (id: string, code: string, name: string, type: LedgerAccount['type'] = 'revenue'): LedgerAccount =>
  ({ id, code, name, type, taxonomy: '', role: '', archived: false })

describe('VatCodesSection', () => {
  it('lists the codes by the documents they are for, with rate and return boxes', async () => {
    vi.mocked(api.listVatCodes).mockResolvedValue([
      code({ id: 'a', name: '21% VAT', boxes: ['1a'] }),
      code({ id: 'b', name: 'Exempt from VAT', rate_basis_points: 0, boxes: [], position: 1 }),
      code({ id: 'c', name: '21% VAT on EU purchases', kind: 'purchase', boxes: ['4b', '5b'], position: 2 }),
    ])

    render(<VatCodesSection />)

    const sales = await screen.findByRole('table', { name: 'Sales' })
    expect(within(sales).getByRole('row', { name: /21% VAT 21% 1a/ })).toBeInTheDocument()
    expect(within(sales).getByRole('row', { name: /Exempt from VAT 0% —/ })).toBeInTheDocument()
    const purchases = screen.getByRole('table', { name: 'Purchases' })
    expect(within(purchases).getByRole('row', { name: /21% VAT on EU purchases 21% 4b, 5b/ })).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Journal entries' })).not.toBeInTheDocument()
  })

  it('starts by picking the country to import the VAT of', async () => {
    vi.mocked(api.listVatCodes).mockResolvedValue([])
    vi.mocked(api.importVatCodes).mockResolvedValue([code({ id: 'a', name: '21% btw', is_default: true })])

    render(<VatCodesSection />)

    expect(await screen.findByText(/No VAT set up yet/)).toBeInTheDocument()
    const country = await screen.findByLabelText('Country')
    await waitFor(() => expect(within(country).getByRole('option', { name: 'Netherlands' })).toBeInTheDocument())
    await userEvent.selectOptions(country, 'NL')
    await userEvent.click(screen.getByRole('button', { name: 'Import VAT' }))

    await waitFor(() => expect(api.importVatCodes).toHaveBeenCalledWith('t', 'NL'))
    const sales = await screen.findByRole('table', { name: 'Sales' })
    expect(within(sales).getByRole('row', { name: /21% btw Default/ })).toBeInTheDocument()
  })

  it('shows the shop country and offers to bring its VAT up to date', async () => {
    settings.default_tax_country = 'NL'
    vi.mocked(api.listVatCodes).mockResolvedValue([code({ id: 'a' })])

    render(<VatCodesSection />)

    expect(await screen.findByLabelText('Country')).toHaveValue('NL')
    expect(screen.getByRole('button', { name: 'Update VAT' })).toBeInTheDocument()
  })

  it('reports a load failure', async () => {
    vi.mocked(api.listVatCodes).mockRejectedValue(new Error('down'))

    render(<VatCodesSection />)

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('lets an owner pick the revenue account each sales code books its turnover on', async () => {
    auth.user = { role: 'customer_owner' }
    vi.mocked(api.listVatCodes).mockResolvedValue([
      code({ id: 'high', name: '21% VAT', revenue_account_id: 'r-1a' }),
      code({ id: 'low', name: '9% VAT', rate_basis_points: 900, boxes: ['1b'], position: 1 }),
      code({ id: 'in', name: '21% VAT', kind: 'purchase', boxes: ['5b'], position: 2 }),
    ])
    vi.mocked(api.listLedgerAccounts).mockResolvedValue([
      account('r-1a', '8002010', 'Turnover high rate'), account('r-1b', '8002020', 'Turnover low rate'),
      account('rent', '4201040', 'Rent', 'expenses'),
      { ...account('old', '8002030', 'Old turnover'), archived: true },
    ])
    vi.mocked(api.setVatCodeRevenueAccount).mockResolvedValue(code({ id: 'low', revenue_account_id: 'r-1b' }))

    render(<VatCodesSection />)

    const low = await screen.findByLabelText('Revenue account for 9% VAT')
    expect(low).toHaveValue('')
    expect(screen.getByLabelText('Revenue account for 21% VAT')).toHaveValue('r-1a')
    expect(within(low).queryByRole('option', { name: /Rent/ })).not.toBeInTheDocument()
    expect(within(low).queryByRole('option', { name: /Old turnover/ })).not.toBeInTheDocument()
    expect(within(screen.getByRole('table', { name: 'Purchases' })).queryByRole('combobox')).not.toBeInTheDocument()

    await userEvent.selectOptions(low, 'r-1b')

    await waitFor(() => expect(api.setVatCodeRevenueAccount).toHaveBeenCalledWith('t', 'low', 'r-1b'))
    await waitFor(() => expect(screen.getByLabelText('Revenue account for 9% VAT')).toHaveValue('r-1b'))
  })

  it('puts a code back on the sales account', async () => {
    auth.user = { role: 'customer_admin' }
    vi.mocked(api.listVatCodes).mockResolvedValue([code({ id: 'high', revenue_account_id: 'r-1a' })])
    vi.mocked(api.listLedgerAccounts).mockResolvedValue([account('r-1a', '8002010', 'Turnover high rate')])
    vi.mocked(api.setVatCodeRevenueAccount).mockResolvedValue(code({ id: 'high', revenue_account_id: null }))

    render(<VatCodesSection />)
    await userEvent.selectOptions(await screen.findByLabelText('Revenue account for 21% VAT'), '')

    await waitFor(() => expect(api.setVatCodeRevenueAccount).toHaveBeenCalledWith('t', 'high', null))
  })

  it('shows other roles the account without a picker, and no column without a chart', async () => {
    vi.mocked(api.listVatCodes).mockResolvedValue([code({ id: 'high', revenue_account_id: 'r-1a' }), code({ id: 'x', name: 'Own', position: 1 })])
    vi.mocked(api.listLedgerAccounts).mockResolvedValue([account('r-1a', '8002010', 'Turnover high rate')])

    const { unmount } = render(<VatCodesSection />)

    const sales = await screen.findByRole('table', { name: 'Sales' })
    await waitFor(() => expect(within(sales).getByRole('row', { name: /21% VAT 21% 1a 8002010 Turnover high rate/ })).toBeInTheDocument())
    expect(within(sales).getByRole('row', { name: /Own 21% 1a Sales account/ })).toBeInTheDocument()
    expect(within(sales).queryByRole('combobox')).not.toBeInTheDocument()
    unmount()

    vi.mocked(api.listLedgerAccounts).mockRejectedValue(new Error('Financial is off'))
    render(<VatCodesSection />)
    await screen.findByRole('table', { name: 'Sales' })
    expect(screen.queryByRole('columnheader', { name: 'Revenue account' })).not.toBeInTheDocument()
  })

  it('reports a revenue account it could not save', async () => {
    auth.user = { role: 'customer_owner' }
    vi.mocked(api.listVatCodes).mockResolvedValue([code({ id: 'high' })])
    vi.mocked(api.listLedgerAccounts).mockResolvedValue([account('r-1a', '8002010', 'Turnover high rate')])
    vi.mocked(api.setVatCodeRevenueAccount).mockRejectedValue(new Error('boom'))

    render(<VatCodesSection />)
    await userEvent.selectOptions(await screen.findByLabelText('Revenue account for 21% VAT'), 'r-1a')

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
