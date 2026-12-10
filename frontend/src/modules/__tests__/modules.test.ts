import { describe, expect, it } from 'vitest'
import { belongsToModule, isOnFor, moduleOfPage, pageAllowed, type ModuleState } from '../modules'

const state = (id: ModuleState['id'], enabled: boolean): ModuleState => ({ id, enabled, requires: [], needed_by: [] })

describe('moduleOfPage', () => {
  it('maps pages to their module', () => {
    expect(moduleOfPage('promotions')).toBe('marketing')
    expect(moduleOfPage('procurement')).toBe('buying')
    expect(moduleOfPage('reports-customer-rfm')).toBe('reports')
    expect(moduleOfPage('customers')).toBe('contacts')
    expect(moduleOfPage('shipping')).toBe('shipping')
    expect(moduleOfPage('deliveries')).toBe('deliveries')
    expect(moduleOfPage('couriers')).toBe('deliveries')
  })

  it('leaves always-there pages without a module', () => {
    expect(moduleOfPage('dashboard')).toBeUndefined()
    expect(moduleOfPage('settings')).toBeUndefined()
    expect(moduleOfPage('integrations')).toBeUndefined()
  })
})

describe('isOnFor', () => {
  it('uses the defaults until the list loads: all on but the assistant', () => {
    const isOn = isOnFor(null)
    expect(isOn('marketing')).toBe(true)
    expect(isOn('assistant')).toBe(false)
  })

  it('keeps invoices and financial off until a shop turns them on', () => {
    const isOn = isOnFor(null)
    expect(isOn('invoices')).toBe(false)
    expect(isOn('financial')).toBe(false)
  })

  it('keeps shipping off until a shop turns it on', () => {
    expect(isOnFor(null)('shipping')).toBe(false)
  })

  it('keeps deliveries off until a shop turns it on', () => {
    expect(isOnFor(null)('deliveries')).toBe(false)
  })

  it('follows the loaded list', () => {
    const isOn = isOnFor([state('marketing', false), state('assistant', true)])
    expect(isOn('marketing')).toBe(false)
    expect(isOn('assistant')).toBe(true)
  })
})

describe('pageAllowed', () => {
  it('blocks pages of modules that are off and keeps the rest', () => {
    const isOn = isOnFor([state('reports', false), state('sales', true)])
    expect(pageAllowed('reports-overview', isOn)).toBe(false)
    expect(pageAllowed('quotes', isOn)).toBe(true)
    expect(pageAllowed('settings', isOn)).toBe(true)
  })
})

describe('belongsToModule', () => {
  it('is true for pages of modules a shop can turn off', () => {
    expect(belongsToModule('promotions')).toBe(true)
    expect(belongsToModule('reports-overview')).toBe(true)
    expect(belongsToModule('sales-orders')).toBe(true)
    expect(belongsToModule('customers')).toBe(true)
    expect(belongsToModule('settings')).toBe(false)
  })
})
