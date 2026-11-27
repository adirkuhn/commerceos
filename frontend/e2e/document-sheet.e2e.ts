import { test, expect, api } from './fixtures'

// The new quote and new sales order are edited on a sheet -- the document
// as the customer gets it -- with what is not printed in a rail beside it
// (under it on a phone). Both save themselves as drafts while typed; the
// test throws them away again.
for (const size of [{ name: 'desktop', width: 1400, height: 900 }, { name: 'phone', width: 390, height: 844 }]) {
  test(`new quote and new sales order on a sheet (${size.name})`, async ({ page, request, token }) => {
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
    // A free line: typed description, price and VAT.
    await quote.getByRole('button', { name: 'Add free line' }).click()
    await quote.getByLabel('Free line 1', { exact: true }).fill('Installation')
    await quote.getByLabel('Price of free line 1').fill('60.50')
    await quote.getByLabel('Price of free line 1').press('Enter')
    await expect(quote.getByTestId('quote-total')).toContainText('60.50')
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    await page.screenshot({ path: `e2e-screenshots/quote-sheet-${size.name}.png`, fullPage: true })
    await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
    await expect(page).toHaveURL(/\/quotes\/[0-9a-f-]{36}/)
    const quoteId = new URL(page.url()).pathname.split('/').pop()!
    await api(request, token, `/quotes/${quoteId}`, { method: 'DELETE' })

    await page.goto('/sales-orders/new')
    const order = page.getByRole('article', { name: 'Sales order' })
    await expect(order.getByText('Bill to')).toBeVisible()
    await order.getByLabel('First name').fill('Jan')
    await order.getByLabel('Last name').fill('Voorbeeld')
    await order.getByRole('button', { name: 'Add free line' }).click()
    await order.getByLabel('Free line 1', { exact: true }).fill('Installation')
    await order.getByLabel('Price of free line 1').fill('60.50')
    await order.getByLabel('Price of free line 1').press('Enter')
    await expect(order.getByText('Not stocked or picked')).toBeVisible()
    await expect(order.getByTestId('order-total')).toContainText('60.50')
    await expect(page.getByRole('complementary').getByLabel('Warehouse')).toBeAttached()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    await page.screenshot({ path: `e2e-screenshots/order-sheet-${size.name}.png`, fullPage: true })
    // A draft order: no number, no stock, until it is created.
    await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
    await expect(page).toHaveURL(/\/sales-orders\/drafts\/[0-9a-f-]{36}/)
    await page.getByRole('button', { name: 'Discard draft' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Discard draft' }).click()
    await expect(page.getByRole('button', { name: 'New sales order' })).toBeVisible()
  })
}
