// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { isRefundRoute, notifyRefundsChanged, onRefundsChanged, refundRouteLabel } from '../refundRoutes'

describe('refundRouteLabel', () => {
  it('names each route as staff read it, never the raw key', () => {
    expect(refundRouteLabel('woocommerce')).toBe('WooCommerce')
    expect(refundRouteLabel('stripe')).toBe('Stripe')
    expect(refundRouteLabel('revolut')).toBe('Revolut')
    expect(refundRouteLabel('')).toBe('By hand only')
    expect(refundRouteLabel('bol')).toBe('bol')
    expect(isRefundRoute('woocommerce')).toBe(true)
    expect(isRefundRoute('none')).toBe(false)
  })
})

describe('refunds changed', () => {
  it('tells listeners until they stop listening', () => {
    const fn = vi.fn()
    const off = onRefundsChanged(fn)
    notifyRefundsChanged()
    off()
    notifyRefundsChanged()
    expect(fn).toHaveBeenCalledTimes(1)
  })
})
