import { randomUUID } from 'node:crypto'
import { test, expect, makeProduct, firstWarehouse, type E2EProduct } from './fixtures'
import type { APIRequestContext } from '@playwright/test'

// The SKU stock page: pick a place, add one, take it back off. Each test
// makes its own product with a few units in stock. Screenshots of the page
// per look and appearance.
const made: E2EProduct[] = []
test.afterEach(async () => { for (const p of made.splice(0)) await p.remove() })

async function stockedSku(request: APIRequestContext, token: string) {
  const warehouse = await firstWarehouse(request, token)
  test.skip(!warehouse, 'tenant needs a warehouse')
  // Unique per test: the four screenshot tests start in the same millisecond,
  // and products of one name share a slug.
  const product = await makeProduct(request, token, `E2E Carne Seca ${randomUUID().slice(0, 8)}`, { warehouseId: warehouse!.id, quantity: 5 })
  made.push(product)
  return product
}

test('adds one unit and removes it again from the stock page', async ({ page, request, token }) => {
  const { productId, skuId } = await stockedSku(request, token)
  await page.goto(`/inventory/products/${productId}/skus/${skuId}/stock`)
  await expect(page.getByRole('heading', { name: 'Adjust stock' })).toBeVisible()

  const total = page.getByTestId('stock-total')
  await expect(total).toBeVisible()
  const before = await total.textContent()

  await page.getByRole('button', { name: 'Correction' }).click()
  await page.getByLabel('Quantity').fill('1')
  await page.getByLabel('Note (optional)').fill('e2e adjust')
  await page.getByRole('button', { name: 'Record change' }).click()
  await expect(page.getByRole('status')).toContainText('Recorded')
  await expect(page.getByText(/Correction — e2e adjust/).first()).toBeVisible()

  await page.getByRole('button', { name: 'Remove' }).click()
  await page.getByRole('button', { name: 'Correction' }).click()
  await page.getByLabel('Quantity').fill('1')
  await page.getByRole('button', { name: 'Record change' }).click()
  await expect(page.getByRole('status')).toContainText('Recorded')
  await expect(total).toHaveText(before ?? '')
})

for (const [look, appearance] of [['wallet', 'light'], ['wallet', 'dark'], ['graphite', 'light'], ['graphite', 'dark']] as const) {
  test.describe(`stock page, ${look} ${appearance}`, () => {
    test.use({ look, appearance })
    test('screenshot', async ({ page, request, token }) => {
      const { productId, skuId } = await stockedSku(request, token)
      await page.goto(`/inventory/products/${productId}/skus/${skuId}/stock`)
      await expect(page.getByRole('heading', { name: 'Adjust stock' })).toBeVisible()
      await page.getByLabel('Quantity').fill('2')
      await page.waitForTimeout(500)
      await page.screenshot({ path: `e2e-screenshots/${look}-${appearance}-adjust-stock.png`, fullPage: true })
    })
  })
}

test('the modal opens the full page', async ({ page, request, token }) => {
  const { productId, skuId } = await stockedSku(request, token)
  await page.goto(`/inventory/products/${productId}/skus/${skuId}/adjust?open=${productId}`)
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()
  await page.screenshot({ path: 'e2e-screenshots/wallet-light-adjust-modal.png' })
  await dialog.getByRole('button', { name: 'Open full page' }).click()
  await expect(page).toHaveURL(/\/stock/)
  await expect(page.getByRole('heading', { name: 'Adjust stock' })).toBeVisible()
})
