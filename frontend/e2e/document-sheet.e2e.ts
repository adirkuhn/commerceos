import { test, expect } from './fixtures'

// The new quote and new sales order are edited on a sheet -- the document
// as the customer gets it -- with what is not printed in a rail beside it
// (under it on a phone). Nothing is saved here.
for (const size of [{ name: 'desktop', width: 1400, height: 900 }, { name: 'phone', width: 390, height: 844 }]) {
  test(`new quote and new sales order on a sheet (${size.name})`, async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await page.setViewportSize({ width: size.width, height: size.height })

    await page.goto('/quotes/new')
    const quote = page.getByRole('article', { name: 'Quote' })
    await expect(quote.getByText('Quote for')).toBeVisible()
    await expect(quote.getByRole('textbox', { name: 'Reference' })).toBeVisible()
    await expect(quote.getByLabel('Valid until')).toBeVisible()
    await expect(quote.getByRole('checkbox', { name: 'Prices include VAT' })).toBeVisible()
    await expect(quote.getByTestId('quote-total')).toBeVisible()
    await expect(page.getByRole('complementary').getByTestId('quote-profit')).toBeAttached()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    await page.screenshot({ path: `e2e-screenshots/quote-sheet-${size.name}.png`, fullPage: true })

    await page.goto('/sales-orders/new')
    const order = page.getByRole('article', { name: 'Sales order' })
    await expect(order.getByText('Bill to')).toBeVisible()
    await order.getByLabel('First name').fill('Jan')
    await order.getByLabel('Last name').fill('Voorbeeld')
    await expect(order.getByTestId('order-total')).toBeVisible()
    await expect(page.getByRole('complementary').getByLabel('Warehouse')).toBeAttached()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    await page.screenshot({ path: `e2e-screenshots/order-sheet-${size.name}.png`, fullPage: true })
  })
}
