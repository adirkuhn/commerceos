import { test, expect, api, mintToken } from './fixtures'

// Financial > Incoming: a receipt is uploaded as a PDF, filled in on its
// page, booked and paid by hand. Every document the test made (found by
// its file name) is deleted again, and the modules it switched on are
// switched off again.
type Doc = { id: string; status: string; payments: { id: string }[] }
type VatCode = { id: string; kind: string; active: boolean }
type Mod = { id: string; enabled: boolean }

const FILE = 'e2e-incoming-receipt.pdf'
const PDF = Buffer.from('%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%EOF\n')

test.describe('incoming documents', () => {
  const switched: string[] = []

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    for (const d of await api<Doc[]>(request, token, `/incoming-documents?q=${encodeURIComponent(FILE)}`, { method: 'GET' })) {
      for (const p of d.payments) await api(request, token, `/incoming-documents/${d.id}/payments/${p.id}`, { method: 'DELETE' })
      if (d.status === 'booked') await api(request, token, `/incoming-documents/${d.id}/reopen`, { method: 'POST' })
      await api(request, token, `/incoming-documents/${d.id}`, { method: 'DELETE' })
    }
  }

  test.beforeEach(async ({ page, request }) => {
    const token = mintToken()
    const mods = await api<Mod[]>(request, token, '/settings/modules', { method: 'GET' })
    for (const id of ['invoices', 'financial']) {
      if (!mods.find(m => m.id === id)?.enabled) {
        await api(request, token, `/settings/modules/${id}`, { method: 'PUT', body: { enabled: true } })
        switched.push(id)
      }
    }
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await cleanUp(request)
  })

  test.afterEach(async ({ request }) => {
    await cleanUp(request)
    for (const id of switched.reverse()) await api(request, mintToken(), `/settings/modules/${id}`, { method: 'PUT', body: { enabled: false } })
    switched.length = 0
  })

  test('upload a receipt, fill it in, book it and record its payment', async ({ page, request, token }) => {
    const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).find(c => c.kind === 'purchase' && c.active)
    test.skip(!vat, 'tenant needs a purchase VAT code')

    await page.goto('/incoming')
    await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: 'Incoming' })).toHaveAttribute('aria-current', 'page')
    await expect(page.getByLabel('Add as')).toBeVisible()
    await page.getByLabel('Add as').selectOption('receipt')
    await page.getByTestId('incoming-file-input').setInputFiles({ name: FILE, mimeType: 'application/pdf', buffer: PDF })
    await page.getByRole('button', { name: FILE }).click()

    await expect(page.getByRole('button', { name: FILE, pressed: true })).toBeVisible()
    await page.getByLabel("Supplier's number").fill('R-1001')
    await page.getByLabel('Date', { exact: true }).fill('2026-03-01')
    await page.getByRole('button', { name: 'Add a line' }).click()
    await page.getByLabel('Description 1').fill('Coffee for the shop')
    await page.getByLabel('Price 1').fill('12.10')
    await expect(page.getByText('Saved')).toBeVisible()

    await page.getByRole('button', { name: 'Book', exact: true }).click()
    await expect(page.getByText('Booked documents are fixed. Reopen one to change it.')).toBeVisible()
    await page.getByRole('button', { name: 'Record a payment' }).click()
    await page.getByRole('button', { name: 'Record', exact: true }).click()
    await expect(page.getByTestId('incoming-state')).toHaveText('Paid')
    await expect(page.getByTestId('incoming-balance')).toContainText('0.00')

    await page.getByRole('main').getByRole('button', { name: 'Incoming', exact: true }).first().click()
    const row = page.getByRole('row').filter({ hasText: 'R-1001' })
    await expect(row.getByTestId('incoming-state')).toHaveText('Paid')
  })
})
