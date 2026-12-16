import { test, expect, makeProduct, firstWarehouse } from './fixtures'

// Inventory with a product opened: lot numbers as label chips, quantities as
// figures, best-before dates as stamps. Screenshots per look and appearance.
for (const look of ['wallet', 'graphite'] as const) for (const appearance of ['light', 'dark'] as const) {
  test.describe(`inventory lots, ${look} look, ${appearance} appearance`, () => {
    test.use({ look, appearance })

    test('opens a product and shows its lots', async ({ page, request, token }) => {
      const warehouse = await firstWarehouse(request, token)
      test.skip(!warehouse, 'tenant needs a warehouse')
      const name = `E2E Carne Seca ${look} ${appearance} ${Date.now().toString(36)}`
      const product = await makeProduct(request, token, name, { warehouseId: warehouse!.id, quantity: 12, lot: 'L-2026-117', expiry: '2027-03-31' })
      try {
      await page.goto(`/inventory?q=${encodeURIComponent(name)}`)
      // Rows open on click; this test's product has a lot.
      const row = page.locator('tbody tr').filter({ hasText: name }).first()
      await expect(row).toBeVisible()
      await row.click()
      await page.waitForTimeout(800)
      await page.screenshot({ path: `e2e-screenshots/${look}-${appearance}-inventory-lots.png` })
      } finally {
        await product.remove()
      }
    })
  })
}
