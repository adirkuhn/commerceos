// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { WhatsAppLinkStatus } from '../WhatsAppLinkStatus'
import * as api from '../api'
import type { Connection, WhatsAppLink } from '../types'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))
const canWrite = { value: true }
vi.mock('../../auth/useCanWrite', () => ({ useCanWrite: () => canWrite.value }))

beforeEach(() => { canWrite.value = true })
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

const conn = { id: 'conn-1', provider: 'whatsapp' } as Connection
const base: WhatsAppLink = { state: 'linked', can_fill: false, number_differs: false, admin_key_set: true, admin_key_refused: false }

// #368: the card shows the real link state, not just "credentials saved".
describe('WhatsAppLinkStatus', () => {
  it.each([
    ['linked', 'WhatsApp linked'],
    ['waiting_qr', 'Waiting for the QR code to be scanned'],
    ['wrong_key', 'The gateway refused the instance key'],
    ['unreachable', 'The gateway does not answer'],
  ] as const)('shows %s', async (state, text) => {
    vi.spyOn(api, 'getWhatsAppLink').mockResolvedValue({ ...base, state })
    render(<WhatsAppLinkStatus connection={conn} onNumberSaved={() => {}} />)
    expect(await screen.findByText(text)).toBeInTheDocument()
  })

  it('shows why it is unlinked', async () => {
    vi.spyOn(api, 'getWhatsAppLink').mockResolvedValue({ ...base, state: 'unlinked', reason: '401: logged out from another device' })
    render(<WhatsAppLinkStatus connection={conn} onNumberSaved={() => {}} />)
    expect(await screen.findByText('WhatsApp not linked')).toBeInTheDocument()
    expect(screen.getByText('Reason: 401: logged out from another device')).toBeInTheDocument()
  })

  it('fills an empty shop number from the linked one', async () => {
    vi.spyOn(api, 'getWhatsAppLink').mockResolvedValue({ ...base, linked_phone_e164: '31612345678', can_fill: true })
    const set = vi.spyOn(api, 'setWhatsAppShopNumber').mockResolvedValue(conn)
    const onSaved = vi.fn()
    render(<WhatsAppLinkStatus connection={conn} onNumberSaved={onSaved} />)
    await waitFor(() => expect(set).toHaveBeenCalledWith('t', 'conn-1', '+31612345678'))
    expect(set).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(onSaved).toHaveBeenCalled())
  })

  it('fills nothing for a user who may not set the number', async () => {
    canWrite.value = false
    vi.spyOn(api, 'getWhatsAppLink').mockResolvedValue({ ...base, linked_phone_e164: '31612345678', can_fill: true })
    const set = vi.spyOn(api, 'setWhatsAppShopNumber').mockResolvedValue(conn)
    render(<WhatsAppLinkStatus connection={conn} onNumberSaved={() => {}} />)
    await screen.findByText('WhatsApp linked')
    expect(set).not.toHaveBeenCalled()
  })

  it('keeps a typed number, shows both and replaces it only when asked', async () => {
    vi.spyOn(api, 'getWhatsAppLink').mockResolvedValue({ ...base, linked_phone_e164: '31612345678', saved_phone_e164: '31699999999', number_differs: true })
    const set = vi.spyOn(api, 'setWhatsAppShopNumber').mockResolvedValue(conn)
    render(<WhatsAppLinkStatus connection={conn} onNumberSaved={() => {}} />)
    expect(await screen.findByText('Saved +31699999999, but WhatsApp is linked to +31612345678.')).toBeInTheDocument()
    expect(set).not.toHaveBeenCalled()
    await userEvent.click(screen.getByText('Use the linked number'))
    await waitFor(() => expect(set).toHaveBeenCalledWith('t', 'conn-1', '+31612345678'))
  })

  it('shows an error from the state read', async () => {
    vi.spyOn(api, 'getWhatsAppLink').mockRejectedValue(new Error('boom'))
    render(<WhatsAppLinkStatus connection={conn} onNumberSaved={() => {}} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
  })

  it('calls only the routes its rules allow', async () => {
    vi.spyOn(api, 'getWhatsAppLink').mockResolvedValue({ ...base, linked_phone_e164: '31612345678', saved_phone_e164: '31699999999', number_differs: true })
    const writes = recordWrites(() => conn)
    render(<WhatsAppLinkStatus connection={conn} onNumberSaved={() => {}} />)
    await userEvent.click(await screen.findByText('Use the linked number'))
    await waitFor(() => expect(writes.length).toBeGreaterThan(0))
    expectWritesCoveredBy('integrations.whatsappShopNumber', writes)
  })
})
