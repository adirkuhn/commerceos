// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'
import { clearRulesCache } from '../../../auth/useCanWrite'
import type { SentEmailSummary } from '../../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))

import { SentMessagesCard } from '../SentMessagesCard'

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner' })

function message(overrides: Partial<SentEmailSummary> = {}): SentEmailSummary {
  return {
    id: 'm1', source: 'order_update', channel: 'email', recipient: 'ana@example.com', subject: 'Order 1042 confirmed', status: 'sent', reason: '',
    rule_id: '', template_id: '', trigger_subject: 'oms.sales_order.created', invoice_id: '', invoice_number: '', credit_note: false,
    quote_id: '', quote_number: '', sales_order_id: 'so-1', order_number: '1042', customer_id: 'c-1', customer_name: 'Ana Silva', sent_by: '', language: '',
    created_at: '2026-12-20T10:00:00Z', reads: [], ...overrides,
  }
}

const packing = message({ id: 'm2', subject: 'Order 1042: a change to your order', trigger_subject: 'oms.sales_order.items_changed' })

function server(items: SentEmailSummary[], rules: string[] = []) {
  return recordWrites((method, path) => {
    if (path.endsWith('/iam/me/permissions')) return { permissions: rules }
    if (method === 'POST') return { queued: true }
    return { items, total: items.length, page: 1, per_page: 10 }
  })
}

describe('Send again on the packing changes message', () => {
  it('sends the packing message again and says it goes out shortly', async () => {
    const writes = server([packing, message()])
    renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')

    await userEvent.click(await screen.findByRole('button', { name: 'Send again' }))

    expect(await screen.findByRole('status')).toHaveTextContent('The message will be sent again shortly.')
    expect(writes).toEqual(['POST /api/v1/sales-orders/so-1/resend-packing-message'])
    expectWritesCoveredBy('salesOrders.resendPackingMessage', writes)
  })

  it('is offered only on the packing message, and only once', async () => {
    server([packing, message({ id: 'm3', trigger_subject: 'oms.sales_order.items_changed' }), message()])
    renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')

    expect(await screen.findAllByRole('button', { name: 'Send again' })).toHaveLength(1)
  })

  it('is not on a customer\'s messages, nor without packing messages', async () => {
    server([message()])
    renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')
    await screen.findByRole('link', { name: 'Order 1042 confirmed' })
    expect(screen.queryByRole('button', { name: 'Send again' })).not.toBeInTheDocument()
  })

  it('is hidden from a read-only user without the rule, shown with it', async () => {
    auth.role = 'customer_user'
    server([packing])
    const { unmount } = renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')
    await screen.findByRole('link', { name: packing.subject })
    expect(screen.queryByRole('button', { name: 'Send again' })).not.toBeInTheDocument()
    unmount()
    vi.unstubAllGlobals(); clearRulesCache()

    server([packing], ['oms.sales_orders.resend_packing_message'])
    renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')
    expect(await screen.findByRole('button', { name: 'Send again' })).toBeInTheDocument()
  })
})
