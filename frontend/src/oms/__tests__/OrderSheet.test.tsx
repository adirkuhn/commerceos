// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import type { SalesOrder, SalesOrderLineItem } from '../types'

vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', trading_name: '', address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' }, chamber_of_commerce: '12345678', vat_number: 'NL123456782B01', iban: 'NL91ABNA0417164300', email: '', phone: '', website: '' })) }))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(async () => []) }))
import * as bookkeeping from '../../bookkeeping/api'
import { CodedApiError } from '../../api/codedApiError'
import { OrderSheet } from '../OrderSheet'

const billing = { first_name: 'Jan', last_name: 'Voorbeeld', company: 'Beispiel GmbH', address_1: 'Marktplatz 2', city: 'Berlin', postcode: '10115', country: 'DE', email: 'jan@example.com' }

function order(over: Partial<SalesOrder> = {}): SalesOrder {
  return {
    id: 'so-1', tenant_id: 't', source: 'manual', external_order_id: '', number: 'CO-1017', order_key: '', status: 'processing',
    billing, shipping: billing, customer_note: 'Ring the bell', customer_reference: 'PO-7', currency_code: 'EUR',
    discount_total_minor_units: 100, shipping_total_minor_units: 495, fee_label: 'Pallet', fee_total_minor_units: 1500,
    tax_total_minor_units: 525, total_minor_units: 4245, payment_status: 'paid',
    occurred_at: '2026-11-27T10:00:00Z', created_at: '2026-11-27T10:00:00Z',
    ...over,
  }
}

const coffee: SalesOrderLineItem = {
  id: 'li-1', sku_id: 'sku-1', name: 'Coffee beans', sku_code: 'COF-1', barcode: '', quantity: 2, price_minor_units: 1250,
  subtotal_minor_units: 2500, subtotal_tax_minor_units: 525, total_minor_units: 2500, total_tax_minor_units: 525,
  total_excl_tax_minor_units: 2500, total_incl_tax_minor_units: 3025,
}

function show(o: SalesOrder) {
  return render(<MemoryRouter><OrderSheet token="t" order={o} lines={[coffee]} changesByLine={new Map()} /></MemoryRouter>)
}

describe('OrderSheet', () => {
  it('draws the order as its confirmation: title, facts, lines, totals and notes', () => {
    show(order())

    const sheet = screen.getByRole('article', { name: 'Order confirmation' })
    expect(within(sheet).getByRole('heading', { name: 'Order confirmation CO-1017' })).toBeInTheDocument()
    // The facts come first; the totals' labels follow.
    expect(within(sheet).getAllByRole('term').map(el => el.textContent).slice(0, 4)).toEqual(['Order date', 'Your reference', 'Channel', 'Payment'])
    expect(within(sheet).getByText('PO-7')).toBeInTheDocument()
    expect(within(sheet).getByText('Paid')).toBeInTheDocument()

    const row = within(sheet).getByRole('row', { name: /Coffee beans/ })
    const cells = within(row).getAllByRole('cell')
    expect(cells[1]).toHaveTextContent(/^2$/)
    expect(cells[2]).toHaveTextContent(/12[.,]50/)
    expect(cells[3]).toHaveTextContent('21%')
    expect(cells[4]).toHaveTextContent(/25[.,]00/)

    const totals = within(sheet).getByTestId('order-total').closest('dl')!
    for (const label of ['Discount', 'Shipping', 'Pallet', 'VAT']) expect(within(totals).getByText(label)).toBeInTheDocument()
    expect(within(sheet).getByTestId('order-total').closest('[data-band]')).not.toBeNull()
    expect(within(sheet).getByTestId('order-total')).toHaveTextContent(/42[.,]45/)
    expect(within(sheet).getByText('Ring the bell')).toBeInTheDocument()
  })

  it('totals an order entered with prices including VAT as a total with VAT and the VAT in it', () => {
    const inclusive = { ...coffee, total_includes_tax: true, total_minor_units: 3025 }
    render(<MemoryRouter><OrderSheet token="t" order={order()} lines={[inclusive]} changesByLine={new Map()} /></MemoryRouter>)

    const sheet = screen.getByRole('article', { name: 'Order confirmation' })
    expect(within(sheet).getByRole('columnheader', { name: 'Amount incl. VAT' })).toBeInTheDocument()
    const cells = within(within(sheet).getByRole('row', { name: /Coffee beans/ })).getAllByRole('cell')
    expect(cells[2]).toHaveTextContent(/15[.,]13/)
    expect(cells[4]).toHaveTextContent(/30[.,]25/)

    const band = within(sheet).getByTestId('order-total').closest('[data-band]') as HTMLElement
    expect(band).toHaveTextContent('Total incl. VAT')
    const totals = band.closest('dl')!
    expect(within(totals).queryByText('VAT')).not.toBeInTheDocument()
    expect(within(totals).getByText('Of which VAT')).toBeInTheDocument()
    expect(within(totals).getByTestId('order-vat')).toHaveTextContent(/5[.,]25/)
    // The VAT in the total comes after it, not before it.
    const labels = within(totals).getAllByRole('term').map(el => el.textContent)
    expect(labels.indexOf('Of which VAT')).toBeGreaterThan(labels.indexOf('Total incl. VAT'))
  })

  it('bills to the billing address and ships elsewhere only when it differs', () => {
    const { unmount } = show(order())
    const sheet = screen.getByRole('article', { name: 'Order confirmation' })
    expect(within(sheet).getByRole('region', { name: 'Bill to' })).toHaveTextContent('Beispiel GmbH')
    expect(within(sheet).queryByRole('region', { name: 'Ship to' })).not.toBeInTheDocument()
    unmount()

    show(order({ shipping: { ...billing, address_1: 'Bahnhofstraße 9' } }))
    expect(screen.getByRole('region', { name: 'Ship to' })).toHaveTextContent('Bahnhofstraße 9')
  })

  it('says when the VAT rates could not be read, and shows the rate from the amounts meanwhile', async () => {
    vi.mocked(bookkeeping.listVatCodes).mockRejectedValueOnce(new CodedApiError('INTERNAL', 'boom'))
    show(order())

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'The VAT codes could not be read; line rates are worked out from the amounts. Something went wrong on our side. Please try again.')
    const row = screen.getByRole('row', { name: /Coffee beans/ })
    expect(within(row).getAllByRole('cell')[3]).toHaveTextContent('21%')
  })
})
