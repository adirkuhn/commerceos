import { test, expect, api, mintToken } from './fixtures'

// Financial > Incoming: a receipt is uploaded as a PDF, filled in on its
// page, booked and paid by hand. Every document the test made (found by
// its file name) is deleted again, and the modules it switched on are
// switched off again. The tests run in parallel, so each uploads a file
// named after itself and cleans up only its own: with one shared name,
// one test's cleanup deleted the other's receipt and payment, and
// clicking the name could open the other's booked receipt.
type Doc = { id: string; status: string; payments: { id: string }[]; lines: { unit_price: string; unit_price_minor: number; amount_minor: number }[]
  totals: { gross_minor: number; vat_minor: number; net_minor: number } }
type VatCode = { id: string; kind: string; active: boolean; rate_basis_points: number }
type Mod = { id: string; enabled: boolean }

// fileOf is the file name a test uploads, its own.
const fileOf = (testId: string) => `e2e-incoming-${testId}.pdf`
const PDF = Buffer.from('%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%EOF\n')

test.describe('incoming documents', () => {
  const switched: string[] = []
  let FILE = ''

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    for (const d of await api<Doc[]>(request, token, `/incoming-documents?q=${encodeURIComponent(FILE)}`, { method: 'GET' })) {
      for (const p of d.payments) await api(request, token, `/incoming-documents/${d.id}/payments/${p.id}`, { method: 'DELETE' })
      if (d.status === 'booked') await api(request, token, `/incoming-documents/${d.id}/reopen`, { method: 'POST' })
      await api(request, token, `/incoming-documents/${d.id}`, { method: 'DELETE' })
    }
  }

  test.beforeEach(async ({ page, request }, testInfo) => {
    FILE = fileOf(testInfo.testId)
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
    await expect(page.getByText('Booked documents are fixed. Unbook one to change it.')).toBeVisible()
    await page.getByRole('button', { name: 'Record a payment' }).click()
    await page.getByRole('button', { name: 'Record', exact: true }).click()
    await expect(page.getByTestId('incoming-state')).toHaveText('Paid')
    await expect(page.getByTestId('incoming-balance')).toContainText('0.00')

    await page.getByRole('main').getByRole('button', { name: 'Incoming', exact: true }).first().click()
    const row = page.getByRole('row').filter({ hasText: 'R-1001' })
    await expect(row.getByTestId('incoming-state')).toHaveText('Paid')
  })

  // #293: fuel is priced per litre to 3 decimals. 40.25 l at 1.879 incl.
  // 21% VAT is 75.63 (VAT 13.13, net 62.50), on the page as it is typed and
  // after saving and reloading.
  test('a unit price with 3 decimals adds up as the receipt does', async ({ page, request, token }) => {
    const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' }))
      .find(c => c.kind === 'purchase' && c.active && c.rate_basis_points === 2100)
    test.skip(!vat, 'tenant needs an active 21% purchase VAT code')

    await page.goto('/incoming')
    await page.getByLabel('Add as').selectOption('receipt')
    await page.getByTestId('incoming-file-input').setInputFiles({ name: FILE, mimeType: 'application/pdf', buffer: PDF })
    await page.getByRole('button', { name: FILE }).click()
    await expect(page.getByRole('button', { name: FILE, pressed: true })).toBeVisible()
    await expect(page).toHaveURL(/\/incoming\/[0-9a-f-]{36}/)
    const id = /\/incoming\/([0-9a-f-]{36})/.exec(page.url())![1]

    // A draft receipt with one line at the 21% code, prices incl. VAT.
    await api(request, token, `/incoming-documents/${id}`, { method: 'PUT', body: {
      kind: 'receipt', supplier_id: null, reference: 'R-FUEL-1', corrects_reference: null, document_date: '2026-03-01', due_date: null,
      currency: 'EUR', prices_include_tax: true, notes: null,
      lines: [{ description: 'Diesel', quantity_milli: 1000, unit_price_minor: 100, vat_code_id: vat!.id, ledger_account_id: null }],
    } })
    await page.reload()

    await page.getByRole('button', { name: 'Change lines' }).click()
    await page.getByLabel('Qty 1').fill('40.25')
    await page.getByLabel('Price 1').fill('1,879')
    await expect(page.getByLabel('Price 1')).not.toHaveAttribute('aria-invalid', 'true')
    await expect(page.getByTestId('incoming-gross')).toContainText('75.63')
    await expect(page.getByTestId('incoming-vat-2100')).toContainText('13.13')
    await expect(page.getByTestId('incoming-net')).toContainText('62.50')
    await expect(page.getByText('Saved')).toBeVisible()

    const saved = await api<Doc>(request, token, `/incoming-documents/${id}`, { method: 'GET' })
    expect(saved.lines[0]).toMatchObject({ unit_price: '1.879', unit_price_minor: 188, amount_minor: 7563 })
    expect(saved.totals).toMatchObject({ gross_minor: 7563, vat_minor: 1313, net_minor: 6250 })

    await page.reload()
    await expect(page.getByTestId('incoming-gross')).toContainText('75.63')
    await page.getByRole('button', { name: 'Change lines' }).click()
    await expect(page.getByLabel('Price 1')).toHaveValue('1.879')

    // More than 4 decimals is refused on the page.
    await page.getByLabel('Price 1').fill('1.87999')
    await expect(page.getByLabel('Price 1')).toHaveAttribute('aria-invalid', 'true')
  })
})
