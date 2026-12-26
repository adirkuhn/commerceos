// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'
import { clearRulesCache } from '../../../auth/useCanWrite'
import type { ReadReceiptSettings } from '../../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))

import { ReadReceiptSetting } from '../ReadReceiptSetting'

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner' })

// The settings the server answers with, and the user's rules (GET).
function server(start: Partial<ReadReceiptSettings> = {}, rules: string[] = []) {
  let current: ReadReceiptSettings = { ask: true, address: '', sender_address: 'hello@shop.example.com', email_in_on: true, ...start }
  const bodies: unknown[] = []
  const writes = recordWrites((_method, path) => {
    if (path.endsWith('/iam/me/permissions')) return { permissions: rules }
    return current
  })
  const fetchMock = vi.mocked(fetch)
  const answer = fetchMock.getMockImplementation()!
  fetchMock.mockImplementation(async (input, init) => {
    if (init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as { ask: boolean; address: string }
      bodies.push(body)
      current = { ...current, ...body }
    }
    return answer(input, init)
  })
  return { writes, bodies }
}

async function open() {
  await userEvent.click(await screen.findByText(/Read receipts/, { selector: 'summary' }))
}

describe('ReadReceiptSetting', () => {
  it('is on by default, to the address emails go out from', async () => {
    server()
    renderAt(<ReadReceiptSetting />, '/message-center/sent')

    expect(await screen.findByText('On', { selector: 'span' })).toBeInTheDocument()
    await open()
    expect(screen.getByLabelText('Ask for read receipts')).toBeChecked()
    expect(screen.getByLabelText('Send receipts to')).toHaveValue('')
    expect(screen.getByLabelText('Send receipts to')).toHaveAttribute('placeholder', 'hello@shop.example.com')
    expect(screen.getByText(/Empty: hello@shop.example.com, the address your emails go out from/)).toBeInTheDocument()
    expect(screen.getByText(/only sees receipts that arrive in the mailbox read by Documents by email/)).toBeInTheDocument()
    expect(screen.queryByRole('note')).not.toBeInTheDocument()
  })

  it('switches them off and sets another address, through the routes of sentEmails.readReceiptSetting', async () => {
    const { writes, bodies } = server()
    renderAt(<ReadReceiptSetting />, '/message-center/sent')
    await screen.findByText('On', { selector: 'span' })
    await open()

    await userEvent.click(screen.getByLabelText('Ask for read receipts'))
    await userEvent.type(screen.getByLabelText('Send receipts to'), ' receipts@shop.example.com ')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Saved.')
    expect(bodies).toEqual([{ ask: false, address: 'receipts@shop.example.com' }])
    expect(screen.getByText('Off', { selector: 'span' })).toBeInTheDocument()
    expect(writes).toEqual(['PUT /api/v1/read-receipt-settings'])
    expectWritesCoveredBy('sentEmails.readReceiptSetting', writes)
  })

  it('warns that receipts are not seen while email-in is off', async () => {
    server({ email_in_on: false })
    renderAt(<ReadReceiptSetting />, '/message-center/sent')
    await open()

    const note = await screen.findByRole('note')
    expect(note).toHaveTextContent('Documents by email is off, so CommerceOS sees no receipts.')
    expect(screen.getByRole('link', { name: 'Set up Documents by email' })).toHaveAttribute('href', '/settings/email-in')
  })

  it('shows an address the server refused', async () => {
    server()
    const fetchMock = vi.mocked(fetch)
    const answer = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input, init) => {
      if (init?.method === 'PUT') {
        const body = { data: null, error: { code: 'READ_RECEIPT_ADDRESS', message: 'read receipts go to one plain, valid email address' } }
        return { ok: false, status: 422, json: () => Promise.resolve(body) } as Response
      }
      return answer(input, init)
    })
    renderAt(<ReadReceiptSetting />, '/message-center/sent')
    await screen.findByText('On', { selector: 'span' })
    await open()

    await userEvent.type(screen.getByLabelText('Send receipts to'), 'nope')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Read receipts go to one plain, valid email address.')
  })

  it('a read-only user without the rule sees the setting but cannot change it', async () => {
    auth.role = 'customer_user'
    server({ ask: false })
    renderAt(<ReadReceiptSetting />, '/message-center/sent')

    expect(await screen.findByText('Off', { selector: 'span' })).toBeInTheDocument()
    await open()
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    expect(screen.getByLabelText('Ask for read receipts')).toBeDisabled()
  })

  it('a read-only user holding oms.read_receipt_settings.update may change it', async () => {
    auth.role = 'customer_user'
    server({}, ['oms.read_receipt_settings.update'])
    renderAt(<ReadReceiptSetting />, '/message-center/sent')
    await screen.findByText('On', { selector: 'span' })
    await open()

    await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument())
  })
})
