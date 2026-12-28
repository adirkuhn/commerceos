// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { renderAt } from '../../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'
import { clearRulesCache } from '../../../auth/useCanWrite'
import type { EmailChange } from '../../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role, user_id: 'u-1' } }) }))

import { EmailChangesCard } from '../EmailChangesCard'
import EmailChangePage from '../EmailChangePage'
import { EmailChangeConfirmPage } from '../EmailChangeConfirmPage'
import { emailChangeToken } from '../emailChangeOnline'
import { listEmailChanges, requestEmailChange } from '../../api'

afterEach(() => { vi.unstubAllGlobals(); clearRulesCache() })
beforeEach(() => { auth.role = 'customer_owner' })

function change(over: Partial<EmailChange> = {}): EmailChange {
  return { id: 'ec-1', customer_id: 'c-1', old_email: 'ana@old.example', new_email: 'ana@new.example', status: 'confirmed',
    expires_at: '2026-12-30T10:00:00Z', requested_by: 'u-1', confirmed_at: '2026-12-28T11:00:00Z', decided_at: null, decided_by: '',
    reason: '', created_at: '2026-12-28T10:00:00Z', ...over }
}

// #344: staff ask for a customer's new email; the request has its own page.
describe('EmailChangesCard', () => {
  it('sends a confirmation link and lists the request', async () => {
    let list = [] as EmailChange[]
    const writes = recordWrites((method) => {
      if (method === 'POST') { list = [change({ status: 'pending' })]; return list[0] }
      return list
    })
    render(<MemoryRouter><EmailChangesCard customerId="c-1" canRequest
      request={email => requestEmailChange('tok', 'c-1', email)} list={() => listEmailChanges('tok', 'c-1')} /></MemoryRouter>)
    expect(await screen.findByText('No changes asked')).toBeInTheDocument()
    await userEvent.click(screen.getByText('Change email'))
    await userEvent.type(screen.getByLabelText('New email'), 'ana@new.example')
    await userEvent.click(screen.getByText('Send confirmation link'))
    expect(await screen.findByText('ana@new.example')).toHaveAttribute('href', '/email-changes/ec-1')
    expect(screen.getByText(/Waiting for the customer/)).toBeInTheDocument()
    expectWritesCoveredBy('customers.emailChangeRequest', writes)
  })

  it('shows why a request was refused', async () => {
    const request = vi.fn(async () => { throw new Error('this is already the customer\'s email') })
    render(<MemoryRouter><EmailChangesCard customerId="c-1" canRequest request={request} list={async () => []} /></MemoryRouter>)
    await userEvent.click(await screen.findByText('Change email'))
    await userEvent.type(screen.getByLabelText('New email'), 'ana@old.example')
    await userEvent.click(screen.getByText('Send confirmation link'))
    expect(await screen.findByRole('alert')).toHaveTextContent('already the customer')
  })

  it('offers no change to a user who may not ask for one', async () => {
    render(<MemoryRouter><EmailChangesCard customerId="c-1" canRequest={false} request={vi.fn()} list={async () => []} /></MemoryRouter>)
    expect(await screen.findByText('No changes asked')).toBeInTheDocument()
    expect(screen.queryByText('Change email')).toBeNull()
  })
})

describe('EmailChangePage', () => {
  it('approves a confirmed change', async () => {
    let current = change()
    const writes = recordWrites((method, path) => {
      if (path.endsWith('/iam/me/permissions')) return { permissions: [] }
      if (method === 'POST' && path.endsWith('/approve')) current = change({ status: 'approved', decided_at: '2026-12-28T12:00:00Z' })
      return current
    })
    renderAt(<EmailChangePage />, '/email-changes', '/email-changes/ec-1')
    expect(await screen.findByText('New email: ana@new.example')).toBeInTheDocument()
    expect(screen.getByText('Open customer')).toHaveAttribute('href', '/customers/c-1')
    await userEvent.click(screen.getByText('Approve'))
    expect(await screen.findByText('Approved')).toBeInTheDocument()
    expect(screen.queryByText('Approve')).toBeNull()
    expectWritesCoveredBy('customers.emailChangeDecide', writes)
  })

  it('refuses with a reason; a pending change cannot be approved yet', async () => {
    let current = change({ status: 'pending', confirmed_at: null })
    const writes = recordWrites((method, path) => {
      if (path.endsWith('/iam/me/permissions')) return { permissions: [] }
      if (method === 'POST') current = change({ status: 'refused', reason: 'not her' })
      return current
    })
    renderAt(<EmailChangePage />, '/email-changes', '/email-changes/ec-1')
    expect(await screen.findByText('Waiting for the customer')).toBeInTheDocument()
    expect(screen.queryByText('Approve')).toBeNull()
    await userEvent.type(screen.getByLabelText('Reason for refusing (optional)'), 'not her')
    await userEvent.click(screen.getByText('Refuse'))
    expect(await screen.findByText('not her')).toBeInTheDocument()
    expect(writes).toEqual(['POST /api/v1/customers/c-1/email-changes/ec-1/refuse'])
  })

  it('shows a read-only page to a user without the rules', async () => {
    auth.role = 'customer_user'
    recordWrites((_, path) => (path.endsWith('/iam/me/permissions') ? { permissions: [] } : change()))
    renderAt(<EmailChangePage />, '/email-changes', '/email-changes/ec-1')
    expect(await screen.findByText('Waiting for approval')).toBeInTheDocument()
    expect(screen.queryByText('Refuse')).toBeNull()
  })
})

describe('EmailChangeConfirmPage', () => {
  it('reads the token of a /e/ address only', () => {
    expect(emailChangeToken('/e/abc_DEF-123')).toBe('abc_DEF-123')
    expect(emailChangeToken('/email-changes/x')).toBe('')
  })

  it('confirms with a button, not on opening', async () => {
    const writes = recordWrites(() => ({ status: 'confirmed' }))
    render(<EmailChangeConfirmPage token="tok123" />)
    expect(writes).toEqual([])
    await userEvent.click(screen.getByText('Confirm'))
    expect(await screen.findByRole('status')).toHaveTextContent('your new email address is confirmed')
    expect(writes).toEqual(['POST /api/v1/public/email-changes/tok123/confirm'])
  })

  it('says why a link does not work', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: false, status: 409, json: async () => ({ data: null, error: { code: 'CUSTOMER_EMAIL_CHANGE_EXPIRED', message: 'the confirmation link expired; ask for a new one' } }) })))
    render(<EmailChangeConfirmPage token="tok123" />)
    await userEvent.click(screen.getByText('Confirm'))
    expect(await screen.findByRole('alert')).toHaveTextContent(/expired/i)
  })
})
