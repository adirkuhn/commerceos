// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, it, expect } from 'vitest'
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
