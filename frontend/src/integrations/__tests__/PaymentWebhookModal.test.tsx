// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { PaymentWebhookModal } from '../PaymentWebhookModal'
import * as api from '../api'
import type { Connection } from '../types'
import { CodedApiError } from '../../api/codedApiError'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

const stripe = { id: 'conn-1', provider: 'stripe' } as Connection

// #413: an existing Stripe/Revolut connection's webhook is set up at the
// provider, or by hand when the provider refuses.
describe('PaymentWebhookModal', () => {
  it('sets the webhook up at the provider', async () => {
    const register = vi.spyOn(api, 'registerPaymentWebhook').mockResolvedValue({ registered: true })
    render(<PaymentWebhookModal connection={stripe} tenantId="tenant-1" onClose={() => {}} />)
    await userEvent.click(screen.getByText('Set up automatically'))
    expect(await screen.findByRole('status')).toHaveTextContent('Webhook set up. Stripe now sends payment events to CommerceOS.')
    expect(register).toHaveBeenCalledWith('t', 'conn-1')
  })

  it('says why when the provider refuses, and offers the by-hand step', async () => {
    vi.spyOn(api, 'registerPaymentWebhook').mockRejectedValue(new CodedApiError('PAYMENT_WEBHOOK_PERMISSION', 'no'))
    const set = vi.spyOn(api, 'setWebhookSecret').mockResolvedValue({ connection_id: 'conn-1', webhook_secret: 'whsec' })
    render(<PaymentWebhookModal connection={stripe} tenantId="tenant-1" onClose={() => {}} />)
    await userEvent.click(screen.getByText('Set up automatically'))
    expect(await screen.findByRole('alert')).toHaveTextContent('may not manage webhooks')
    expect(screen.getByText(/\/webhooks\/v1\/tenant-1\/stripe$/)).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Stripe webhook signing secret'), 'whsec')
    await userEvent.click(screen.getByText('Save'))
    await waitFor(() => expect(set).toHaveBeenCalledWith('t', 'conn-1', 'whsec'))
  })

  it('calls only the routes its rules allow', async () => {
    const writes = recordWrites(() => ({ registered: true }))
    render(<PaymentWebhookModal connection={stripe} tenantId="tenant-1" onClose={() => {}} />)
    await userEvent.click(screen.getByText('Set up automatically'))
    await waitFor(() => expect(writes.length).toBeGreaterThan(0))
    expectWritesCoveredBy('integrations.paymentWebhook', writes)
  })
})
