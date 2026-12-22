// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import { renderAt } from '../../test/renderAt'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'
import { invoice, issued } from './fixtures'
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
import { ReopenButton } from '../ReopenButton'

afterEach(() => { vi.unstubAllGlobals() })

describe('ReopenButton', () => {
  let onReopened: ReturnType<typeof vi.fn>
  let onError: ReturnType<typeof vi.fn>
  beforeEach(() => { onReopened = vi.fn(); onError = vi.fn() })

  it('reopens an invoice nobody has seen after confirming the number it keeps, through the routes of invoices.reopen', async () => {
    const reopened = invoice({ number: '2026-0001', status: 'draft', issue_date: '2026-11-01' })
    const writes = recordWrites(method => (method === 'GET' ? { allowed: true, code: null, message: null } : reopened))
    renderAt(<ReopenButton token="t" invoice={issued()} onReopened={onReopened} onError={onError} />, '/invoices/inv-1')

    const edit = await screen.findByRole('button', { name: 'Edit' })
    await waitFor(() => expect(edit).toHaveAttribute('aria-disabled', 'false'))
    await userEvent.click(edit)
    const dialog = await acceptConfirm()

    expect(dialog).toHaveTextContent('The invoice goes back to draft. Its number 2026-0001 is kept')
    await waitFor(() => expect(onReopened).toHaveBeenCalledWith(reopened))
    expect(writes).toEqual(['POST /api/v1/invoices/inv-1/reopen'])
    expectWritesCoveredBy('invoices.reopen', writes)
  })

  it('stays disabled and says why when it cannot be reopened', async () => {
    const writes = recordWrites(() => ({ allowed: false, code: 'INVOICE_REOPEN_SENT', message: 'sent' }))
    renderAt(<ReopenButton token="t" invoice={issued()} onReopened={onReopened} onError={onError} />, '/invoices/inv-1')

    const edit = await screen.findByRole('button', { name: 'Edit' })
    await waitFor(() => expect(edit).toHaveAttribute('title', expect.stringContaining('Make a credit note and a new invoice instead')))
    expect(edit).toHaveAttribute('aria-disabled', 'true')
    expect(edit).toHaveAccessibleDescription(/has been sent/)
    await userEvent.click(edit)

    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(writes).toEqual([])
  })
})
