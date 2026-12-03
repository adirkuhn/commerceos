// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { EmailInSection } from '../EmailInSection'
import { CodedApiError } from '../../api/codedApiError'
import type { Mailbox } from '../mailboxApi'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../mailboxApi', () => ({
  getMailbox: vi.fn(),
  saveMailbox: vi.fn(),
  deleteMailbox: vi.fn(),
  testMailbox: vi.fn(),
}))
import * as api from '../mailboxApi'

const saved: Mailbox = {
  enabled: true, host: 'imap.example.com', port: 993, security: 'tls', username: 'docs@example.com', has_password: true,
  folder: 'INBOX', processed_folder: 'Processed', failures: 0, last_checked_at: '2026-12-03T09:00:00Z', last_error_code: '',
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('EmailInSection', () => {
  it('sets a mailbox up, with the password only when typed', async () => {
    vi.mocked(api.getMailbox).mockResolvedValue(null)
    vi.mocked(api.saveMailbox).mockResolvedValue(saved)
    render(<EmailInSection />)

    expect(await screen.findByText('No mailbox set up yet.')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Mail server (IMAP)'), 'imap.example.com')
    await userEvent.type(screen.getByLabelText('User name'), 'docs@example.com')
    await userEvent.type(screen.getByLabelText('Password'), 'secret')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.saveMailbox).toHaveBeenCalledWith('tok', {
      enabled: true, host: 'imap.example.com', port: 993, security: 'tls', username: 'docs@example.com', password: 'secret',
      folder: 'INBOX', processed_folder: 'Processed',
    }))
    expect(await screen.findByRole('status')).toHaveTextContent('Saved.')
    expect(screen.getByLabelText('Password')).toHaveValue('')
    expect(screen.getByLabelText('Password')).toHaveAttribute('placeholder', 'Leave empty to keep the saved password')
  })

  it('keeps the stored password and moves the port with the connection type', async () => {
    vi.mocked(api.getMailbox).mockResolvedValue(saved)
    vi.mocked(api.testMailbox).mockResolvedValue(undefined)
    render(<EmailInSection />)

    await userEvent.selectOptions(await screen.findByLabelText('Connection'), 'starttls')
    expect(screen.getByLabelText('Port')).toHaveValue(143)
    await userEvent.click(screen.getByRole('button', { name: 'Test connection' }))

    await waitFor(() => expect(api.testMailbox).toHaveBeenCalled())
    const body = vi.mocked(api.testMailbox).mock.calls[0][1]
    expect(body).not.toHaveProperty('password')
    expect(body.security).toBe('starttls')
    expect(await screen.findByRole('status')).toHaveTextContent('The mailbox can be read.')
  })

  it('shows what the server said when the test fails', async () => {
    vi.mocked(api.getMailbox).mockResolvedValue(saved)
    vi.mocked(api.testMailbox).mockRejectedValue(new CodedApiError('EMAIL_IN_LOGIN_FAILED', 'refused', 'Invalid credentials'))
    render(<EmailInSection />)

    await userEvent.click(await screen.findByRole('button', { name: 'Test connection' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('The mail server refused the user name or password. (Invalid credentials)')
  })

  it('says why reading fails and when it is tried again', async () => {
    vi.mocked(api.getMailbox).mockResolvedValue({ ...saved, failures: 3, last_error_code: 'EMAIL_IN_LOGIN_FAILED', next_attempt_at: '2026-12-03T10:00:00Z' })
    render(<EmailInSection />)

    const note = await screen.findByTestId('email-in-failing')
    expect(note).toHaveTextContent('Reading failed 3 times in a row: The mail server refused the user name or password.')
  })

  it('removes the mailbox after asking', async () => {
    vi.mocked(api.getMailbox).mockResolvedValue(saved)
    vi.mocked(api.deleteMailbox).mockResolvedValue(undefined)
    render(<EmailInSection />)

    await userEvent.click(await screen.findByRole('button', { name: 'Remove mailbox' }))
    const dialog = await screen.findByRole('alertdialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove mailbox' }))

    await waitFor(() => expect(api.deleteMailbox).toHaveBeenCalledWith('tok'))
    expect(await screen.findByText('No mailbox set up yet.')).toBeInTheDocument()
  })
})
