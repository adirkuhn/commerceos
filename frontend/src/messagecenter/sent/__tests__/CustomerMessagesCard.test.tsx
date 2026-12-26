// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { acceptConfirm, dismissConfirm } from '../../../test/confirm'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'
import { clearRulesCache } from '../../../auth/useCanWrite'
import type { SentEmail, SentEmailSummary } from '../../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))
vi.mock('../../../newsletter/download', () => ({ downloadBlob: vi.fn() }))

import { downloadBlob } from '../../../newsletter/download'
import { CustomerMessagesCard } from '../CustomerMessagesCard'

const summary: SentEmailSummary = {
  id: 'm1', source: 'automation', channel: 'email', recipient: 'ana@example.com', subject: 'Welcome back', status: 'sent', reason: '',
  rule_id: 'r1', template_id: 't1', trigger_subject: '', invoice_id: '', invoice_number: '', credit_note: false,
  quote_id: '', quote_number: '', sales_order_id: '', order_number: '', customer_id: 'c-1', customer_name: 'Ana Silva', sent_by: '', language: '',
  created_at: '2026-12-20T10:00:00Z', reads: [],
}
const exported: SentEmail[] = [{ ...summary, html_body: '<p>Welcome back</p>' }]

// A server holding the customer's messages until they are erased; the
// user's rules are answered for GET /iam/me/permissions.
function server(rules: string[] = []) {
  let erased = false
  const lists: string[] = []
  const writes = recordWrites((method, path) => {
    if (path.endsWith('/iam/me/permissions')) return { permissions: rules }
    if (path.endsWith('/sent-emails/export')) return exported
    if (method === 'POST' && path.endsWith('/sent-emails/erase')) { erased = true; return { deleted: 3 } }
    if (path.endsWith('/sent-emails')) {
      lists.push(path)
      return erased ? { items: [], total: 0, page: 1, per_page: 10 } : { items: [summary], total: 1, page: 1, per_page: 10 }
    }
    return null
  })
  return { writes, lists }
}

// jsdom's Blob has no text(); FileReader reads it.
function readText(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(reader.error)
    reader.readAsText(blob)
  })
}

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner'; vi.mocked(downloadBlob).mockClear() })

describe('CustomerMessagesCard', () => {
  it("exports the customer's messages as a JSON file", async () => {
    const { writes } = server()
    renderAt(<CustomerMessagesCard customerId="c-1" />, '/customers/c-1')
    await screen.findByRole('link', { name: 'Welcome back' })

    await userEvent.click(screen.getByRole('button', { name: 'Export messages' }))

    await waitFor(() => expect(downloadBlob).toHaveBeenCalled())
    const [blob, name] = vi.mocked(downloadBlob).mock.calls[0]
    expect(name).toBe('customer-c-1-messages.json')
    expect(blob.type).toBe('application/json')
    expect(JSON.parse(await readText(blob))).toEqual(exported)
    const fetches = vi.mocked(fetch).mock.calls.map(([url]) => String(url))
    expect(fetches.some(u => u.endsWith('/sent-emails/export?customer_id=c-1'))).toBe(true)
    expect(writes).toEqual([])
  })

  it('erases them after asking, says how many went and reads the list again, through the routes of sentEmails.erase', async () => {
    const { writes, lists } = server()
    renderAt(<CustomerMessagesCard customerId="c-1" />, '/customers/c-1')
    await screen.findByRole('link', { name: 'Welcome back' })

    await userEvent.click(screen.getByRole('button', { name: 'Erase messages' }))
    const dialog = await acceptConfirm()

    expect(dialog).toHaveTextContent('Invoice, credit note, quote and order confirmation emails stay with their document.')
    expect(await screen.findByRole('status')).toHaveTextContent('3 messages erased.')
    expect(await screen.findByText('No messages sent yet.')).toBeInTheDocument()
    expect(lists).toHaveLength(2)
    expect(writes).toEqual(['POST /api/v1/sent-emails/erase'])
    expectWritesCoveredBy('sentEmails.erase', writes)
    const erase = vi.mocked(fetch).mock.calls.find(([, init]) => init?.method === 'POST')
    expect(JSON.parse(String(erase?.[1]?.body))).toEqual({ customer_id: 'c-1' })
  })

  it('erases nothing when the question is cancelled', async () => {
    const { writes } = server()
    renderAt(<CustomerMessagesCard customerId="c-1" />, '/customers/c-1')
    await screen.findByRole('link', { name: 'Welcome back' })

    await userEvent.click(screen.getByRole('button', { name: 'Erase messages' }))
    await dismissConfirm()

    expect(writes).toEqual([])
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('shows an erase the server refused', async () => {
    server()
    const fetchMock = vi.mocked(fetch)
    const answer = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input, init) => {
      if (init?.method === 'POST') {
        const body = { data: null, error: { code: 'INTERNAL', message: 'erase failed' } }
        return { ok: false, status: 500, json: () => Promise.resolve(body) } as Response
      }
      return answer(input, init)
    })
    renderAt(<CustomerMessagesCard customerId="c-1" />, '/customers/c-1')
    await screen.findByRole('link', { name: 'Welcome back' })

    await userEvent.click(screen.getByRole('button', { name: 'Erase messages' }))
    await acceptConfirm()

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('hides Erase from a read-only user without oms.sent_emails.erase, but still exports', async () => {
    auth.role = 'customer_user'
    server([])
    renderAt(<CustomerMessagesCard customerId="c-1" />, '/customers/c-1')
    await screen.findByRole('link', { name: 'Welcome back' })

    expect(screen.getByRole('button', { name: 'Export messages' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Erase messages' })).not.toBeInTheDocument()
  })

  it('offers Erase to a read-only user holding oms.sent_emails.erase', async () => {
    auth.role = 'customer_user'
    server(['oms.sent_emails.erase'])
    renderAt(<CustomerMessagesCard customerId="c-1" />, '/customers/c-1')

    expect(await screen.findByRole('button', { name: 'Erase messages' })).toBeInTheDocument()
  })
})
