// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { WhatsAppAssistantModal } from '../WhatsAppAssistantModal'
import * as api from '../api'
import type { Connection } from '../types'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

const conn = { id: 'conn-1', provider: 'whatsapp' } as Connection

// #379: the WhatsApp assistant is off until the shop switches it on.
describe('WhatsAppAssistantModal', () => {
  it('starts off and switches the assistant on', async () => {
    const set = vi.spyOn(api, 'setWhatsAppAssistant').mockResolvedValue({ ...conn, whatsapp_assistant_enabled: true })
    const onSaved = vi.fn()
    render(<WhatsAppAssistantModal connection={conn} onClose={() => {}} onSaved={onSaved} />)
    const box = screen.getByLabelText("Answer customers' messages with the assistant")
    expect(box).not.toBeChecked()
    await userEvent.click(box)
    await userEvent.click(screen.getByText('Save'))
    await waitFor(() => expect(set).toHaveBeenCalledWith('t', 'conn-1', true))
    expect(onSaved).toHaveBeenCalled()
  })

  it('switches it off', async () => {
    const set = vi.spyOn(api, 'setWhatsAppAssistant').mockResolvedValue({ ...conn, whatsapp_assistant_enabled: false })
    render(<WhatsAppAssistantModal connection={{ ...conn, whatsapp_assistant_enabled: true }} onClose={() => {}} onSaved={() => {}} />)
    await userEvent.click(screen.getByLabelText("Answer customers' messages with the assistant"))
    await userEvent.click(screen.getByText('Save'))
    await waitFor(() => expect(set).toHaveBeenCalledWith('t', 'conn-1', false))
  })

  it('shows the error', async () => {
    vi.spyOn(api, 'setWhatsAppAssistant').mockRejectedValue(new Error('not a WhatsApp connection'))
    render(<WhatsAppAssistantModal connection={conn} onClose={() => {}} onSaved={() => {}} />)
    await userEvent.click(screen.getByText('Save'))
    expect(await screen.findByRole('alert')).toHaveTextContent('not a WhatsApp connection')
  })

  it('calls only the routes its rules allow', async () => {
    const writes = recordWrites(() => conn)
    render(<WhatsAppAssistantModal connection={conn} onClose={() => {}} onSaved={() => {}} />)
    await userEvent.click(screen.getByText('Save'))
    await waitFor(() => expect(writes.length).toBeGreaterThan(0))
    expectWritesCoveredBy('integrations.whatsappAssistant', writes)
  })
})
