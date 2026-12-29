// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { WhatsAppShopNumberModal } from '../WhatsAppShopNumberModal'
import * as api from '../api'
import type { Connection } from '../types'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

const conn = { id: 'conn-1', provider: 'whatsapp', whatsapp_shop_phone_e164: '31201234567' } as Connection

// #344: the shop's own WhatsApp number, for customers' confirmation links.
describe('WhatsAppShopNumberModal', () => {
  it('shows the stored number and saves the one typed', async () => {
    const set = vi.spyOn(api, 'setWhatsAppShopNumber').mockResolvedValue({ ...conn, whatsapp_shop_phone_e164: '31207654321' })
    const onSaved = vi.fn()
    render(<WhatsAppShopNumberModal connection={conn} onClose={() => {}} onSaved={onSaved} />)
    const input = screen.getByLabelText('Number with country code')
    expect(input).toHaveValue('+31201234567')
    await userEvent.clear(input)
    await userEvent.type(input, '+31 20 7654321')
    await userEvent.click(screen.getByText('Save'))
    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(set).toHaveBeenCalledWith('t', 'conn-1', '+31 20 7654321')
  })

  it('shows the error', async () => {
    vi.spyOn(api, 'setWhatsAppShopNumber').mockRejectedValue(new Error('enter the number with its country code'))
    render(<WhatsAppShopNumberModal connection={conn} onClose={() => {}} onSaved={() => {}} />)
    await userEvent.click(screen.getByText('Save'))
    expect(await screen.findByRole('alert')).toHaveTextContent('country code')
  })

  it('calls only the routes its rules allow', async () => {
    const writes = recordWrites(() => conn)
    render(<WhatsAppShopNumberModal connection={conn} onClose={() => {}} onSaved={() => {}} />)
    await userEvent.click(screen.getByText('Save'))
    await waitFor(() => expect(writes.length).toBeGreaterThan(0))
    expectWritesCoveredBy('integrations.whatsappShopNumber', writes)
  })

  // #368: the gateway's admin key, so the linked number can be read.
  it('saves the gateway admin key and never shows it again', async () => {
    const set = vi.spyOn(api, 'setWhatsAppGatewayKey').mockResolvedValue({ ...conn, whatsapp_gateway_admin_key_set: true })
    render(<WhatsAppShopNumberModal connection={conn} onClose={() => {}} onSaved={() => {}} />)
    const input = screen.getByLabelText('Gateway admin key (optional)')
    await userEvent.type(input, 'admin-secret')
    await userEvent.click(screen.getByText('Save key'))
    await waitFor(() => expect(set).toHaveBeenCalledWith('t', 'conn-1', 'admin-secret'))
    expect(await screen.findByText('A gateway key is set: the linked number is read from the gateway.')).toBeInTheDocument()
    expect(input).toHaveValue('')
  })

  it('removes the gateway admin key', async () => {
    const set = vi.spyOn(api, 'setWhatsAppGatewayKey').mockResolvedValue({ ...conn, whatsapp_gateway_admin_key_set: false })
    render(<WhatsAppShopNumberModal connection={{ ...conn, whatsapp_gateway_admin_key_set: true }} onClose={() => {}} onSaved={() => {}} />)
    await userEvent.click(screen.getByText('Remove key'))
    await waitFor(() => expect(set).toHaveBeenCalledWith('t', 'conn-1', ''))
  })

  it('the key calls only the routes its rules allow', async () => {
    const writes = recordWrites(() => ({ ...conn, whatsapp_gateway_admin_key_set: true }))
    render(<WhatsAppShopNumberModal connection={conn} onClose={() => {}} onSaved={() => {}} />)
    await userEvent.type(screen.getByLabelText('Gateway admin key (optional)'), 'k')
    await userEvent.click(screen.getByText('Save key'))
    await waitFor(() => expect(writes.length).toBeGreaterThan(0))
    expectWritesCoveredBy('integrations.whatsappGatewayKey', writes)
  })
})
