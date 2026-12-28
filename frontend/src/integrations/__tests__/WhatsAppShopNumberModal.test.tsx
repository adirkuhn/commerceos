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
})
