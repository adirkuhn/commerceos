// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { WhatsAppConfirm, type WhatsAppCalls } from '../WhatsAppConfirm'
import type { Customer } from '../../types'
import { confirmPhone, createPhoneLink, sendPhoneCode, stopWhatsApp } from '../../api'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'

afterEach(() => vi.unstubAllGlobals())

function customer(over: Partial<Customer> = {}): Customer {
  return { id: 'c1', first_name: 'Ana', whatsapp_number: '', whatsapp_confirmed: false, tracking_channel: 'both', ...over } as unknown as Customer
}

const link = { id: 'v-2', url: 'https://wa.me/31201234567?text=CONFIRM-ABCDEFGH', text: 'CONFIRM-ABCDEFGH', expires_at: '2026-12-29T10:00:00Z' }

function calls(over: Partial<WhatsAppCalls> = {}): WhatsAppCalls {
  return {
    link: vi.fn(async () => link),
    sendCode: vi.fn(async () => ({ id: 'v-1', phone: '31612345678', expires_at: '2026-12-28T10:10:00Z' })),
    confirm: vi.fn(async () => customer({ whatsapp_number: '31612345678', whatsapp_confirmed: true })),
    stop: vi.fn(async () => customer({ whatsapp_number: '31612345678', tracking_channel: 'email' })),
    ...over,
  }
}

// #344: staff confirm a customer's WhatsApp number, by link or by code.
describe('WhatsAppConfirm', () => {
  it('makes a link the customer opens and sends', async () => {
    const c = calls()
    render(<WhatsAppConfirm customer={customer()} calls={c} canConfirm canStop onChanged={() => {}} />)
    await userEvent.click(screen.getByText('Confirm by WhatsApp link'))
    expect(await screen.findByText(link.url)).toBeInTheDocument()
    expect(screen.getByText('Open').closest('a')).toHaveAttribute('href', link.url)
  })

  it('sends a code and confirms with it', async () => {
    const c = calls()
    const onChanged = vi.fn()
    render(<WhatsAppConfirm customer={customer()} calls={c} canConfirm canStop onChanged={onChanged} />)
    await userEvent.click(screen.getByText('Send a code'))
    await userEvent.type(screen.getByLabelText('Number with country code'), '+31 6 12345678')
    await userEvent.click(screen.getByText('Send code'))
    expect(c.sendCode).toHaveBeenCalledWith('+31 6 12345678')

    const input = await screen.findByLabelText('Code sent to +31612345678')
    await userEvent.type(input, '12a3456')
    expect(input).toHaveValue('123456')
    await userEvent.click(screen.getByText('Confirm'))
    expect(c.confirm).toHaveBeenCalledWith('v-1', '123456')
    expect(onChanged).toHaveBeenCalledWith(expect.objectContaining({ whatsapp_confirmed: true }))
  })

  it('shows why a code was refused', async () => {
    const c = calls({ confirm: vi.fn(async () => { throw new Error('the code is not right') }) })
    const onChanged = vi.fn()
    render(<WhatsAppConfirm customer={customer({ whatsapp_number: '31612345678' })} calls={c} canConfirm canStop onChanged={onChanged} />)
    await userEvent.click(screen.getByText('Send a code'))
    expect(screen.getByLabelText('Number with country code')).toHaveValue('+31612345678')
    await userEvent.click(screen.getByText('Send code'))
    await userEvent.type(await screen.findByLabelText('Code sent to +31612345678'), '000000')
    await userEvent.click(screen.getByText('Confirm'))
    expect(await screen.findByRole('alert')).toHaveTextContent('the code is not right')
    expect(onChanged).not.toHaveBeenCalled()
  })

  it('stops WhatsApp for a confirmed number', async () => {
    const c = calls()
    const onChanged = vi.fn()
    render(<WhatsAppConfirm customer={customer({ whatsapp_number: '31612345678', whatsapp_confirmed: true })} calls={c} canConfirm canStop onChanged={onChanged} />)
    expect(screen.queryByText('Confirm by WhatsApp link')).toBeNull()
    await userEvent.click(screen.getByText('Stop WhatsApp'))
    expect(onChanged).toHaveBeenCalledWith(expect.objectContaining({ tracking_channel: 'email' }))
  })

  it('offers nothing a user may not do', () => {
    const { container } = render(<WhatsAppConfirm customer={customer()} calls={calls()} canConfirm={false} canStop onChanged={() => {}} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('confirm calls only the routes its rules allow', async () => {
    const writes = recordWrites((_, path) => path.endsWith('/whatsapp-links') ? link
      : path.endsWith('/whatsapp-verifications') ? { id: 'v-1', phone: '31612345678', expires_at: link.expires_at }
        : customer({ whatsapp_confirmed: true }))
    const real: WhatsAppCalls = {
      link: () => createPhoneLink('t', 'c1'), sendCode: p => sendPhoneCode('t', 'c1', p),
      confirm: (v, code) => confirmPhone('t', 'c1', v, code), stop: () => stopWhatsApp('t', 'c1'),
    }
    render(<WhatsAppConfirm customer={customer()} calls={real} canConfirm canStop onChanged={() => {}} />)
    await userEvent.click(screen.getByText('Confirm by WhatsApp link'))
    await screen.findByText(link.url)
    await userEvent.click(screen.getByText('Send a code'))
    await userEvent.type(screen.getByLabelText('Number with country code'), '+31612345678')
    await userEvent.click(screen.getByText('Send code'))
    await userEvent.type(await screen.findByLabelText('Code sent to +31612345678'), '123456')
    await userEvent.click(screen.getByText('Confirm'))
    expectWritesCoveredBy('customers.whatsappConfirm', writes)
  })

  it('stop calls only the routes its rules allow', async () => {
    const writes = recordWrites(() => customer())
    const real = { ...calls(), stop: () => stopWhatsApp('t', 'c1') }
    render(<WhatsAppConfirm customer={customer({ whatsapp_confirmed: true })} calls={real} canConfirm canStop onChanged={() => {}} />)
    await userEvent.click(screen.getByText('Stop WhatsApp'))
    expectWritesCoveredBy('customers.whatsappStop', writes)
  })
})
