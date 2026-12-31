// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { PaymentWebhookSetupStep } from '../PaymentWebhookSetupStep'

const props = {
  providerLabel: 'Stripe', dashboardHint: 'Stripe Dashboard', webhookUrl: 'https://hook', secret: '',
  onSecretChange: () => {}, onSubmit: () => {}, saving: false, error: '', saved: false,
}

// #413: after connecting, the step either says the webhook is set up or
// says why not and asks for the secret.
describe('PaymentWebhookSetupStep', () => {
  it('has nothing to paste when CommerceOS set the webhook up', async () => {
    const onDone = vi.fn()
    render(<PaymentWebhookSetupStep {...props} registered onDone={onDone} />)
    expect(screen.getByRole('status')).toHaveTextContent('CommerceOS set up the Stripe webhook itself')
    expect(screen.queryByText('https://hook')).not.toBeInTheDocument()
    await userEvent.click(screen.getByText('Done'))
    expect(onDone).toHaveBeenCalled()
  })

  it('says why it could not, then shows the by-hand step', () => {
    render(<PaymentWebhookSetupStep {...props} errorCode="PAYMENT_WEBHOOK_PERMISSION" onDone={() => {}} />)
    expect(screen.getByRole('alert')).toHaveTextContent('may not manage webhooks')
    expect(screen.getByText('https://hook')).toBeInTheDocument()
    expect(screen.getByLabelText('Stripe webhook signing secret')).toBeInTheDocument()
  })
})
