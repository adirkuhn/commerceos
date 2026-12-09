import { test, expect, api, mintToken } from './fixtures'

// Acting on several quotes from the list at once, and the Send, Download
// and More menus on a quote. Only drafts this test makes are touched
// (named "… (e2e)"); whatever would make one final (and take a real quote
// number) is answered by a stand-in.
type Quote = { id: string; number: number | null }
type VatCode = { id: string; kind: string; active: boolean }

test.describe('quote bulk actions and menus', () => {
  test.describe.configure({ mode: 'serial' })
  const made: string[] = []

  test.beforeEach(async ({ page, request }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const token = mintToken()
    const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).find(c => c.kind === 'sales' && c.active)
    for (const name of ['Bulk quote A (e2e)', 'Bulk quote B (e2e)']) {
      const q = await api<Quote>(request, token, '/quotes', { method: 'POST', body: {
        reference_text: name, prices_include_tax: true, discount_basis_points: 0, currency_code: 'EUR',
        lines: [{ description: 'Installation', vat_code_id: vat!.id, quantity: 1, unit_price_minor_units: 6050 }],
      } })
      made.push(q.id)
    }
  })

  test.afterEach(async ({ request }) => {
    const token = mintToken()
    for (const id of made.splice(0)) {
      const q = await api<Quote>(request, token, `/quotes/${id}`, { method: 'GET' }).catch(() => null)
      if (q && q.number === null) await api(request, token, `/quotes/${id}`, { method: 'DELETE' })
    }
  })

  test('select drafts, download their PDFs in one zip, then delete them', async ({ page, request }) => {
    await page.goto('/quotes?q=Bulk quote')
    const rows = page.getByRole('row').filter({ hasText: /Bulk quote [AB] \(e2e\)/ })
    await expect(rows).toHaveCount(2)
    for (const row of await rows.all()) await row.getByRole('checkbox').check()

    const bar = page.getByRole('region', { name: 'Selected quotes' })
    await expect(bar).toContainText('2 selected')
    await page.screenshot({ path: 'e2e-screenshots/quote-bulk-bar.png' })

    const download = page.waitForEvent('download')
    await bar.getByRole('button', { name: 'Download PDFs' }).click()
    expect((await download).suggestedFilename()).toMatch(/^quotes-\d{4}-\d{2}-\d{2}\.zip$/)

    await bar.getByRole('button', { name: 'Delete drafts' }).click()
    await page.getByRole('alertdialog', { name: 'Delete 2 drafts?' }).getByRole('button', { name: 'Delete drafts' }).click()
    const summary = page.getByRole('dialog', { name: '2 drafts deleted' })
    await expect(summary).toBeVisible()
    await summary.getByRole('button', { name: 'Close' }).click()
    await expect(rows).toHaveCount(0)

    const token = mintToken()
    for (const id of made) {
      const gone = await api<Quote>(request, token, `/quotes/${id}`, { method: 'GET' }).catch(() => null)
      expect(gone).toBeNull()
    }
  })

  test('send by email says drafts are made final first and lists what was left out', async ({ page }) => {
    let body: unknown = null
    await page.route('**/quotes/bulk/send', async route => {
      body = route.request().postDataJSON()
      const ids = (body as { ids: string[] }).ids
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [
        { id: ids[0], ok: true }, { id: ids[1], ok: false, error_code: 'BULK_NO_EMAIL' },
      ] }) })
    })
    await page.goto('/quotes?q=Bulk quote')
    await page.getByRole('checkbox', { name: 'Select all quotes on this page' }).check()

    await page.getByRole('region', { name: 'Selected quotes' }).getByRole('button', { name: 'Send by email' }).click()
    const confirm = page.getByRole('alertdialog', { name: 'Send 2 quotes by email?' })
    await expect(confirm).toContainText('2 drafts will be made final first.')
    await confirm.getByRole('button', { name: 'Send 2 quotes' }).click()

    const summary = page.getByRole('dialog', { name: '1 quote sent' })
    await expect(summary).toContainText('No email address to send it to.')
    expect(body).toEqual({ ids: expect.arrayContaining(made), finalise_drafts: true, idempotency_key: expect.any(String) })
  })

  test('a draft quote has Send, Download and More; sending makes it final first and opens the form', async ({ page, request }) => {
    const id = made[0]
    const final = { ...(await api<Record<string, unknown>>(request, mintToken(), `/quotes/${id}`, { method: 'GET' })), number: 9999, reference: 'Q-9999' }
    let sent: unknown = null
    await page.route(`**/quotes/${id}/finalise`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: final }) }))
    await page.route(`**/quotes/${id}/email`, route => route.fulfill({ status: 200, contentType: 'application/json',
      body: JSON.stringify({ data: { to: ['jan@example.com'], subject: 'Quote Q-9999 from Example Shop B.V.', body: 'Dear Jan,', language: 'en' } }) }))
    await page.route(`**/quotes/${id}/send`, async route => {
      sent = route.request().postDataJSON()
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: {
        id: 's-1', method: 'email', scheduled_for: null, sent_at: new Date().toISOString(), cancelled_at: null, waiting: false, created_at: new Date().toISOString(),
      } }) })
    })

    await page.goto(`/quotes/${id}`)
    await expect(page.getByRole('article', { name: 'Quote' })).toBeVisible()
    await page.getByRole('button', { name: 'Download' }).click()
    await expect(page.getByRole('menuitem', { name: /PDF \(draft\)/ })).toBeEnabled()
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: 'More' }).click()
    await expect(page.getByRole('menuitem', { name: 'Delete draft' })).toBeVisible()
    await expect(page.getByRole('menuitem', { name: 'Make a sales order…' })).toBeVisible()
    await page.keyboard.press('Escape')

    await page.getByRole('button', { name: 'Send' }).click()
    await page.getByRole('menuitem', { name: /Send by email/ }).click()
    await page.getByRole('alertdialog', { name: 'Make the quote final and send it?' }).getByRole('button', { name: 'Make final and continue' }).click()

    const form = page.getByRole('dialog', { name: 'Send quote Q-9999' })
    await expect(form.getByLabel('Subject')).toHaveValue('Quote Q-9999 from Example Shop B.V.')
    await form.getByRole('button', { name: 'Add an address' }).click()
    await form.getByRole('textbox', { name: 'Email address 2' }).fill('piet@example.com')
    await page.screenshot({ path: 'e2e-screenshots/quote-send-form.png' })
    await form.getByRole('button', { name: 'Send now' }).click()

    await expect(page.getByRole('status').filter({ hasText: 'Sent' })).toBeVisible()
    expect(sent).toMatchObject({ method: 'email', recipients: ['jan@example.com', 'piet@example.com'], subject: 'Quote Q-9999 from Example Shop B.V.' })
  })

  test('deletes a draft from its More menu', async ({ page, request }) => {
    const id = made[1]
    await page.goto(`/quotes/${id}`)
    await expect(page.getByRole('article', { name: 'Quote' })).toBeVisible()
    await page.getByRole('button', { name: 'More' }).click()
    await page.getByRole('menuitem', { name: 'Delete draft' }).click()
    await page.getByRole('alertdialog', { name: 'Delete this draft?' }).getByRole('button', { name: 'Delete draft' }).click()
    await expect(page).toHaveURL(/\/quotes$/)
    const gone = await api<Quote>(request, mintToken(), `/quotes/${id}`, { method: 'GET' }).catch(() => null)
    expect(gone).toBeNull()
  })
})
