import { describe, expect, it } from 'vitest'
import { sourceEntity, sourcePath } from '../posting'

describe('sourcePath', () => {
  it('opens the order of a sales order problem', () => {
    expect(sourcePath('sales_order', 'o 1')).toBe('/sales-orders/o%201')
  })

  it('opens the asset of an asset, its depreciation and its disposal', () => {
    expect(sourcePath('fixed_asset', 'a 1')).toBe('/assets/a%201')
    expect(sourcePath('asset_disposal', 'a-1')).toBe('/assets/a-1')
    expect(sourcePath('asset_depreciation', 'dep-1', 'a-1')).toBe('/assets/a-1')
    expect(sourcePath('asset_depreciation', 'dep-1')).toBeNull()
  })

  it('names the record a document is, for its card', () => {
    expect(sourceEntity('fixed_asset', 'a-1')).toEqual({ type: 'fixed-asset', id: 'a-1' })
    expect(sourceEntity('asset_depreciation', 'dep-1', 'a-1')).toEqual({ type: 'fixed-asset', id: 'a-1' })
    expect(sourceEntity('sales_invoice', 'i-1')).toEqual({ type: 'invoice', id: 'i-1' })
    expect(sourceEntity('incoming_payment', 'pay-1', 'd-1')).toEqual({ type: 'incoming', id: 'd-1' })
    expect(sourceEntity('stock_day', '2026-01-01')).toBeNull()
  })

  it('opens a bank transaction on its account, and names it for its card', () => {
    expect(sourcePath('bank_transaction', 'tx 1', 'acc 1')).toBe('/bank/acc%201?tx=tx%201')
    expect(sourcePath('bank_transaction', 'tx-1')).toBe('/bank/transactions/tx-1')
    expect(sourceEntity('bank_transaction', 'tx-1', 'acc-1')).toEqual({ type: 'bank-transaction', id: 'tx-1' })
  })
})
