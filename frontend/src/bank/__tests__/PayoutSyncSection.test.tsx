// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'
import { clearRulesCache } from '../../auth/useCanWrite'
import type { PayoutSync } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))
// A signed-in session (the section offers its writes only inside one).
vi.mock('../../auth/authContextObject', async () => ({ AuthContext: (await import('react')).createContext({}) }))

import { PayoutSyncSection } from '../PayoutSyncSection'

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner' })

const linked = (over: Partial<PayoutSync> = {}): PayoutSync => ({
  account_id: 'acc-s', connection_id: 'conn-s', sync_from: '2026-11-01', behind: false, pending: false, failures: 0, ...over,
})

// A shop's Stripe connection and the account's sync, as the server keeps
// them; every write is recorded.
function server(start: PayoutSync | null, after: PayoutSync = linked(), payouts: { paid_on: string }[] = []) {
  let sync = start
  const bodies: unknown[] = []
  const writes = recordWrites((_m, path) => {
    if (path.endsWith('/iam/me/permissions')) return { permissions: [] }
    if (path.endsWith('/integrations/connections')) return [
      { id: 'conn-s', provider: 'stripe', store_url: '', status: 'connected' },
      { id: 'conn-r', provider: 'revolut', store_url: '', status: 'connected' },
      { id: 'conn-w', provider: 'woocommerce', store_url: 'https://shop.example', status: 'connected' },
    ]
    if (path.endsWith('/payouts')) return payouts
    return sync
  })
  const fetchMock = vi.mocked(fetch)
  const answer = fetchMock.getMockImplementation()!
  fetchMock.mockImplementation(async (input, init) => {
    const path = new URL(String(input), 'http://localhost').pathname
    const method = init?.method ?? 'GET'
    if (path.endsWith('/payout-sync') || path.endsWith('/payout-sync/run')) {
      if (method === 'PUT') { bodies.push(JSON.parse(String(init!.body))); sync = after }
      if (method === 'POST') sync = after
      if (method === 'DELETE') { sync = null; await answer(input, init); return { ok: true, status: 204, json: () => Promise.resolve(null) } as Response }
      if (!sync) {
        await answer(input, init)
        const body = { data: null, error: { code: 'PAYOUT_SYNC_NOT_FOUND', message: 'not found' } }
        return { ok: false, status: 404, json: () => Promise.resolve(body) } as Response
      }
    }
    return answer(input, init)
  })
  return { writes, bodies }
}

// #329: a Stripe account reads its payout reports automatically.
describe('PayoutSyncSection', () => {
  it('starts reading through the Stripe connection from the day picked', async () => {
    const { writes, bodies } = server(null, linked({ last_synced_at: '2026-11-21T08:00:00Z', synced_to: '2026-11-20T00:00:00Z' }))
    const onSynced = vi.fn()
    renderAt(<PayoutSyncSection token="t" accountId="acc-s" provider="stripe" onSynced={onSynced} />, '/bank/acc-s')
    const from = await screen.findByLabelText('Read payouts from')
    expect(screen.queryByLabelText('Connection')).toBeNull()
    await userEvent.type(from, '2026-11-01')
    await userEvent.click(screen.getByRole('button', { name: 'Read automatically' }))
    expect(await screen.findByText(/Read automatically through Stripe/)).toBeInTheDocument()
    expect(bodies).toEqual([{ connection_id: 'conn-s', sync_from: '2026-11-01' }])
    expect(screen.getByText(/Last read/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Sync now' }))
    await waitFor(() => expect(onSynced).toHaveBeenCalled())
    await userEvent.click(screen.getByRole('button', { name: 'Stop reading' }))
    expect(await screen.findByLabelText('Read payouts from')).toBeInTheDocument()
    expectWritesCoveredBy('bank.payoutSync', writes)
  })

  it('tells a failure in the shop\'s language', async () => {
    server(linked({ last_error_code: 'PAYOUT_SYNC_PERMISSION', failures: 1, next_attempt_at: '2026-11-21T09:00:00Z' }))
    renderAt(<PayoutSyncSection token="t" accountId="acc-s" provider="stripe" onSynced={vi.fn()} />, '/bank/acc-s')
    expect(await screen.findByRole('status')).toHaveTextContent('may not read reports')
    expect(screen.getByText(/Not read yet/)).toBeInTheDocument()
  })

  it('shows the state, without the buttons, to a user without the rule', async () => {
    auth.role = 'customer_user'
    server(linked({ pending: true }))
    renderAt(<PayoutSyncSection token="t" accountId="acc-s" provider="stripe" onSynced={vi.fn()} />, '/bank/acc-s')
    expect(await screen.findByText(/making the next report/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Sync now' })).toBeNull()
  })

  it('is not offered for a provider not read automatically', () => {
    server(null)
    const { container } = renderAt(<PayoutSyncSection token="t" accountId="acc-w" provider="woo" onSynced={vi.fn()} />, '/bank/acc-w')
    expect(container).toBeEmptyDOMElement()
  })

  // #412: Revolut Merchant reads its payouts through the Revolut
  // connection, from the day after the last payout already imported, so an
  // uploaded statement's payouts are not read again.
  it('reads Revolut payouts from the day after the last one imported', async () => {
    const { bodies } = server(null, linked({ connection_id: 'conn-r' }), [{ paid_on: '2026-12-28' }])
    renderAt(<PayoutSyncSection token="t" accountId="acc-r" provider="revolut" onSynced={vi.fn()} />, '/bank/acc-r')
    const from = await screen.findByLabelText('Read payouts from')
    await waitFor(() => expect(from).toHaveValue('2026-12-29'))
    expect(screen.getByText(/after the last payout imported/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Read automatically' }))
    expect(await screen.findByText(/Read automatically through Revolut/)).toBeInTheDocument()
    expect(bodies).toEqual([{ connection_id: 'conn-r', sync_from: '2026-12-29' }])
  })
})
