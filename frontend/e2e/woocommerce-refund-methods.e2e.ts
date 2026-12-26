import { randomUUID } from 'node:crypto'
import { test, expect, api } from './fixtures'

// Settings > Payment methods > WooCommerce refunds: how refunds of orders
// paid with one WooCommerce payment method are paid back. The test works
// on a method of its own (a shop's real methods are left alone) and sets
// it back to by hand, every method's default, afterwards.
interface WooRefundMethod { payment_method: string; mode: string; max_order_age_days: number | null; recheck_after_hours: number; saved: boolean }

test('woocommerce refunds: set one payment method, and it stays set', async ({ page, request, token }) => {
  const method = `e2e_gateway_${randomUUID().slice(0, 8)}`
  const byHand = { payment_method: method, mode: 'by_hand', max_order_age_days: null, recheck_after_hours: 0 }
  await api(request, token, '/woocommerce-refund-methods', { method: 'PUT', body: { methods: [byHand] } })
  try {
    await page.goto('/settings/payment-methods')
    const section = page.getByRole('region', { name: 'WooCommerce refunds' })
    const mode = section.getByRole('combobox', { name: `How refunds of ${method} are paid back` })
    await expect(mode).toHaveValue('by_hand')

    await mode.selectOption('record')
    await section.getByRole('spinbutton', { name: `Max order age in days for ${method}` }).fill('30')
    await section.getByRole('spinbutton', { name: `Check again after hours for ${method}` }).fill('24')
    await section.getByRole('button', { name: `Save ${method}` }).click()
    await expect(section.getByRole('status')).toHaveText('Saved')

    await page.reload()
    await expect(page.getByRole('region', { name: 'WooCommerce refunds' }).getByRole('combobox', { name: `How refunds of ${method} are paid back` })).toHaveValue('record')
    const saved = (await api<WooRefundMethod[]>(request, token, '/woocommerce-refund-methods', { method: 'GET' })).find(m => m.payment_method === method)
    expect(saved).toMatchObject({ mode: 'record', max_order_age_days: 30, recheck_after_hours: 24, saved: true })
  } finally {
    await api(request, token, '/woocommerce-refund-methods', { method: 'PUT', body: { methods: [byHand] } }).catch(() => undefined)
  }
})
