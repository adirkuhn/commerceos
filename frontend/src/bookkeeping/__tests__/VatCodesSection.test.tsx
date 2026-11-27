// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { VatCode } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))
vi.mock('../api', () => ({
  listVatCodes: vi.fn(),
  importVatCodes: vi.fn(),
  listTaxCountries: vi.fn().mockResolvedValue([{ country: 'NL', vat_codes: true, chart_schemes: ['nl-rgs-3.8'] }]),
}))
const settings = { default_tax_country: '' }
vi.mock('../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings, refresh: vi.fn() }) }))

import * as api from '../api'
import { VatCodesSection } from '../VatCodesSection'

const code = (over: Partial<VatCode>): VatCode => ({
  id: 'v', key: '', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: ['1a'], active: true, position: 0, is_default: false, ...over,
})

beforeEach(() => { vi.clearAllMocks(); settings.default_tax_country = '' })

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
})
