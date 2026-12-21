// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi } from 'vitest'
import { ReceivedEmail } from '../ReceivedEmail'

describe('ReceivedEmail', () => {
  it('names the sender and subject of the mail', () => {
    render(<ReceivedEmail email={{ from: 'Jan Voorbeeld <jan@example.com>', subject: 'Invoice 17', received_at: '2026-12-03T09:00:00Z' }} />)

    const note = screen.getByRole('note', { name: 'Received by email' })
    expect(note).toHaveTextContent('From: Jan Voorbeeld <jan@example.com>')
    expect(note).toHaveTextContent('Subject: Invoice 17')
    expect(note).toHaveTextContent('Received:')
  })
})

describe('ReceivedEmail ignore', () => {
  it('offers to ignore the sender only when asked to', async () => {
    const onIgnore = vi.fn()
    const mail = { from: 'Jan Voorbeeld <jan@example.com>', subject: 'Invoice 17', received_at: null }
    const { rerender } = render(<ReceivedEmail email={mail} />)
    expect(screen.queryByRole('button', { name: 'Ignore mails from this sender' })).not.toBeInTheDocument()

    rerender(<ReceivedEmail email={mail} onIgnore={onIgnore} />)
    await userEvent.click(screen.getByRole('button', { name: 'Ignore mails from this sender' }))
    expect(onIgnore).toHaveBeenCalled()
  })
})
