// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { LedgerAccount } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
vi.mock('../api', () => ({ listLedgerAccountDuplicates: vi.fn() }))
import * as api from '../api'
import { LedgerDuplicates } from '../LedgerDuplicates'

const account = (over: Partial<LedgerAccount>): LedgerAccount =>
  ({ id: 'a', code: '4500', name: 'Office', type: 'expenses', taxonomy: '', role: '', archived: false, ...over }) as LedgerAccount

beforeEach(() => vi.clearAllMocks())

describe('LedgerDuplicates', () => {
  it('lists the accounts that may be one twice, read-only, with what to do', async () => {
    vi.mocked(api.listLedgerAccountDuplicates).mockResolvedValue([
      { a: account({}), b: account({ id: 'b', code: '4510', name: 'office', archived: true }), reasons: ['same_name'] },
    ])
    renderAt(<LedgerDuplicates accounts={[]} />, '/settings/chart')
    expect(await screen.findByText(/1 pair of accounts may be one account twice/)).toBeInTheDocument()
    expect(screen.getByTestId('ledger-duplicate')).toHaveTextContent('4500 Office')
    expect(screen.getByTestId('ledger-duplicate')).toHaveTextContent('4510 office (archived)')
    expect(screen.getByText(/Accounts are never merged/)).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('shows nothing without pairs', async () => {
    vi.mocked(api.listLedgerAccountDuplicates).mockResolvedValue([])
    renderAt(<LedgerDuplicates accounts={[]} />, '/settings/chart')
    await waitFor(() => expect(api.listLedgerAccountDuplicates).toHaveBeenCalled())
    expect(screen.queryByText(/may be one account twice/)).not.toBeInTheDocument()
  })
})
