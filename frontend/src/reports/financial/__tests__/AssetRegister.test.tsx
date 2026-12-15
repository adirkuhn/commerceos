// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectHoverCard } from '../../../test/hoverCard'
import type { AssetRegister } from '../../../journal/reports/types'

vi.mock('../../../journal/reports/api', () => ({ getAssetRegister: vi.fn(), exportAssetRegister: vi.fn() }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
vi.mock('../../../fixedassets/api', () => ({ getAsset: vi.fn(async () => ({ id: 'a-1', name: 'Delivery van', purchase_date: '2026-03-15', cost_minor: 1000000, book_value_minor: 775000 })) }))
vi.mock('../../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ default_currency: 'EUR' })) }))
vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../../journal/useBooks', () => ({ useBooks: () => ({ accounts: [{ id: 'a' }], currency: 'EUR', error: '' }) }))
import * as api from '../../../journal/reports/api'
import { AssetRegisterPage } from '../FinancialReports'

const amounts = { cost_start: 0, additions: 1000000, accumulated_start: 0, depreciation: 225000, disposed_cost: 0, disposed_accumulated: 0,
  cost_end: 1000000, accumulated_end: 225000, book_value_end: 775000 }
const reg: AssetRegister = { from: '2026-01-01', to: '2026-12-31', totals: amounts,
  rows: [{ asset_id: 'a1', name: 'Delivery van', purchase_date: '2026-03-15', ...amounts }] }

beforeEach(() => vi.clearAllMocks())

describe('AssetRegisterPage', () => {
  it('lists each asset linked to its page with the totals, and exports', async () => {
    vi.mocked(api.getAssetRegister).mockResolvedValue(reg)
    vi.mocked(api.exportAssetRegister).mockResolvedValue()
    renderAt(<AssetRegisterPage />, '/reports/asset-register')

    const row = await screen.findByTestId('register-a1')
    expect(within(row).getByRole('link', { name: 'Delivery van' })).toHaveAttribute('href', '/assets/a1')
    expect(within(screen.getByTestId('register-total')).getByText('€7,750.00')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /CSV/ }))
    await waitFor(() => expect(api.exportAssetRegister).toHaveBeenCalledWith('t', expect.objectContaining({ from: expect.any(String) }), 'csv', 'nl'))
  })

  it('shows an asset’s card', async () => {
    vi.mocked(api.getAssetRegister).mockResolvedValue(reg)
    renderAt(<AssetRegisterPage />, '/reports/asset-register')

    const row = await screen.findByTestId('register-a1')
    await expectHoverCard(within(row).getByRole('link', { name: 'Delivery van' }), '/assets/a1')
  })
})
