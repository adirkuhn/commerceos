// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import { CodedApiError } from '../../api/codedApiError'
import { DocumentSendForm, type DocumentSendRequest } from '../DocumentSendForm'

const email = { to: ['jan@example.com'], subject: 'Quote Q-0007', body: 'Dear Jan,' }

function renderForm(props: Partial<Parameters<typeof DocumentSendForm>[0]> = {}) {
  const onSubmit = vi.fn(async (_req: DocumentSendRequest) => {})
  render(<DocumentSendForm title="Send quote Q-0007" initialTo={[]} load={async () => email} onSubmit={onSubmit} onClose={vi.fn()} {...props} />)
  return { onSubmit, form: screen.getByRole('dialog', { name: 'Send quote Q-0007' }) }
}

describe('document send form', () => {
  it('says the email is from a Message Center template and links to it (#409)', async () => {
    render(<MemoryRouter><DocumentSendForm title="Send quote Q-0007" initialTo={[]} load={async () => ({ ...email, template_key: 'quote' })}
      onSubmit={vi.fn()} onClose={vi.fn()} /></MemoryRouter>)

    const form = screen.getByRole('dialog', { name: 'Send quote Q-0007' })
    expect(await within(form).findByRole('link', { name: 'Edit it there' })).toHaveAttribute('href', '/message-center/templates')
    expect(within(form).getByText(/From the Message Center template/)).toBeInTheDocument()
  })

  it('without a template, no link', async () => {
    const { form } = renderForm()
    await waitFor(() => expect(within(form).getByLabelText('Subject')).toHaveValue('Quote Q-0007'))
    expect(within(form).queryByRole('link', { name: 'Edit it there' })).not.toBeInTheDocument()
  })

  it('starts from the loaded email and plans it for later', async () => {
    const { onSubmit, form } = renderForm()
    await waitFor(() => expect(within(form).getByLabelText('Subject')).toHaveValue('Quote Q-0007'))
    expect(within(form).queryByText('Send via Peppol')).not.toBeInTheDocument()
    expect(within(form).queryByText('As the customer gets it')).not.toBeInTheDocument()

    await userEvent.click(within(form).getByRole('radio', { name: /Later, at/ }))
    await userEvent.click(within(form).getByRole('button', { name: 'Plan the email' }))

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ method: 'email', recipients: ['jan@example.com'], subject: 'Quote Q-0007', body: 'Dear Jan,' }))
    const req = onSubmit.mock.calls[0][0]
    expect(new Date(req.scheduled_for!).getTime()).toBeGreaterThan(Date.now())
  })

  it('marks as sent without an email, in the document\'s words', async () => {
    const { onSubmit, form } = renderForm({ method: 'manual', manualText: 'The quote is recorded as sent today.' })
    expect(within(form).getByText('The quote is recorded as sent today.')).toBeInTheDocument()

    await userEvent.click(within(form).getByRole('button', { name: 'Mark as sent' }))

    expect(onSubmit).toHaveBeenCalledWith({ method: 'manual', idempotency_key: expect.any(String) })
  })

  it('shows why sending was refused, and why the email could not be loaded', async () => {
    const { form } = renderForm({
      load: async () => { throw 'down' },
      onSubmit: async () => { throw 'nope' },
      failedText: 'The quote could not be sent.',
    })
    expect(await within(form).findByRole('alert')).toHaveTextContent('The email could not be loaded.')

    await userEvent.click(within(form).getByRole('button', { name: 'Send now' }))
    expect(await within(form).findByRole('alert')).toHaveTextContent('The quote could not be sent.')
  })

  it('sends one action once: a retry after a dropped connection keeps its key, one after a refusal gets a new one', async () => {
    const keys: string[] = []
    let answer: () => Promise<void> = async () => { throw new TypeError('Failed to fetch') }
    const { form } = renderForm({ onSubmit: async req => { keys.push(req.idempotency_key!); await answer() } })
    await waitFor(() => expect(within(form).getByLabelText('Subject')).toHaveValue('Quote Q-0007'))
    const send = within(form).getByRole('button', { name: 'Send now' })

    await userEvent.click(send)
    await within(form).findByRole('alert')
    answer = async () => { throw new CodedApiError('DOCUMENT_SEND_FAILED', 'mail server down') }
    await userEvent.click(send)
    await waitFor(() => expect(keys).toHaveLength(2))
    answer = async () => {}
    await userEvent.click(send)
    await waitFor(() => expect(keys).toHaveLength(3))

    expect(keys[0]).toBeTruthy()
    expect(keys[1]).toBe(keys[0])
    expect(keys[2]).not.toBe(keys[1])
  })

  it('takes one click at a time', async () => {
    let release = () => {}
    const onSubmit = vi.fn(() => new Promise<void>(r => { release = r }))
    const { form } = renderForm({ onSubmit })
    await waitFor(() => expect(within(form).getByLabelText('Subject')).toHaveValue('Quote Q-0007'))
    const send = within(form).getByRole('button', { name: 'Send now' })

    await userEvent.dblClick(send)
    release()

    expect(onSubmit).toHaveBeenCalledTimes(1)
  })
})
