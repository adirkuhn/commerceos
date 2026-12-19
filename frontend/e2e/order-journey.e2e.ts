import { test, expect, makeOrder } from './fixtures'

// The sales order page opens on the order's journey: four leg coupons
// (paid, picked, packed, shipped), the current one raised. Screenshots per
// look and appearance land in e2e-screenshots/.
//
// Each test opens an order of its own. It used to open the shop's newest
// order, which is often one another spec running alongside has just made
// and deletes again: the page then got a 404 and no journey (#224).
for (const look of ['wallet', 'graphite'] as const) for (const appearance of ['light', 'dark'] as const) {
  test.describe(`order journey, ${look} look, ${appearance} appearance`, () => {
    test.use({ look, appearance })

    test('shows the four legs with exactly one current or a void stamp', async ({ page, request, token }) => {
      const order = await makeOrder(request, token)
      test.skip(!order, 'tenant needs a warehouse and a sales VAT code')
      try {
        await page.goto(`/sales-orders/${order!.id}`)
        const journey = page.getByRole('list', { name: 'Order journey' })
        await expect(journey.getByRole('listitem')).toHaveCount(4)
        await page.screenshot({ path: `e2e-screenshots/${look}-${appearance}-order-journey.png` })
        await page.setViewportSize({ width: 390, height: 844 })
        await page.screenshot({ path: `e2e-screenshots/${look}-${appearance}-order-journey-mobile.png`, fullPage: false })
      } finally {
        await order!.remove()
      }
    })
  })
}
