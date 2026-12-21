// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { AsRole } from '../../test/sessionRole'
import { expectWritesCoveredBy } from '../../test/actionWrites'
import { bankTransaction } from './fixtures'
import { incomingDoc } from '../../incoming/__tests__/fixtures'
import type { PaymentSearchPage } from '../types'

vi.mock('../../incoming/api', () => ({ getIncoming: vi.fn(), recordIncomingPayment: vi.fn(), deleteIncomingPayment: vi.fn() }))
vi.mock('../PaymentDuplicates', () => ({ PaidTwice: () => null }))
vi.mock('../OpenBatchNote', () => ({ OpenBatchNote: () => null }))
import * as incomingApi from '../../incoming/api'
import { IncomingPayments } from '../../incoming/IncomingPayments'

const out = bankTransaction({ id: 'tx-out', booking_date: '2026-03-10', amount_minor: -2420, counterparty_name: 'Beispiel GmbH', description: 'F-2026-17' })
const search: PaymentSearchPage = {
  data: {
    target: { kind: 'incoming', id: 'doc-1', label: 'F-2026-17', currency: 'EUR', open_minor: 2420, money_in: false, waiting_payments: [] },
    suggestions: [{ transaction: out, account_name: 'Main account', score: 70, best: true, reasons: ['number', 'amount'] }],
    results: [{ transaction: out, account_name: 'Main account' }],
  },
  meta: { total: 1, page: 1, per_page: 20 },
}
const booked = () => incomingDoc({ status: 'booked' })

function fetchStub() {
  const calls: { method: string; path: string; body: unknown }[] = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    calls.push({ method, path: url.pathname, body: init?.body ? JSON.parse(String(init.body)) : null })
    const envelope = url.pathname.endsWith('/search') ? { ...search, error: null }
      : method === 'GET' ? { data: [], error: null } : { data: { transaction: out, payments: [], allocations: [] }, error: null }
    return { ok: true, status: 200, json: () => Promise.resolve(envelope), text: () => Promise.resolve(JSON.stringify(envelope)) }
  }))
  return calls
}

beforeEach(() => { vi.clearAllMocks() })
afterEach(() => { vi.unstubAllGlobals() })

describe('Link payment on an incoming document', () => {
  it('offers money going out and links the chosen transaction', async () => {
    const calls = fetchStub()
    const paid = incomingDoc({ status: 'booked', settlement: { paid_minor: 2420, balance_minor: 0, state: 'paid' } })
    vi.mocked(incomingApi.getIncoming).mockResolvedValue(paid)
    const onChange = vi.fn()
    renderAt(<AsRole role="customer_owner"><IncomingPayments token="t" doc={booked()} onChange={onChange} /></AsRole>, '/incoming')

    await userEvent.click(screen.getByRole('button', { name: 'Link payment' }))
    const dialog = await screen.findByRole('dialog', { name: 'Link a bank payment' })
    expect(await within(dialog).findByText(/money going out/)).toBeInTheDocument()
    const likely = within(dialog).getByRole('region', { name: 'Likely payments' })
    expect(within(likely).getByText('number in the text')).toBeInTheDocument()
    await userEvent.click(within(likely).getByText('Beispiel GmbH', { exact: false }).closest('button')!)
    expect(within(dialog).getByLabelText('Amount')).toHaveValue('24.20')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Link' }))

    await waitFor(() => expect(onChange).toHaveBeenCalledWith(paid))
    const post = calls.find(c => c.method === 'POST')!
    expect(post.path).toBe('/api/v1/bank-transactions/tx-out/matches')
    expect(post.body).toEqual({ incoming_document_id: 'doc-1', amount_minor: 2420 })
    expectWritesCoveredBy('incoming.linkPayment', calls.filter(c => c.method !== 'GET').map(c => `${c.method} ${c.path}`))
  })

  it('is not offered on a draft', () => {
    fetchStub()
    renderAt(<AsRole role="customer_owner"><IncomingPayments token="t" doc={incomingDoc()} onChange={vi.fn()} /></AsRole>, '/incoming')
    expect(screen.queryByRole('button', { name: 'Link payment' })).not.toBeInTheDocument()
  })
})
