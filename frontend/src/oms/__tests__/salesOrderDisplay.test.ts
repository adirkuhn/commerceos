import { describe, it, expect } from 'vitest'
import { STATUS_OPTIONS, addressesEqual, customerName, salesOrderSourceLabel, shippingAddressLine, shippingMethodLabel } from '../salesOrderDisplay'
import type { SalesOrder } from '../types'
import omsContract from '../../../../backend/api/oms/openapi.yaml?raw'

const order = (billing: SalesOrder['billing']) => ({ billing }) as SalesOrder

describe('customerName', () => {
  it('uses the billing name, then email', () => {
    expect(customerName(order({ first_name: 'Ana', last_name: 'Silva' }))).toBe('Ana Silva')
    expect(customerName(order({ email: 'a@x.com' }))).toBe('a@x.com')
  })
  it("names a company customer's order by its company when there is no person", () => {
    expect(customerName(order({ company: 'Example Shop B.V.' }))).toBe('Example Shop B.V.')
    expect(customerName(order({ company: 'Example Shop B.V.', email: 'a@x.com' }))).toBe('Example Shop B.V.')
    expect(customerName(order({ first_name: 'Jan', last_name: 'Voorbeeld', company: 'Example Shop B.V.' }))).toBe('Jan Voorbeeld')
  })
  it('renders an em dash when unknown, or the given fallback', () => {
    expect(customerName(order({}))).toBe('—')
    expect(customerName(order({}), 'Unknown customer')).toBe('Unknown customer')
  })
})

describe('shippingAddressLine', () => {
  it('joins street, postcode+city and country', () => {
    expect(shippingAddressLine({ address_1: 'Main 1', address_2: 'Apt 2', postcode: '1011', city: 'Amsterdam', country: 'NL' }))
      .toBe('Main 1, Apt 2, 1011 Amsterdam, NL')
  })
  it('skips missing parts and handles no address', () => {
    expect(shippingAddressLine({ city: 'Amsterdam' })).toBe('Amsterdam')
    expect(shippingAddressLine(undefined)).toBe('')
  })
})

describe('shippingMethodLabel', () => {
  it('uses the title the customer saw, falling back to the method id', () => {
    expect(shippingMethodLabel({ shipping_method_title: 'PostNL pakket', shipping_method: 'flat_rate' } as SalesOrder)).toBe('PostNL pakket')
    expect(shippingMethodLabel({ shipping_method: 'flat_rate' } as SalesOrder)).toBe('flat_rate')
  })
  it('is empty when the order has no shipping method (POS, bol.com)', () => {
    expect(shippingMethodLabel({} as SalesOrder)).toBe('')
  })
})

describe('addressesEqual', () => {
  it('compares every address field, treating missing as empty', () => {
    expect(addressesEqual({ city: 'A', company: '' }, { city: 'A' })).toBe(true)
    expect(addressesEqual({ city: 'A' }, { city: 'B' })).toBe(false)
  })
  it('is false when either side is missing', () => {
    expect(addressesEqual(undefined, { city: 'A' })).toBe(false)
  })
})

// The status list must match the OpenAPI contract's SalesOrderStatus enum
// exactly -- a status missing here renders unstyled and, in the detail
// page's status <select>, silently displays as the first option instead.
describe('STATUS_OPTIONS', () => {
  it('matches the SalesOrderStatus enum in the oms OpenAPI contract', () => {
    const block = omsContract.slice(omsContract.indexOf('\n    SalesOrderStatus:'))
    const enumLine = block.match(/enum: \[([^\]]+)\]/)
    expect(enumLine).not.toBeNull()
    const contract = enumLine![1].split(',').map((s: string) => s.trim())
    expect([...STATUS_OPTIONS].sort()).toEqual([...contract].sort())
  })
})

describe('salesOrderSourceLabel', () => {
  it('names each channel the way staff do, never the raw value', () => {
    expect(salesOrderSourceLabel('manual')).toBe('Manual')
    expect(salesOrderSourceLabel('internal')).toBe('Storefront')
    expect(salesOrderSourceLabel('woocommerce')).toBe('WOO')
    expect(salesOrderSourceLabel('pos')).toBe('POS')
  })
  it('shows an unknown source as sent', () => {
    expect(salesOrderSourceLabel('etsy')).toBe('etsy')
  })
})
