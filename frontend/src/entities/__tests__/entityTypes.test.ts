import { describe, expect, it } from 'vitest'
import { ENTITY_MODULE, OPENS_AS, entityPath } from '../entityTypes'

describe('entityPath', () => {
  it('sends a SKU to its short link, which goes on to its product', () => {
    expect(entityPath('sku', 'sku-1')).toBe('/skus/sku-1')
    expect(entityPath('sku', 'a b')).toBe('/skus/a%20b')
  })

  it('shows a SKU’s card only while the catalog is on', () => {
    expect(ENTITY_MODULE.sku).toBe('catalog')
  })
})

describe('promotion', () => {
  it('opens on the promotion’s own page, while marketing is on', () => {
    expect(entityPath('promotion', 'p 1')).toBe('/promotions/p%201')
    expect(ENTITY_MODULE.promotion).toBe('marketing')
  })
})

describe('collection', () => {
  it('opens on the collection’s own page, while the catalog is on', () => {
    expect(entityPath('collection', 'c 1')).toBe('/collections/c%201')
    expect(ENTITY_MODULE.collection).toBe('catalog')
  })
})

describe('recurring invoice', () => {
  it('opens on its own page under the invoices, while invoices are on', () => {
    expect(entityPath('recurring-invoice', 'r 1')).toBe('/invoices/recurring/r%201')
    expect(ENTITY_MODULE['recurring-invoice']).toBe('invoices')
  })
})

describe('fixed asset', () => {
  it('opens on the asset’s own page, while financial is on', () => {
    expect(entityPath('fixed-asset', 'a 1')).toBe('/assets/a%201')
    expect(ENTITY_MODULE['fixed-asset']).toBe('financial')
  })
})

describe('journal entry', () => {
  it('opens on the entry’s own page in the books, while financial is on', () => {
    expect(entityPath('journal-entry', 'e 1')).toBe('/bookkeeping/entries/e%201')
    expect(ENTITY_MODULE['journal-entry']).toBe('financial')
  })
})

describe('bank transaction', () => {
  it('opens through its short link, which goes on to its account, while financial is on', () => {
    expect(entityPath('bank-transaction', 't 1')).toBe('/bank/transactions/t%201')
    expect(ENTITY_MODULE['bank-transaction']).toBe('financial')
  })
})

describe('warehouse', () => {
  it('opens on the warehouse’s own page, while the warehouse module is on', () => {
    expect(entityPath('warehouse', 'w 1')).toBe('/warehouses/w%201')
    expect(ENTITY_MODULE.warehouse).toBe('warehouse')
  })
})

describe('lot', () => {
  it('opens through its short link, which goes on to the lot’s history, while the warehouse module is on', () => {
    expect(entityPath('lot', 'b 1')).toBe('/lots/b%201')
    expect(ENTITY_MODULE.lot).toBe('warehouse')
  })
})

describe('shipment', () => {
  it('opens through its short link, which goes on to its order, while sales are on', () => {
    expect(entityPath('shipment', 's 1')).toBe('/shipments/s%201')
    expect(OPENS_AS.shipment).toBe('order')
    expect(ENTITY_MODULE.shipment).toBe('sales')
  })
})

describe('refund', () => {
  it('opens through its short link, which goes on to its order, while sales are on', () => {
    expect(entityPath('refund', 'r 1')).toBe('/refunds/r%201')
    expect(OPENS_AS.refund).toBe('order')
    expect(ENTITY_MODULE.refund).toBe('sales')
  })
})
