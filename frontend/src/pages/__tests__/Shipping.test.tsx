// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { acceptConfirm } from '../../test/confirm'
import Shipping from '../Shipping'
import type { Carrier, MethodMapping, ShippingProvider } from '../../shipping/setup/types'

let role = 'customer_owner'
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'tok', user: { role }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
vi.mock('../../shipping/setup/api')
vi.mock('../../oms/api', () => ({ listUsedShippingMethods: vi.fn() }))

import * as api from '../../shipping/setup/api'
import * as omsApi from '../../oms/api'

const carriers: Carrier[] = [
  { key: 'postnl', name: 'PostNL', built_in: true },
  { key: 'dpd', name: 'DPD', built_in: true },
  { key: 'own', name: 'Own delivery', built_in: true },
  { key: 'c-1', name: 'Snel Koeriers', built_in: false },
]
const providers: ShippingProvider[] = [
  { id: 'mp', kind: 'myparcel', store_url: '', enabled: true, carriers: ['postnl', 'dpd'] },
  { id: 'pn', kind: 'postnl', store_url: '', enabled: false, carriers: ['postnl'] },
  { id: 'internal', kind: 'internal', store_url: '', enabled: true, carriers: ['own'] },
]
const flatRate: MethodMapping = {
  id: 'm-1', shipping_method: 'flat_rate', carrier: 'postnl', providers: ['pn', 'mp'], created_at: '', updated_at: '',
}

beforeEach(() => {
  vi.resetAllMocks()
  role = 'customer_owner'
  vi.mocked(api.listCarriers).mockResolvedValue(carriers)
  vi.mocked(api.listShippingProviders).mockResolvedValue(providers)
  vi.mocked(api.listMethodMappings).mockResolvedValue([flatRate])
  vi.mocked(omsApi.listUsedShippingMethods).mockResolvedValue([
    { method: 'flat_rate', title: 'PostNL', orders: 40, last_used_at: '2026-12-06T10:00:00Z' },
    { method: 'cb_frozen_delivery', title: 'Entrega de congelados', orders: 12, last_used_at: '2026-12-05T10:00:00Z' },
  ])
})

