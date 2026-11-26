// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 't', user: { role: 'customer_owner' }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
vi.mock('../../settings/company/api', async importOriginal => ({
  ...await importOriginal<typeof import('../../settings/company/api')>(),
  getCompanyProfile: vi.fn().mockResolvedValue(null),
}))
vi.mock('../../bookkeeping/api', () => ({
  listVatCodes: vi.fn().mockResolvedValue([]),
  getChart: vi.fn().mockResolvedValue({ setup: null, schemes: [] }),
  setUpChart: vi.fn(),
  listLedgerAccounts: vi.fn(),
}))
const on = vi.hoisted(() => ({ modules: new Set<string>() }))
vi.mock('../../modules/ModulesProvider', () => ({
  useModules: () => ({ modules: [], ready: true, isOn: (id: string) => on.modules.has(id), setEnabled: vi.fn() }),
}))

import Settings from '../Settings'

beforeEach(() => {
  on.modules = new Set()
})

describe('Settings bookkeeping sections', () => {
  it('are not there while their modules are off', async () => {
    renderAt(<Settings />, '/settings/vat-codes')

    expect(await screen.findByRole('button', { name: 'Company' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'VAT codes' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Chart of accounts' })).not.toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'VAT codes' })).not.toBeInTheDocument()
  })

  it('VAT codes come with Invoices', async () => {
    on.modules = new Set(['invoices'])
    renderAt(<Settings />, '/settings')

    await userEvent.click(await screen.findByRole('button', { name: 'VAT codes' }))

    expect(await screen.findByRole('heading', { name: 'VAT codes' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Chart of accounts' })).not.toBeInTheDocument()
  })

  it('the chart of accounts comes with Financial', async () => {
    on.modules = new Set(['invoices', 'financial'])
    renderAt(<Settings />, '/settings/chart')

    expect(await screen.findByRole('heading', { name: 'Chart of accounts' })).toBeInTheDocument()
  })
})
