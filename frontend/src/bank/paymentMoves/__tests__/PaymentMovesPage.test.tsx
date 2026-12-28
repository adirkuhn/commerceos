// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { recordWrites } from '../../../test/actionWrites'
import { PaymentMovesPage, accountLabel } from '../PaymentMovesPage'
import type { PaymentMoveOutcome, PaymentMovesPreview } from '../api'
import type { BankAccount } from '../../types'

// Moving booked payments to another money account (#325).

const account = (id: string, name: string, provider: BankAccount['provider'], ledger: string | null): BankAccount =>
  ({ id, name, kind: 'payment_provider', provider, iban: '', currency: 'EUR', active: true, opening_balance_minor: 0, opening_date: null,
    ledger_account_id: ledger, balance_minor: 0, statement_balance_minor: null } as BankAccount)

const accounts = [account('fa-stripe', 'Card payments', 'stripe', 'l-1'), account('fa-revolut', 'Revolut business', 'revolut', 'l-2'),
  account('fa-new', 'Not set up', 'other', null)]

const preview: PaymentMovesPreview = {
  from_account: { id: 'fa-stripe', name: 'Card payments', currency: 'EUR', balance_minor: 5000, after_minor: 3790 },
  to_account: { id: 'fa-revolut', name: 'Revolut business', currency: 'EUR', balance_minor: -800, after_minor: 410 },
  payments: [
    { payment_id: 'p-1', invoice_id: 'inv-1', invoice_number: '2026-0001', paid_on: '2026-11-02', books_on: '2026-11-03', locked: true,
      amount_minor: 1210, currency: 'EUR', movable: true },
    { payment_id: 'p-2', invoice_id: 'inv-2', invoice_number: '2026-0002', paid_on: '2026-11-03', books_on: '2026-11-03', locked: false,
      amount_minor: 900, currency: 'EUR', movable: false, error_code: 'PAYMENT_MOVE_IN_PAYOUT' },
  ],
  count: 1, total_minor: 1210, more: false,
}

let bodies: Record<string, unknown>
let outcomes: PaymentMoveOutcome[]

beforeEach(() => {
  bodies = {}
  outcomes = [{ payment_id: 'p-1', ok: true }]
  recordWrites((method, path) => {
    if (method === 'GET') return accounts
    return path.endsWith('/preview') ? preview : outcomes
  })
  const recorded = vi.mocked(fetch).getMockImplementation()!
  vi.mocked(fetch).mockImplementation(async (input, init) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    if (init?.body) bodies[new URL(url, 'http://localhost').pathname] = JSON.parse(String(init.body))
    return recorded(input, init)
  })
})

afterEach(() => vi.unstubAllGlobals())

const url = '/bank/payment-moves?from_account=fa-stripe&to_account=fa-revolut&start=2026-11-01&end=2026-11-30&no_order=1&prefix=MB-'

describe('accountLabel', () => {
  it('names the account, what it is and its currency', () => {
    expect(accountLabel(accounts[0], 'Stripe')).toBe('Card payments · Stripe · EUR')
  })
})

describe('PaymentMovesPage', () => {
  it('offers only accounts in the books', async () => {
    renderAt(<PaymentMovesPage token="t" onBack={vi.fn()} />, '/bank', '/bank/payment-moves')
    expect(await screen.findAllByRole('option', { name: 'Card payments · Stripe · EUR' })).not.toHaveLength(0)
    expect(screen.queryByRole('option', { name: /Not set up/ })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Check' })).toBeDisabled()
  })

  it('checks the filter from the URL, shows both balances, then moves the movable payments', async () => {
    renderAt(<PaymentMovesPage token="t" onBack={vi.fn()} />, '/bank', url)

    await userEvent.click(screen.getByRole('button', { name: 'Check' }))
    expect(await screen.findByText('2 payments booked on the account, 1 can move.')).toBeInTheDocument()
    expect(bodies['/api/v1/invoices/payment-moves/preview']).toEqual({ from_account_id: 'fa-stripe', to_account_id: 'fa-revolut',
      from: '2026-11-01', to: '2026-11-30', without_order: true, number_prefix: 'MB-' })
    expect(screen.getByText(/first open day/)).toBeInTheDocument()
    expect(screen.getByText(/part of a provider payout/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Move 1 payment to Revolut business' }))
    expect(await screen.findByText('1 payment moved.')).toBeInTheDocument()
    expect(bodies['/api/v1/invoices/payment-moves']).toEqual({ from_account_id: 'fa-stripe', to_account_id: 'fa-revolut', payment_ids: ['p-1'] })
  })

  it('tells which payments were not moved and why', async () => {
    outcomes = [{ payment_id: 'p-1', ok: false, error_code: 'PAYMENT_MOVE_NOT_ON_ACCOUNT' }]
    renderAt(<PaymentMovesPage token="t" onBack={vi.fn()} />, '/bank', url)
    await userEvent.click(screen.getByRole('button', { name: 'Check' }))
    await userEvent.click(await screen.findByRole('button', { name: /Move 1 payment/ }))
    expect(await screen.findByText('1 payment was not moved:')).toBeInTheDocument()
    expect(screen.getByText('2026-0001')).toBeInTheDocument()
  })
})