describe('Shipping page', () => {
  it('lists the mappings with their providers in order, and the methods still to map', async () => {
    renderAt(<Shipping />, '/shipping')

    const row = await screen.findByTestId('mapping-row')
    expect(row).toHaveTextContent('PostNL')
    expect(row).toHaveTextContent('flat_rate')
    expect(within(row).getByText(/off/)).toBeInTheDocument()
    expect(screen.getByLabelText('1 shipping method has no mapping yet')).toHaveTextContent('Entrega de congelados')
  })

  it('groups the mappings by the provider packing uses first', async () => {
    vi.mocked(api.listMethodMappings).mockResolvedValue([
      flatRate,
      { ...flatRate, id: 'm-2', shipping_method: 'cb_frozen_delivery', carrier: 'own', providers: ['internal'] },
      { ...flatRate, id: 'm-3', shipping_method: 'mailbox', providers: ['pn'] },
    ])
    renderAt(<Shipping />, '/shipping')

    const myparcel = await screen.findByRole('region', { name: 'MyParcel' })
    expect(within(myparcel).getAllByTestId('mapping-row')).toHaveLength(1)
    expect(myparcel).toHaveTextContent('flat_rate')
    expect(myparcel).toHaveTextContent('instead of PostNL (off)')
    expect(myparcel).not.toHaveTextContent('otherwise')
    expect(screen.getByRole('region', { name: 'Own delivery' })).toHaveTextContent('Entrega de congelados')
    expect(screen.queryByRole('region', { name: 'PostNL' })).not.toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Every provider is off' })).toHaveTextContent('mailbox')
  })

  it('adds a mapping to a provider, with only what it ships to pick from', async () => {
    vi.mocked(api.createMethodMapping).mockResolvedValue({ ...flatRate, id: 'm-2' })
    renderAt(<Shipping />, '/shipping')

    await userEvent.click(await screen.findByRole('button', { name: 'Add a shipping method to MyParcel' }))
    const dialog = await screen.findByRole('dialog')
    const carrier = within(dialog).getByLabelText('Carrier')
    expect(within(carrier).getAllByRole('option').map(o => o.textContent)).toEqual(['Pick a carrier', 'PostNL', 'DPD'])
    await userEvent.selectOptions(carrier, 'postnl')
    expect(within(dialog).getAllByTestId('mapping-provider').map(li => li.textContent)).toEqual(['1MyParcel'])
  })

  it('maps an unmapped method to a carrier of its own through own delivery', async () => {
    vi.mocked(api.createMethodMapping).mockResolvedValue({ ...flatRate, id: 'm-2' })
    renderAt(<Shipping />, '/shipping')

    await userEvent.click(await screen.findByRole('button', { name: 'Map' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.selectOptions(within(dialog).getByLabelText('Carrier'), 'c-1')
    expect(within(dialog).getAllByTestId('mapping-provider').map(li => li.textContent)).toEqual(['1Own delivery'])
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.createMethodMapping).toHaveBeenCalledWith('tok', {
      shipping_method: 'cb_frozen_delivery', carrier: 'c-1', providers: ['internal'],
    }))
    expect(api.listMethodMappings).toHaveBeenCalledTimes(2)
  })

  it("reorders a mapping's providers", async () => {
    vi.mocked(api.updateMethodMapping).mockResolvedValue(flatRate)
    renderAt(<Shipping />, '/shipping')

    await userEvent.click(await screen.findByRole('button', { name: 'Edit the mapping for PostNL' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Move MyParcel up' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.updateMethodMapping).toHaveBeenCalledWith('tok', 'm-1', {
      shipping_method: 'flat_rate', carrier: 'postnl', providers: ['mp', 'pn'],
    }))
  })

  it('keeps only the providers that ship a newly picked carrier', async () => {
    renderAt(<Shipping />, '/shipping')

    await userEvent.click(await screen.findByRole('button', { name: 'Edit the mapping for PostNL' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.selectOptions(within(dialog).getByLabelText('Carrier'), 'dpd')

    expect(within(dialog).getAllByTestId('mapping-provider').map(li => li.textContent)).toEqual(['1MyParcel'])
  })

  it('shows why a mapping was refused', async () => {
    const { CodedApiError } = await import('../../api/codedApiError')
    vi.mocked(api.updateMethodMapping).mockRejectedValue(CodedApiError.fromEnvelope({ code: 'MAPPING_PROVIDER_CANT_SHIP', message: 'x' }, 422))
    renderAt(<Shipping />, '/shipping')

    await userEvent.click(await screen.findByRole('button', { name: 'Edit the mapping for PostNL' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent("This provider can't ship with the chosen carrier.")
  })

  it('deletes a mapping after asking', async () => {
    vi.mocked(api.deleteMethodMapping).mockResolvedValue(undefined)
    renderAt(<Shipping />, '/shipping')

    await userEvent.click(await screen.findByRole('button', { name: 'Delete the mapping for PostNL' }))
    await acceptConfirm()

    await waitFor(() => expect(api.deleteMethodMapping).toHaveBeenCalledWith('tok', 'm-1'))
  })

  it('turns a provider on from its own tab', async () => {
    vi.mocked(api.setShippingProviderEnabled).mockResolvedValue(providers)
    renderAt(<Shipping />, '/shipping', '/shipping/providers')

    const toggle = await screen.findByRole('switch', { name: 'Use PostNL' })
    expect(toggle).toHaveAttribute('aria-checked', 'false')
    await userEvent.click(toggle)

    await waitFor(() => expect(api.setShippingProviderEnabled).toHaveBeenCalledWith('tok', 'pn', true))
    expect(screen.getAllByTestId('provider-row')[0]).toHaveTextContent('Ships: PostNL, DPD')
  })

  it("adds, renames and deletes a carrier of the shop's own", async () => {
    vi.mocked(api.createCarrier).mockResolvedValue({ key: 'c-2', name: 'Fietskoerier', built_in: false })
    vi.mocked(api.renameCarrier).mockResolvedValue({ key: 'c-1', name: 'Snel BV', built_in: false })
    vi.mocked(api.deleteCarrier).mockResolvedValue(undefined)
    renderAt(<Shipping />, '/shipping', '/shipping/carriers')

    const own = await screen.findByRole('region', { name: 'Your carriers' })
    await userEvent.type(within(own).getByPlaceholderText('Carrier name'), 'Fietskoerier')
    await userEvent.click(within(own).getByRole('button', { name: /Add carrier/ }))
    await waitFor(() => expect(api.createCarrier).toHaveBeenCalledWith('tok', 'Fietskoerier'))

    await userEvent.click(within(own).getByRole('button', { name: 'Rename Snel Koeriers' }))
    const input = within(screen.getByTestId('own-carrier')).getByLabelText('Carrier name')
    await userEvent.clear(input)
    await userEvent.type(input, 'Snel BV{Enter}')
    await waitFor(() => expect(api.renameCarrier).toHaveBeenCalledWith('tok', 'c-1', 'Snel BV'))

    await userEvent.click(within(own).getByRole('button', { name: 'Delete Snel Koeriers' }))
    await acceptConfirm()
    await waitFor(() => expect(api.deleteCarrier).toHaveBeenCalledWith('tok', 'c-1'))
  })

  it('is read-only for a user who is not an owner or admin', async () => {
    role = 'customer_user'
    renderAt(<Shipping />, '/shipping')

    await screen.findByTestId('mapping-row')
    expect(screen.queryByRole('button', { name: /Add a shipping method/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Map' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Edit the mapping/ })).not.toBeInTheDocument()
  })

  it('opens the mapping dialog for the method packing linked to', async () => {
    renderAt(<Shipping />, '/shipping', '/shipping?map=cb_frozen_delivery')

    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('cb_frozen_delivery')
  })
})
