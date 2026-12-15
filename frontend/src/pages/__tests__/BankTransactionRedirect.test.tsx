// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
// routes first: it imports the page, as App does.
import { REDIRECT_ROUTES } from '../../routes'
import BankTransactionRedirect from '../BankTransactionRedirect'
import { BANK_TRANSACTION_PATH, entityPath } from '../../entities/entityTypes'
import { CodedApiError } from '../../api/codedApiError'
import { bankTransaction } from '../../bank/__tests__/fixtures'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../bank/api', () => ({ getTransaction: vi.fn() }))

import * as bank from '../../bank/api'

beforeEach(() => { vi.clearAllMocks() })

// The short link, with the account page it goes on to.
function openShortLink(url: string) {
  const router = createMemoryRouter([
    { path: `${BANK_TRANSACTION_PATH}/*`, element: <BankTransactionRedirect /> },
    { path: '/bank/*', element: <p>account page</p> },
  ], { initialEntries: [url] })
  render(<RouterProvider router={router} />)
  return { router }
}

describe('bank transaction short link', () => {
  it('goes on to its account with the transaction open, replacing itself in history', async () => {
    vi.mocked(bank.getTransaction).mockResolvedValue(bankTransaction({ id: 'tx-1', account_id: 'acc-1' }))
    const { router } = openShortLink(entityPath('bank-transaction', 'tx-1'))

    await waitFor(() => expect(router.state.location.pathname).toBe('/bank/acc-1'))
    expect(router.state.location.search).toBe('?tx=tx-1')
    expect(await screen.findByText('account page')).toBeInTheDocument()
    expect(bank.getTransaction).toHaveBeenCalledWith('tok', 'tx-1')
    expect(router.state.historyAction).toBe('REPLACE')
  })

  it('says so when the transaction cannot be found', async () => {
    vi.mocked(bank.getTransaction).mockRejectedValue(new CodedApiError('BANK_TRANSACTION_NOT_FOUND', 'not found'))
    const { router } = openShortLink(entityPath('bank-transaction', 'gone'))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/bank/transactions/gone')
  })

  it('is mounted at its path, under the bank page', () => {
    expect(REDIRECT_ROUTES).toContainEqual({ nav: 'bank', path: `${BANK_TRANSACTION_PATH}/*`, Component: BankTransactionRedirect })
  })
})
