// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { RefundActions } from '../RefundActions'
import type { SalesOrderRefund, SalesOrderRefundCheck } from '../../types'
import { clearRulesCache } from '../../../auth/useCanWrite'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'

const auth = vi.hoisted(() => ({ role: 'customer_owner', rules: [] as string[] }))
vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../../iam/api', () => ({ getMyPermissions: vi.fn(async () => ({ permissions: auth.rules })) }))
vi.mock('../../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'tok', user: { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 },
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))

const base: SalesOrderRefund = {
  id: 'r-1', sales_order_id: 'so-1', line_item_id: 'li-1', item_name: 'Product B', quantity: 1, amount_minor_units: 545,
  currency_code: 'EUR', state: 'open', reason: 'out of stock', reference: '', created_at: '2026-12-20T09:00:00Z',
  route: 'woocommerce', dispatch_state: 'failed', can_try_again: true, check_outcome: '', being_sent: false,
}
const checkByHand: SalesOrderRefund = { ...base, dispatch_state: 'check_by_hand', check_outcome: 'unreachable', can_try_again: false }

function show(refund: SalesOrderRefund, onChanged = vi.fn()) {
  render(<MemoryRouter><RefundActions refund={refund} customerName="Ada Example" onChanged={onChanged} /></MemoryRouter>)
  return onChanged
}

beforeEach(() => {
  auth.role = 'customer_owner'
  auth.rules = []
  clearRulesCache()
})
afterEach(() => vi.unstubAllGlobals())

