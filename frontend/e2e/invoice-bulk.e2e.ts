import { test, expect, api, mintToken } from './fixtures'

// Acting on several invoices from the list at once. Only drafts this test
// makes are touched (named "… (e2e)"); marking as sent, which would issue
// them, is answered by a stand-in.
type Inv = { id: string; status: string; bill_to: { name: string } }

const billTo = (name: string) => ({ name, attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' })

test.describe('invoice list bulk actions', () => {
  test.describe.configure({ mode: 'serial' })
  let invoicesWasOn = false
  const made: string[] = []

  test.beforeEach(async ({ page, request }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const token = mintToken()
    const list = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    invoicesWasOn = list.find(m => m.id === 'invoices')?.enabled ?? false
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: true } })
    for (const name of ['Bulk A (e2e)', 'Bulk B (e2e)']) {
      const draft = await api<Inv>(request, token, '/invoices', { method: 'POST', body: { bill_to: billTo(name) } })
      made.push(draft.id)
    }
  })

  test.afterEach(async ({ request }) => {
    const token = mintToken()
    for (const id of made.splice(0)) {
      const inv = await api<Inv>(request, token, `/invoices/${id}`, { method: 'GET' }).catch(() => null)
      if (inv?.status === 'draft') await api(request, token, `/invoices/${id}`, { method: 'DELETE' })
    }
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: false } })
  })

  test('select drafts, download their PDFs in one zip, then delete them', async ({ page, request }) => {
    await page.goto('/invoices?show=draft&q=Bulk')
    const rows = page.getByRole('row').filter({ hasText: /Bulk [AB] \(e2e\)/ })
    await expect(rows).toHaveCount(2)
    for (const row of await rows.all()) await row.getByRole('checkbox').check()

    const bar = page.getByRole('region', { name: 'Selected invoices' })
    await expect(bar).toContainText('2 selected')
    await page.screenshot({ path: 'e2e-screenshots/invoice-bulk-bar.png' })

    const download = page.waitForEvent('download')
    await bar.getByRole('button', { name: 'Download PDFs' }).click()
    expect((await download).suggestedFilename()).toMatch(/^invoices-\d{4}-\d{2}-\d{2}\.zip$/)

    await bar.getByRole('button', { name: 'Delete drafts' }).click()
    await page.getByRole('alertdialog', { name: 'Delete 2 drafts?' }).getByRole('button', { name: 'Delete drafts' }).click()
    const summary = page.getByRole('dialog', { name: '2 drafts deleted' })
    await expect(summary).toBeVisible()
    await summary.getByRole('button', { name: 'Close' }).click()
    await expect(rows).toHaveCount(0)

    const token = mintToken()
    for (const id of made) {
      const gone = await api<Inv>(request, token, `/invoices/${id}`, { method: 'GET' }).catch(() => null)
      expect(gone).toBeNull()
    }
  })

  test('mark as sent says drafts are issued first and lists what was left out', async ({ page }) => {
    let body: unknown = null
    await page.route('**/invoices/bulk/mark-sent', async route => {
      body = route.request().postDataJSON()
      const ids = (body as { ids: string[] }).ids
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [
        { id: ids[0], ok: true }, { id: ids[1], ok: false, error_code: 'INVOICE_NO_LINES' },
      ] }) })
    })
    await page.goto('/invoices?show=draft&q=Bulk')
    await page.getByRole('checkbox', { name: 'Select all invoices on this page' }).check()

    await page.getByRole('region', { name: 'Selected invoices' }).getByRole('button', { name: 'Mark as sent' }).click()
    const confirm = page.getByRole('alertdialog', { name: 'Mark 2 invoices as sent?' })
    await expect(confirm).toContainText('2 drafts will be issued first.')
    await confirm.getByRole('button', { name: 'Mark as sent' }).click()

    const summary = page.getByRole('dialog', { name: '1 invoice marked as sent' })
    await expect(summary).toContainText('1 invoice was left out:')
    await page.screenshot({ path: 'e2e-screenshots/invoice-bulk-summary.png' })
    expect(body).toEqual({ ids: expect.arrayContaining(made), issue_drafts: true, idempotency_key: expect.any(String) })
  })
})
