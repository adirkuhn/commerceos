import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Financial > Bank > To classify: a payment typed in on an invoice made
// elsewhere (external, so the shop's own number series is not touched)
// waits for its bank transaction. It shows under Waiting payments and is
// booked elsewhere, on an equity account: it leaves the list. Everything
// the test made is deleted again; the modules it switched on are switched
// off again.
type Mod = { id: string; enabled: boolean }
type VatCode = { id: string; kind: string; active: boolean }
type Ledger = { id: string; code: string; name: string; type: string; taxonomy: string; role: string; archived: boolean }
type Invoice = { id: string; number: string; bill_to: { name: string }; payments: { id: string }[] }

const CUSTOMER = 'Anna Voorbeeld (e2e to classify)'

test.describe('to classify', () => {
  const switched: string[] = []

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    const externals = await api<Invoice[]>(request, token, `/invoices?external=true&q=${encodeURIComponent('(e2e to classify)')}`, { method: 'GET' })
    for (const inv of externals.filter(i => i.bill_to.name === CUSTOMER)) {
      await api(request, token, `/invoices/${inv.id}/external`, { method: 'DELETE' })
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

  test('a waiting payment is booked elsewhere and leaves the list', async ({ page, request }) => {
    const token = mintToken()
    const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).find(c => c.kind === 'sales' && c.active)
    expect(vat, 'the shop has a sales VAT code').toBeTruthy()
    const equity = (await api<Ledger[]>(request, token, '/ledger-accounts', { method: 'GET' }))
      .find(a => a.type === 'equity' && a.role === '' && !a.archived)
    expect(equity, 'the chart has an equity account without a role').toBeTruthy()

    const number = `E2E-TC-${String(Date.now()).slice(-6)}`
    const res = await request.post(`${API_BASE_URL}/invoices/external`, {
      headers: { Authorization: `Bearer ${token}` },
      multipart: { invoice: JSON.stringify({
        number, date: '2026-11-01', bill_to: { name: CUSTOMER }, currency: 'EUR',
        lines: [{ description: 'Catering', quantity_milli: 1000, unit_price_minor: 10000, vat_code_id: vat!.id }],
      }) },
    })
    expect(res.status(), await res.text()).toBe(201)
    const invoice = ((await res.json()) as { data: Invoice }).data
    await api(request, token, `/invoices/${invoice.id}/payments`, {
      method: 'POST', body: { paid_on: '2026-11-02', amount_minor: 5000, note: 'paid in cash to Anna' },
    })

    await page.goto('/bank')
    await page.getByRole('button', { name: 'To classify' }).click()
    await expect(page).toHaveURL(/\/bank\/to-classify$/)
    await expect(page.getByRole('heading', { name: 'To classify' })).toBeVisible()
    await expect(page.getByLabel('Suspense account')).toContainText('Suspense balance')

    await page.getByRole('tab', { name: 'Waiting payments' }).click()
    await expect(page).toHaveURL(/tab=payments/)
    await page.getByLabel('Search document, party or note').fill(number)
    await page.keyboard.press('Enter')
    const row = page.getByRole('row').filter({ hasText: number })
    await expect(row).toContainText(CUSTOMER)
    await expect(row.getByRole('link', { name: number })).toHaveAttribute('href', `/invoices/${invoice.id}`)

    await row.getByRole('button', { name: 'Book elsewhere' }).click()
    const dialog = page.getByRole('dialog', { name: 'Book elsewhere' })
    await dialog.getByLabel('Account').selectOption(equity!.id)
    await dialog.getByRole('button', { name: 'Book' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('row').filter({ hasText: number })).toHaveCount(0)

    // Refresh keeps the tab and the search.
    await page.reload()
    await expect(page.getByRole('tab', { name: 'Waiting payments' })).toHaveAttribute('aria-selected', 'true')
  })
})