describe('RefundActions', () => {
  it('offers mark as paid, try again and refund not needed for a failed refund, and no check or match', async () => {
    show(base)
    expect(await screen.findByRole('button', { name: 'Mark the refund for Product B as paid' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again to pay back the refund for Product B' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'The refund for Product B is not needed' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Check WooCommerce again/ })).toBeNull()
    expect(screen.queryByRole('button', { name: /^Match/ })).toBeNull()
  })

  it('tries again only after a confirmation naming the amount and the customer', async () => {
    const writes = recordWrites(() => ({ ...base, dispatch_state: 'pending' }))
    const onChanged = show(base)

    fireEvent.click(await screen.findByRole('button', { name: 'Try again to pay back the refund for Product B' }))
    const confirm = await screen.findByRole('alertdialog')
    expect(confirm.textContent).toContain('Send €5.45 back to Ada Example again?')
    expect(confirm.textContent).toContain('WooCommerce is read once more first')
    expect(writes).toEqual([])
    fireEvent.click(within(confirm).getByRole('button', { name: 'Send again' }))

    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    expect(writes).toEqual(['POST /api/v1/sales-orders/so-1/refunds/r-1/try-again'])
    expectWritesCoveredBy('salesOrders.tryAgainRefund', writes)
  })

  it('sends nothing when the confirmation is cancelled', async () => {
    const writes = recordWrites(() => base)
    show(base)
    fireEvent.click(await screen.findByRole('button', { name: 'Try again to pay back the refund for Product B' }))
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(writes).toEqual([])
  })

  it('checks the route again and says what it found', async () => {
    const answer: SalesOrderRefundCheck = { refund: { ...checkByHand, check_outcome: 'none_found', can_try_again: true }, candidates: [] }
    const writes = recordWrites(() => answer)
    const onChanged = show(checkByHand)

    fireEvent.click(await screen.findByRole('button', { name: 'Check WooCommerce again for the refund of Product B' }))

    expect(await screen.findByText('WooCommerce has no refund that could be this one: you can try again.')).toBeInTheDocument()
    expect(onChanged).toHaveBeenCalled()
    expectWritesCoveredBy('salesOrders.checkRefund', writes)
  })

  it('matches a refund of another amount only once the difference is accepted', async () => {
    const answer: SalesOrderRefundCheck = {
      refund: { ...checkByHand, check_outcome: 'candidate', can_try_again: true },
      candidates: [
        { reference: 'conn:901', amount_minor_units: 545, currency_code: 'EUR', status: 'paid' },
        { reference: 'conn:902', amount_minor_units: 500, currency_code: 'EUR', status: 'paid' },
      ],
    }
    const writes = recordWrites((_m, path) => (path.endsWith('/check') ? answer : { ...checkByHand, state: 'paid', dispatch_state: 'paid_automatically' }))
    const onChanged = show(checkByHand)

    fireEvent.click(await screen.findByRole('button', { name: 'Match the refund for Product B to a refund in WooCommerce' }))
    const dialog = await screen.findByRole('dialog', { name: 'Match to a refund in WooCommerce' })
    fireEvent.click(await within(dialog).findByRole('radio', { name: /conn:902/ }))
    const match = within(dialog).getByRole('button', { name: 'Match' })
    expect(match).toBeDisabled()
    fireEvent.click(within(dialog).getByRole('checkbox', { name: /This refund is €5.45, the one in the channel €5.00/ }))
    expect(match).toBeEnabled()
    fireEvent.click(match)

    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    expect(writes).toEqual(['POST /api/v1/sales-orders/so-1/refunds/r-1/check', 'POST /api/v1/sales-orders/so-1/refunds/r-1/match'])
    expectWritesCoveredBy('salesOrders.matchRefund', writes)
  })

  it('sends again from the match dialog, confirming the route refunds are different', async () => {
    const answer: SalesOrderRefundCheck = {
      refund: { ...checkByHand, check_outcome: 'candidate', can_try_again: true },
      candidates: [{ reference: 'conn:901', amount_minor_units: 545, currency_code: 'EUR', status: 'paid' }],
    }
    const bodies: string[] = []
    const writes = recordWrites((_m, path) => (path.endsWith('/check') ? answer : { ...checkByHand, dispatch_state: 'pending' }))
    const stubbed = globalThis.fetch
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.body) bodies.push(String(init.body))
      return stubbed(input, init)
    }))
    show(checkByHand)

    fireEvent.click(await screen.findByRole('button', { name: 'Match the refund for Product B to a refund in WooCommerce' }))
    const dialog = await screen.findByRole('dialog', { name: 'Match to a refund in WooCommerce' })
    fireEvent.click(await within(dialog).findByRole('button', { name: 'None of these: send again' }))
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Send again' }))

    await waitFor(() => expect(writes).toContain('POST /api/v1/sales-orders/so-1/refunds/r-1/try-again'))
    expect(bodies).toContain(JSON.stringify({ confirm_different: ['conn:901'] }))
    expectWritesCoveredBy('salesOrders.matchRefund', writes)
  })

  it('dismisses a refund with a required reason', async () => {
    const writes = recordWrites(() => ({ ...base, state: 'dismissed', dispatch_state: 'not_needed' }))
    const onChanged = show({ ...base, dispatch_state: 'by_hand', can_try_again: false })

    fireEvent.click(await screen.findByRole('button', { name: 'The refund for Product B is not needed' }))
    const dialog = screen.getByRole('dialog', { name: 'Refund not needed' })
    const confirm = within(dialog).getByRole('button', { name: 'Not needed' })
    expect(confirm).toBeDisabled()
    fireEvent.change(within(dialog).getByLabelText('Reason'), { target: { value: 'took another product' } })
    fireEvent.click(confirm)

    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    expectWritesCoveredBy('salesOrders.dismissRefund', writes)
  })

  it('undoes a refund marked as paid by hand, with a reason', async () => {
    const writes = recordWrites(() => checkByHand)
    const onChanged = show({ ...base, state: 'paid', dispatch_state: 'paid_by_hand', paid_on: '2026-12-21' })

    expect(screen.queryByRole('button', { name: /^Mark the refund/ })).toBeNull()
    fireEvent.click(await screen.findByRole('button', { name: 'Undo marking the refund for Product B as paid' }))
    const dialog = screen.getByRole('dialog', { name: 'Undo “paid by hand”' })
    fireEvent.change(within(dialog).getByLabelText('Reason'), { target: { value: 'clicked by mistake' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Undo' }))

    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    expectWritesCoveredBy('salesOrders.undoRefundPaid', writes)
  })

  it('marks a refund paid through the API when no handler is given', async () => {
    const writes = recordWrites(() => ({ ...base, state: 'paid', dispatch_state: 'paid_by_hand' }))
    const onChanged = show(base)

    fireEvent.click(await screen.findByRole('button', { name: 'Mark the refund for Product B as paid' }))
    fireEvent.click(within(screen.getByRole('dialog', { name: 'Refund paid back' })).getByRole('button', { name: 'Mark as paid' }))

    await waitFor(() => expect(onChanged).toHaveBeenCalled())
    expectWritesCoveredBy('salesOrders.markRefundPaid', writes)
  })

  it('shows the API refusal', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({
      ok: false, status: 409,
      json: async () => ({ data: null, error: { code: 'SALES_ORDER_REFUND_NOT_RETRYABLE', message: 'not now' } }),
    })))
    show(base)
    fireEvent.click(await screen.findByRole('button', { name: 'Try again to pay back the refund for Product B' }))
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Send again' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(/.+/)
  })

  it('offers nothing to a read-only user without the refund rule, everything with it', async () => {
    auth.role = 'customer_user'
    const { unmount } = render(<MemoryRouter><RefundActions refund={base} onChanged={vi.fn()} /></MemoryRouter>)
    await waitFor(() => expect(screen.queryByRole('button')).toBeNull())
    unmount()

    auth.rules = ['oms.line_item.refund']
    clearRulesCache()
    show(base)
    expect(await screen.findByRole('button', { name: 'Try again to pay back the refund for Product B' })).toBeInTheDocument()
  })

  it('offers nothing but its state while the refund is being sent', async () => {
    show({ ...base, dispatch_state: 'pending', being_sent: true, can_try_again: false })
    await waitFor(() => expect(screen.queryByRole('button')).toBeNull())
  })

  describe('send to WooCommerce', () => {
    const byHand: SalesOrderRefund = {
      ...base, dispatch_state: 'by_hand', can_try_again: false, send_modes: ['gateway', 'record'],
      last_error: 'WooCommerce refunds of bacs are set to be paid back by hand',
    }
    const gatewayButton = 'Send the refund for Product B to WooCommerce to pay back through the payment gateway'
    const recordButton = 'Record the refund for Product B in WooCommerce, paying the customer yourself'

    it('offers both ways for a refund that may be sent, and neither when none is offered', async () => {
      show(byHand)
      expect(await screen.findByRole('button', { name: gatewayButton })).toHaveTextContent('Send through gateway')
      expect(screen.getByRole('button', { name: recordButton })).toHaveTextContent('Record in WooCommerce')
    })

    it('offers neither when the refund may not be sent', async () => {
      show({ ...byHand, send_modes: [] })
      expect(await screen.findByRole('button', { name: 'Mark the refund for Product B as paid' })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: gatewayButton })).toBeNull()
      expect(screen.queryByRole('button', { name: recordButton })).toBeNull()
    })

    it('offers only the modes listed', async () => {
      show({ ...byHand, send_modes: ['record'] })
      expect(await screen.findByRole('button', { name: recordButton })).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: gatewayButton })).toBeNull()
    })

    it('sends through the gateway only after a confirmation saying the gateway pays the customer', async () => {
      const writes = recordWrites(() => ({ ...byHand, dispatch_state: 'pending', send_mode: 'gateway', send_modes: [] }))
      const onChanged = show(byHand)

      fireEvent.click(await screen.findByRole('button', { name: gatewayButton }))
      const confirm = await screen.findByRole('alertdialog')
      expect(confirm.textContent).toContain('Pay €5.45 back to Ada Example through WooCommerce?')
      expect(confirm.textContent).toContain('payment gateway')
      expect(writes).toEqual([])
      fireEvent.click(within(confirm).getByRole('button', { name: 'Send through gateway' }))

      await waitFor(() => expect(onChanged).toHaveBeenCalled())
      expect(writes).toEqual(['POST /api/v1/sales-orders/so-1/refunds/r-1/send'])
      expectWritesCoveredBy('salesOrders.sendRefund', writes)
      expect(await screen.findByRole('status')).toHaveTextContent('sent to WooCommerce within a minute')
    })

    it('records in WooCommerce only after a confirmation saying staff pay the customer', async () => {
      const writes = recordWrites(() => ({ ...byHand, dispatch_state: 'pending', send_mode: 'record', send_modes: [] }))
      const onChanged = show(byHand)

      fireEvent.click(await screen.findByRole('button', { name: recordButton }))
      const confirm = await screen.findByRole('alertdialog')
      expect(confirm.textContent).toContain('Record the refund of €5.45 in WooCommerce?')
      expect(confirm.textContent).toContain('you pay Ada Example back yourself')
      fireEvent.click(within(confirm).getByRole('button', { name: 'Record in WooCommerce' }))

      await waitFor(() => expect(onChanged).toHaveBeenCalled())
      expect(writes).toEqual(['POST /api/v1/sales-orders/so-1/refunds/r-1/send'])
      const sent = vi.mocked(fetch).mock.calls.filter(([, init]) => init?.method === 'POST')
      expect(sent.map(([, init]) => JSON.parse(String(init?.body)))).toEqual([{ mode: 'record' }])
    })

    it('sends nothing when the confirmation is cancelled', async () => {
      const writes = recordWrites(() => byHand)
      show(byHand)
      fireEvent.click(await screen.findByRole('button', { name: gatewayButton }))
      fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Cancel' }))
      await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
      expect(writes).toEqual([])
    })

    it('hides both from a read-only user without the refund rule', async () => {
      auth.role = 'customer_user'
      show(byHand)
      await waitFor(() => expect(screen.queryByRole('button')).toBeNull())
    })
  })
})
