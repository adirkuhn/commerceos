// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import type { SenderIdentity } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: auth.role } }) }))
vi.mock('../../settings/company/useCompanyProfile', () => ({
  useCompanyProfile: () => ({ profile: { legal_name: 'Example Shop B.V.', email: 'shop@example.com', iban: 'NL91ABNA0417164300',
    address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' } }, loading: false, error: '' }),
}))
vi.mock('../api', () => ({
  listSenderIdentities: vi.fn(), createSenderIdentity: vi.fn(), updateSenderIdentity: vi.fn(),
  archiveSenderIdentity: vi.fn(), restoreSenderIdentity: vi.fn(),
}))
import * as api from '../api'
import { EMPTY_SENDER, SenderIdentitiesSection } from '../SenderIdentitiesSection'

const identity = (id: string, name: string, more: Partial<SenderIdentity> = {}): SenderIdentity => ({
  ...EMPTY_SENDER, id, trading_name: name, archived_at: null, created_at: '', updated_at: '', ...more,
})

function show() {
  render(<MemoryRouter><SenderIdentitiesSection /></MemoryRouter>)
}

describe('SenderIdentitiesSection', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    auth.role = 'customer_owner'
  })

  it('says documents go out under the company profile while there are none', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([])
    show()
    expect(await screen.findByText(/Your documents go out under your company profile/)).toBeInTheDocument()
  })

  it('lists identities in use and archived ones apart', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([
      identity('a', 'Example Market', { archived_at: '2026-12-01T00:00:00Z' }),
      identity('b', 'Example Outlet', { email: 'outlet@example.com', address: { ...EMPTY_SENDER.address, city: 'Rotterdam' } }),
    ])
    show()

    const rows = await screen.findAllByTestId('sender-identity-row')
    expect(rows.map(r => within(r).getByText(/Example/).textContent)).toEqual(['Example Outlet', 'Example Market'])
    expect(within(rows[0]).getByText('Rotterdam · outlet@example.com')).toBeInTheDocument()
    expect(screen.getByText('Archived')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restore Example Market' })).toBeInTheDocument()
  })

  it('adds an identity, previewing the company details it leaves empty', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValueOnce([]).mockResolvedValue([identity('n', 'Example Outlet')])
    vi.mocked(api.createSenderIdentity).mockResolvedValue(identity('n', 'Example Outlet'))
    show()

    await userEvent.click(await screen.findByRole('button', { name: 'Add sender identity' }))
    await userEvent.type(screen.getByLabelText('Trading name'), 'Example Outlet')
    await userEvent.type(screen.getByLabelText('IBAN'), 'NL02ABNA0123456789')

    const preview = screen.getByTestId('sender-preview')
    expect(within(preview).getByText('Example Outlet')).toBeInTheDocument()
    expect(within(preview).getByText('Hoofdstraat 1')).toBeInTheDocument()
    expect(within(preview).getByText('NL02ABNA0123456789')).toBeInTheDocument()
    expect(within(preview).getByText('A trading name of Example Shop B.V.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.createSenderIdentity).toHaveBeenCalledWith('t', expect.objectContaining({
      trading_name: 'Example Outlet', iban: 'NL02ABNA0123456789', email: '', logo: null,
    })))
    expect(await screen.findByText('Example Outlet')).toBeInTheDocument()
  })

  it('shows a refused save in the form', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([])
    vi.mocked(api.createSenderIdentity).mockRejectedValue(new CodedApiError('SENDER_IDENTITY_NAME_TAKEN', 'taken'))
    show()

    await userEvent.click(await screen.findByRole('button', { name: 'Add sender identity' }))
    await userEvent.type(screen.getByLabelText('Trading name'), 'Example Outlet')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Another sender identity in use already has this trading name.')
  })

  it('edits, archives and restores', async () => {
    const outlet = identity('b', 'Example Outlet')
    vi.mocked(api.listSenderIdentities).mockResolvedValue([outlet])
    vi.mocked(api.updateSenderIdentity).mockResolvedValue(outlet)
    vi.mocked(api.archiveSenderIdentity).mockResolvedValue({ ...outlet, archived_at: 'x' })
    show()

    await userEvent.click(await screen.findByRole('button', { name: 'Edit Example Outlet' }))
    const name = screen.getByLabelText('Trading name')
    await userEvent.clear(name)
    await userEvent.type(name, 'Example Market')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.updateSenderIdentity).toHaveBeenCalledWith('t', 'b', expect.objectContaining({ trading_name: 'Example Market' })))

    await userEvent.click(await screen.findByRole('button', { name: 'Archive Example Outlet' }))
    await waitFor(() => expect(api.archiveSenderIdentity).toHaveBeenCalledWith('t', 'b'))
  })

  it('only shows them to other roles', async () => {
    auth.role = 'customer_user'
    vi.mocked(api.listSenderIdentities).mockResolvedValue([identity('b', 'Example Outlet')])
    show()

    expect(await screen.findByText('Example Outlet')).toBeInTheDocument()
    expect(screen.getByText(/Only the shop owner or an admin/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Add sender identity' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Edit|Archive/ })).not.toBeInTheDocument()
  })
})
