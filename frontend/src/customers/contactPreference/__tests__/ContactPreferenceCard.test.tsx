// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ContactPreferenceCard } from '../ContactPreferenceCard'
import type { ContactChange, Customer, TrackingChannel } from '../../types'
import { listContactChanges, setContactPreference } from '../../api'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'

afterEach(() => vi.unstubAllGlobals())

function customer(over: Partial<Customer> = {}): Customer {
  return { id: 'c1', first_name: 'Ana', email: 'ana@example.com', whatsapp_number: '31612345678', whatsapp_confirmed: true,
    tracking_channel: 'email', ...over } as unknown as Customer
}

const change: ContactChange = { id: 'ch-1', field: 'tracking_channel', old_value: 'email', new_value: 'both', actor: 'user-1', created_at: '2026-12-02T10:00:00Z' }

function renderCard(c: Customer, set = vi.fn(async (ch: TrackingChannel) => ({ ...c, tracking_channel: ch })), list = vi.fn(async () => [change]), canEdit = true) {
  render(<ContactPreferenceCard customer={c} canEdit={canEdit} set={set} list={list} />)
  return { set, list }
}

// #344: how a customer is told about their shipments.
describe('ContactPreferenceCard', () => {
  it('sets the choice and shows the contact history again', async () => {
    const { set, list } = renderCard(customer())
    expect(await screen.findByText(/Shipment updates: Email → Email and WhatsApp/)).toBeInTheDocument()

    await userEvent.selectOptions(screen.getByLabelText('Shipment updates'), 'whatsapp')
    expect(set).toHaveBeenCalledWith('whatsapp')
    await vi.waitFor(() => expect(list).toHaveBeenCalledTimes(2))
    expect(screen.getByLabelText('Shipment updates')).toHaveValue('whatsapp')
    expect(screen.getByText(/\+31612345678 · confirmed/)).toBeInTheDocument()
  })

  it('says WhatsApp is not used while the number is not confirmed', async () => {
    renderCard(customer({ tracking_channel: 'both', whatsapp_confirmed: false }))
    expect(await screen.findByRole('status')).toHaveTextContent('WhatsApp is not used until the number is confirmed')
    expect(screen.getByText(/not confirmed/)).toBeInTheDocument()
  })

  it('goes back and says so when saving fails', async () => {
    renderCard(customer(), vi.fn(async () => { throw new Error('boom') }))
    await userEvent.selectOptions(screen.getByLabelText('Shipment updates'), 'both')
    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
    expect(screen.getByLabelText('Shipment updates')).toHaveValue('email')
  })

  it('only shows the choice to a user who may not change it', async () => {
    renderCard(customer({ tracking_channel: 'both' }), undefined, vi.fn(async () => []), false)
    const section = screen.getByRole('region', { name: 'Contact preferences' })
    expect(within(section).queryByRole('combobox')).toBeNull()
    expect(within(section).getByText('Email and WhatsApp')).toBeInTheDocument()
    expect(await within(section).findByText('No changes yet')).toBeInTheDocument()
  })

  it('calls only the routes its action lists', async () => {
    const writes = recordWrites(method => (method === 'PUT' ? customer({ tracking_channel: 'both' }) : []))
    const c = customer()
    render(<ContactPreferenceCard customer={c} canEdit set={ch => setContactPreference('tok', c.id, ch)} list={() => listContactChanges('tok', c.id)} />)
    await userEvent.selectOptions(screen.getByLabelText('Shipment updates'), 'both')
    await vi.waitFor(() => expect(writes).toEqual(['PUT /api/v1/customers/c1/contact-preference']))
    expectWritesCoveredBy('customers.contactPreference', writes)
  })
})
