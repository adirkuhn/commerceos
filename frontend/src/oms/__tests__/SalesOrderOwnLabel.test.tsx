// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { shippingConnectionsOf } from '../../test/shippingConnections'
import type { LabelRouting } from '../../shipping/setup/useShippingSuggestion'
import type { Shipment } from '../../shipping/types'

// The order page's label button: own delivery is a provider there too.
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
const order = {
  id: 'so-1', number: '29371', status: 'processing', source: 'woo', currency_code: 'EUR', shipping_method: 'flat_rate',
  shipping: { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', postcode: '1012 AB', city: 'Amsterdam', country: 'NL' },
}
const detail = { sales_order: order, line_items: [], payments: [] }
vi.mock('../hooks/useSalesOrderDetail', () => ({ useSalesOrderDetail: () => ({ detail, loading: false, error: null }) }))
vi.mock('../hooks/useSalesOrderActivities', () => {
  const quiet = { activities: [], refresh: vi.fn() }
  return { useSalesOrderActivities: () => quiet }
})
vi.mock('../hooks/useSalesOrderLineChanges', () => ({ useSalesOrderLineChanges: () => ({ changes: [], error: null }) }))
vi.mock('../OrderSheet', () => ({ OrderSheet: () => null }))
vi.mock('../OrderDocumentMenus', () => ({ OrderDocumentMenus: () => null, OrderSends: () => null }))
vi.mock('../../invoices/OrderInvoiceButton', () => ({ OrderInvoiceButton: () => null, useOrderInvoice: () => ({ invoice: null }) }))
vi.mock('../MarkPaidButton', () => ({ MarkPaidButton: () => null }))
vi.mock('../OrderPaymentCard', () => ({ OrderPaymentCard: () => null }))
vi.mock('../SalesOrderPaymentsCard', () => ({ SalesOrderPaymentsCard: () => null }))
vi.mock('../../messagecenter/sent/SentMessagesCard', () => ({ SentMessagesCard: () => null }))
vi.mock('../OrderLayoutCard', () => ({ OrderLayoutCard: () => null }))
vi.mock('../FulfilmentLegs', () => ({ FulfilmentLegs: () => null }))
vi.mock('../../shipping/api', () => ({
  listShippingConnections: vi.fn(), getShippingSettings: vi.fn(), listShipmentsForOrder: vi.fn(),
  createShipment: vi.fn(), exportMyParcelOrder: vi.fn(), createOwnDeliveryLabel: vi.fn(), getDeliveryPriceEstimate: vi.fn(), lookupAddress: vi.fn(),
}))
vi.mock('../../shipping/openLabel', () => ({ loadShipmentLabelIntoTab: vi.fn(), openShipmentLabel: vi.fn() }))
let routing: LabelRouting
vi.mock('../../shipping/setup/useShippingSuggestion', () => ({ useShippingSuggestion: () => routing }))

import * as shippingApi from '../../shipping/api'
import { SalesOrderDetailPage } from '../SalesOrderDetailPage'

beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(window, 'open').mockReturnValue(null)
  vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([{ id: 'mp', provider: 'myparcel' }]))
  vi.mocked(shippingApi.getShippingSettings).mockRejectedValue(new Error('none saved'))
  vi.mocked(shippingApi.getDeliveryPriceEstimate).mockResolvedValue([])
  vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([])
  vi.mocked(shippingApi.createOwnDeliveryLabel).mockResolvedValue({ id: 'own-sh' } as Shipment)
  vi.mocked(shippingApi.lookupAddress).mockResolvedValue({ street: 'Damrak', city: 'Amsterdam' })
})

const confirmedAddress = expect.objectContaining({ person: 'Jane Doe', street: 'Damrak', number: '1', postal_code: '1012 AB', city: 'Amsterdam', cc: 'NL' })

function expectNothingSentToACarrier() {
  expect(shippingApi.exportMyParcelOrder).not.toHaveBeenCalled()
  expect(shippingApi.createShipment).not.toHaveBeenCalled()
}

describe('SalesOrderDetailPage own label', () => {
  it('an order mapped to own delivery confirms the address, then prints the own label with it', async () => {
    routing = { state: 'mapped', suggestion: { mapped: true, provider_id: 'internal', carrier: 'own' }, disabledProviders: new Set() }
    renderAt(<SalesOrderDetailPage salesOrderId="so-1" onClose={vi.fn()} />, '/')

    await userEvent.click(await screen.findByRole('button', { name: 'Create label' }))
    expect(await screen.findByLabelText('Street')).toHaveValue('Damrak')
    expect(shippingApi.createOwnDeliveryLabel).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Print label' }))

    await waitFor(() => expect(shippingApi.createOwnDeliveryLabel).toHaveBeenCalledWith('t', 'so-1', { recipient: confirmedAddress, packages: 1 }))
    expect(shippingApi.lookupAddress).toHaveBeenCalledWith('t', '1012 AB', '1')
    expectNothingSentToACarrier()
  })

  it('any other order can be switched to own delivery, and is not exported to MyParcel', async () => {
    routing = { state: 'unmapped', suggestion: { mapped: false }, disabledProviders: new Set() }
    renderAt(<SalesOrderDetailPage salesOrderId="so-1" onClose={vi.fn()} />, '/')

    await userEvent.click(await screen.findByRole('button', { name: 'Create label' }))
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Shipping provider' }), 'Own delivery')
    await userEvent.click(screen.getByRole('button', { name: 'Print label' }))

    await waitFor(() => expect(shippingApi.createOwnDeliveryLabel).toHaveBeenCalledWith('t', 'so-1', { recipient: confirmedAddress, packages: 1 }))
    expectNothingSentToACarrier()
  })
})
