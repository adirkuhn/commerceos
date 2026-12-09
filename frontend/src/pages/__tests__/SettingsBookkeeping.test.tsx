// @vitest-environment jsdom
import { screen } from '@testing-library/react'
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
  listTaxCountries: vi.fn().mockResolvedValue([]),
  getChart: vi.fn().mockResolvedValue({ setup: null, schemes: [] }),
  setUpChart: vi.fn(),
  listLedgerAccounts: vi.fn(),
}))
vi.mock('../../incoming/mailboxApi', () => ({ getMailbox: vi.fn().mockResolvedValue(null) }))
const on = vi.hoisted(() => ({ modules: new Set<string>() }))
vi.mock('../../modules/ModulesProvider', () => ({
  useModules: () => ({ modules: [], ready: true, isOn: (id: string) => on.modules.has(id), setEnabled: vi.fn() }),
}))

import Settings from '../Settings'

beforeEach(() => {
  on.modules = new Set()
})

describe('Settings bookkeeping sections', () => {
  it('VAT is always there; the chart of accounts waits for Financial', async () => {
    renderAt(<Settings />, '/settings/chart')

    expect(await screen.findByRole('button', { name: 'Company' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'VAT' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Chart of accounts' })).not.toBeInTheDocument()
  })

  it('the chart of accounts comes with Financial', async () => {
    on.modules = new Set(['invoices', 'financial'])
    renderAt(<Settings />, '/settings/chart')

    expect(await screen.findByRole('heading', { name: 'Chart of accounts' })).toBeInTheDocument()
  })

  it('documents by email come with Financial', async () => {
    renderAt(<Settings />, '/settings/email-in')
    expect(await screen.findByRole('button', { name: 'Company' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Documents by email' })).not.toBeInTheDocument()
  })

  it('the mailbox section shows with Financial', async () => {
    on.modules = new Set(['invoices', 'financial'])
    renderAt(<Settings />, '/settings/email-in')

    expect(await screen.findByRole('heading', { name: 'Documents by email' })).toBeInTheDocument()
    expect(screen.getByText('No mailbox set up yet.')).toBeInTheDocument()
  })
})
