import { test, expect, api } from './fixtures'

interface Connection { id: string; provider: string }
interface Product { id: string }
interface Variant { id: string }

// A valid made-up EAN-13 (random first 12 digits + check digit).
function randomEAN(): string {
  const digits = Array.from({ length: 12 }, () => Math.floor(Math.random() * 10))
  const sum = digits.reduce((s, d, i) => s + d * (i % 2 === 0 ? 1 : 3), 0)
  return digits.join('') + String((10 - (sum % 10)) % 10)
}

// The Bol tab lists the product's offer links. A draft product is never
// pushed, so nothing reaches the real Bol: it shows no offer yet, with the
// EAN a push would send.
test('bol offers: a product without an offer shows it is not linked', async ({ page, request, token }) => {
  const connections = await api<Connection[]>(request, token, '/integrations/connections', { method: 'GET' })
  const bol = connections.find(c => c.provider === 'bol')
  test.skip(!bol, 'tenant needs a Bol connection')
  if (!bol) return

  const stamp = Date.now()
  const ean = randomEAN()
  const product = await api<Product>(request, token, '/pms/products', { method: 'POST', body: { name: `E2E Bol offers ${stamp}`, status: 'draft' } })
  try {
    const variant = await api<Variant>(request, token, `/pms/products/${product.id}/variants`, { method: 'POST', body: { name: 'Default' } })
    await api(request, token, `/pms/variants/${variant.id}/skus`, {
      method: 'POST', body: { sku_code: `E2E-BOLO-${stamp}`, barcode: ean, price_minor_units: 2500, currency_code: 'EUR', status: 'active' },
    })

    const links = await api<{ state: string; ean: string }[]>(request, token, `/integrations/connections/${bol.id}/bol-offers/${product.id}`, { method: 'GET' })
    expect(links).toEqual([expect.objectContaining({ state: 'not_linked', ean })])

    await page.goto(`/products/${product.id}?tab=bol`)
    const offers = page.getByRole('region', { name: 'Offers on Bol' })
    await expect(offers).toBeVisible()
    await expect(offers.getByText(/No offer yet/)).toBeVisible()
    // Linking an existing offer starts from a search for the variant's EAN
    // (not run: it would ask the real Bol).
    await offers.getByRole('button', { name: 'Link an existing offer' }).click()
    await expect(offers.getByLabel('EAN or reference')).toHaveValue(ean)
  } finally {
    await api(request, token, `/pms/products/${product.id}`, { method: 'DELETE' }).catch(() => undefined)
  }
})
