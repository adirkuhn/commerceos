import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// A draft this old was left by an earlier run, not made by a spec running now.
const LEFTOVER_AFTER_MS = 30 * 60_000

// Sales invoices (Invoices module). Drafts are made and deleted for real;
// issuing is answered by a stand-in, as an issued invoice can never be
// deleted and would take a real number in the shop's series.
const API_ORIGIN = new URL(API_BASE_URL).origin

type Inv = { id: string; status: string; number: string; lines: unknown[]; totals: { gross_minor: number }; sales_order_id: string | null }

test.describe('sales invoices', () => {
  test.describe.configure({ mode: 'serial' })
  const made: string[] = []

  test.beforeEach(async ({ page, request }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const token = mintToken()
    // Drafts a failed earlier run left behind. Only old ones: other specs
    // running at the same time make "(e2e)" drafts of their own.
    type Listed = Inv & { bill_to: { name: string }; created_at: string }
    const leftover = (i: Listed) => i.bill_to.name.endsWith('(e2e)') && Date.parse(i.created_at) < Date.now() - LEFTOVER_AFTER_MS
    const leftovers = await api<Listed[]>(request, token, '/invoices?status=draft&q=(e2e)', { method: 'GET' })
    for (const inv of leftovers.filter(leftover)) {
      await api(request, token, `/invoices/${inv.id}`, { method: 'DELETE' })
    }
    const externals = await api<Listed[]>(request, token, '/invoices?external=true&q=(e2e)', { method: 'GET' })
    for (const inv of externals.filter(leftover)) {
      await api(request, token, `/invoices/${inv.id}/external`, { method: 'DELETE' })
    }
  })

  test.afterEach(async ({ request }) => {
    const token = mintToken()
    for (const id of made.splice(0)) {
      const inv = await api<Inv>(request, token, `/invoices/${id}`, { method: 'GET' }).catch(() => null)
      if (inv?.status === 'draft') await api(request, token, `/invoices/${id}`, { method: 'DELETE' })
      else if ((inv as { external?: boolean } | null)?.external) await api(request, token, `/invoices/${id}/external`, { method: 'DELETE' })
    }
  })

  test('a draft for someone without a customer, typed line by line', async ({ page, request }) => {
    await page.goto('/invoices')
    await page.getByRole('button', { name: 'New invoice' }).click()
    await page.getByLabel('Name', { exact: true }).fill('Jan Voorbeeld (e2e)')
    await page.getByLabel('Description 1').fill('Coffee beans')
    await page.getByLabel('Quantity 1').fill('1,5')
    await page.getByLabel('Unit price 1').fill('10')
    await page.getByRole('combobox', { name: 'VAT 1' }).click()
    await page.getByRole('listbox', { name: 'VAT 1' }).getByRole('option', { name: '21% VAT', exact: true }).first().click()
    const totals = page.locator('dl').filter({ hasText: 'Total' })
    await expect(totals).toContainText('18.15')

    // Saved as a draft by itself while typing.
    await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
    await expect(page).toHaveURL(/\/invoices\/[0-9a-f-]{36}$/)
    const id = page.url().split('/').pop()!
    made.push(id)
    await page.screenshot({ path: 'e2e-screenshots/invoice-draft.png', fullPage: true })

    const saved = await api<Inv>(request, mintToken(), `/invoices/${id}`, { method: 'GET' })
    expect(saved.status).toBe('draft')
    expect(saved.totals.gross_minor).toBe(1815)

    await page.goto('/invoices?show=draft')
    await expect(page.getByRole('row').filter({ hasText: 'Jan Voorbeeld (e2e)' })).toContainText('Draft')
    await page.screenshot({ path: 'e2e-screenshots/invoice-list.png' })
  })

  test('a new invoice shows its payment text with the reference it would be issued with, before anything is saved', async ({ page }) => {
    await page.goto('/invoices/new')
    const sheet = page.getByRole('article', { name: 'Invoice' })
    const text = sheet.getByTestId('payment-text')
    await expect(text).toBeVisible()
    await expect(text).toContainText(/RF\d\d [0-9A-Z ]+/)
    await expect(sheet.getByText('The number and payment reference are final when the invoice is issued.')).toBeVisible()
    await expect(sheet.getByRole('link', { name: /Edit in workflow/ })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/invoice-new-payment-text.png', fullPage: true })
    await expect(page).toHaveURL(/\/invoices\/new$/)
  })

  test('the payment text is changed in place on a new invoice, for its workflow', async ({ page, request }) => {
    const token = mintToken()
    type Flow = { id: string; is_default: boolean; payment_texts: Record<string, string> }
    const flows = await api<Flow[]>(request, token, '/invoice-workflows', { method: 'GET' })
    const flow = flows.find(w => w.is_default)!
    try {
      await page.goto('/invoices/new')
      const sheet = page.getByRole('article', { name: 'Invoice' })
      await sheet.getByRole('button', { name: 'Change the payment text' }).click()
      const area = sheet.getByRole('textbox', { name: /^Payment text in / })
      await expect(area).toHaveValue(/\{payment_reference\}/)
      await area.fill('Kindly pay {amount} by {due_date} quoting {payment_reference} (e2e).')
      await sheet.getByRole('button', { name: 'Save' }).click()

      const text = sheet.getByTestId('payment-text')
      await expect(text).toContainText(/Kindly pay .+ by \d\d-\d\d-\d{4} quoting RF\d\d [0-9A-Z ]+ \(e2e\)\./)
      await expect(sheet.getByRole('textbox', { name: /^Payment text in / })).toHaveCount(0)
      await page.screenshot({ path: 'e2e-screenshots/invoice-payment-text-inline.png', fullPage: true })
      await expect(page).toHaveURL(/\/invoices\/new$/)
    } finally {
      for (const lang of ['en', 'nl', 'pt-BR']) {
        await api(request, token, `/invoice-workflows/${flow.id}/payment-texts/${lang}`, { method: 'PUT', body: { text: flow.payment_texts[lang] ?? '' } })
      }
    }
  })

  test('a new invoice is a sheet that fits a phone', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/invoices/new')
    const sheet = page.getByRole('article', { name: 'Invoice' })
    await expect(sheet.getByText('Set when issued')).toBeVisible()
    await sheet.getByLabel('Description 1').fill('Coffee beans')
    await sheet.getByLabel('Unit price 1').fill('10')
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    await page.screenshot({ path: 'e2e-screenshots/invoice-sheet-phone.png', fullPage: true })
    // The typing saved a draft: clean it up.
    await expect(page).toHaveURL(/\/invoices\/[0-9a-f-]{36}$/)
    made.push(page.url().split('/').pop()!)
  })

  test('issuing asks first, then shows the invoice fixed', async ({ page, request }) => {
    const draft = await api<Inv>(request, mintToken(), '/invoices', { method: 'POST', body: { bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' } } })
    made.push(draft.id)
    await page.route(url => url.origin === API_ORIGIN && url.pathname.endsWith(`/invoices/${draft.id}/issue`), async route => {
      const issued = { ...draft, status: 'issued', number: '2099-0001', issue_date: '2099-01-01', due_date: '2099-01-15', overdue: false }
      await route.fulfill({ status: 200, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data: issued }) })
    })

    await page.goto(`/invoices/${draft.id}`)
    await page.getByLabel('Description 1').fill('Coffee beans')
    await page.getByLabel('Unit price 1').fill('12,50')
    await page.getByRole('combobox', { name: 'VAT 1' }).click()
    await page.getByRole('listbox', { name: 'VAT 1' }).getByRole('option', { name: '9% VAT', exact: true }).first().click()
    await page.getByRole('button', { name: 'Issue invoice' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Issue invoice' }).click()

    await expect(page.getByRole('heading', { level: 1, name: /Invoice 2099-0001/ })).toBeVisible()
    await expect(page.getByTestId('save-status')).toHaveCount(0)
  })

  test('payments and a credit note on an issued invoice', async ({ page, request }) => {
    // The shop's API refuses payments on a draft: only issued invoices take them.
    const draft = await api<Inv>(request, mintToken(), '/invoices', { method: 'POST', body: { bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' } } })
    made.push(draft.id)
    const refused = await request.post(`${API_BASE_URL}/invoices/${draft.id}/payments`, {
      headers: { Authorization: `Bearer ${mintToken()}` }, data: { paid_on: '2026-01-01', amount_minor: 100 },
    })
    expect(refused.status()).toBe(409)
    expect(await refused.text()).toContain('INVOICE_NOT_ISSUED')

    // The rest is answered by a stand-in: an issued invoice is permanent.
    const line = { id: 'l1', description: 'Coffee beans', quantity_milli: 2000, unit_price_minor: 1250, vat_code_id: null, vat_rate_basis_points: 2100, product_id: null, sku_id: null, amount_minor: 2500 }
    const issued = {
      ...draft, id: 'e2e-issued', status: 'issued', number: '2099-0001', issue_date: '2099-01-01', due_date: '2099-01-15', overdue: false,
      lines: [line], totals: { net_minor: 2500, vat_minor: 525, gross_minor: 3025, by_rate: [{ rate_basis_points: 2100, net_minor: 2500, vat_minor: 525 }] },
      payments: [], credit_notes: [], credits_invoice_id: null, credits_invoice_number: '',
      settlement: { credited_minor: 0, paid_minor: 0, balance_minor: 3025, state: 'open' },
    }
    const paid = {
      ...issued,
      payments: [{ id: 'pay-1', paid_on: '2099-01-05', amount_minor: 1000, note: 'first part', created_at: '2099-01-05T10:00:00Z' }],
      settlement: { credited_minor: 0, paid_minor: 1000, balance_minor: 2025, state: 'open' },
    }
    const note = {
      ...issued, id: 'e2e-credit', status: 'draft', number: '', issue_date: null, due_date: null, payment_term_days: 0, settlement: null,
      credits_invoice_id: 'e2e-issued', credits_invoice_number: '2099-0001',
      lines: [{ ...line, quantity_milli: -2000, amount_minor: -2500 }],
      totals: { net_minor: -2500, vat_minor: -525, gross_minor: -3025, by_rate: [{ rate_basis_points: 2100, net_minor: -2500, vat_minor: -525 }] },
    }
    let paymentSent: unknown = null
    const reply = (data: unknown, status = 200) => ({ status, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data }) })
    await page.route(url => url.origin === API_ORIGIN && /\/invoices\/e2e-/.test(url.pathname), async route => {
      const req = route.request()
      if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
      const path = new URL(req.url()).pathname
      if (path.endsWith('/e2e-issued') && req.method() === 'GET') return route.fulfill(reply(issued))
      if (path.endsWith('/e2e-issued/payments')) { paymentSent = req.postDataJSON(); return route.fulfill(reply(paid, 201)) }
      if (path.endsWith('/e2e-issued/credit-note')) return route.fulfill(reply(note, 201))
      if (path.endsWith('/e2e-credit') && req.method() === 'GET') return route.fulfill(reply(note))
      return route.continue()
    })

    await page.goto('/invoices/e2e-issued')
    const payments = page.getByRole('region', { name: 'Payments' })
    await expect(payments).toContainText('Still to pay')
    await expect(payments).toContainText('30.25')
    await payments.getByRole('button', { name: 'Record payment' }).click()
    await expect(page.getByLabel('Amount', { exact: true })).toHaveValue('30.25')
    await page.getByLabel('Amount', { exact: true }).fill('10')
    await page.getByLabel('Note', { exact: true }).fill('first part')
    await page.screenshot({ path: 'e2e-screenshots/invoice-payment-form.png', fullPage: true })
    await page.getByRole('button', { name: 'Save payment' }).click()

    await expect(payments).toContainText('first part')
    await expect(payments).toContainText('20.25')
    expect(paymentSent).toMatchObject({ amount_minor: 1000, note: 'first part' })
    await page.screenshot({ path: 'e2e-screenshots/invoice-part-paid.png', fullPage: true })

    await page.getByRole('button', { name: 'More' }).click()
    await page.getByRole('menuitem', { name: 'Credit invoice' }).click()
    await expect(page).toHaveURL(/\/invoices\/e2e-credit$/)
    await expect(page.getByRole('heading', { name: 'Draft credit note' })).toBeVisible()
    await expect(page.getByText('Credits invoice 2099-0001')).toBeVisible()
    await expect(page.getByLabel('Quantity 1')).toHaveValue('-2')
    await expect(page.getByRole('button', { name: 'Issue credit note' })).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/invoice-credit-note-draft.png', fullPage: true })
  })

  test('a draft has Send, Download and More; sending it issues it first, then the send form opens', async ({ page, request }) => {
    const draft = await api<Inv>(request, mintToken(), '/invoices', { method: 'POST', body: { bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: 'billing@example.com', vat_number: '' } } })
    made.push(draft.id)
    // Issuing and what the issued page reads are answered by a stand-in:
    // an issued invoice is permanent, and nothing is emailed.
    let issuedNow = false
    const issued = { ...draft, status: 'issued', number: '2099-0004', issue_date: '2099-01-01', due_date: '2099-01-15', overdue: false }
    const reply = (data: unknown, status = 200) => ({ status, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data }) })
    await page.route(url => url.origin === API_ORIGIN && url.pathname.includes(`/invoices/${draft.id}`), async route => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      // Until it is issued the draft is the shop's real one.
      if (!issuedNow && !path.endsWith('/issue')) return route.fallback()
      if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
      if (path.endsWith('/issue')) { issuedNow = true; return route.fulfill(reply(issued)) }
      if (path.endsWith(`/invoices/${draft.id}`) && req.method() === 'GET') return route.fulfill(reply(issued))
      if (path.endsWith('/email')) {
        return route.fulfill(reply({ to: ['billing@example.com'], subject: 'Invoice {invoice_number}', body: 'Hello {customer}', language: 'en',
          values: { invoice_number: '2099-0004', customer: 'Jan Voorbeeld (e2e)' }, workflow_id: '', workflow_name: 'Standard' }))
      }
      if (path.endsWith('/sends')) return route.fulfill(reply([]))
      if (path.endsWith('/reminders')) return route.fulfill(reply([]))
      return route.continue()
    })

    await page.goto(`/invoices/${draft.id}`)
    await page.getByRole('button', { name: 'Download' }).click()
    await expect(page.getByRole('menuitem', { name: /PDF \(draft\)/ })).toBeEnabled()
    await expect(page.getByRole('menuitem', { name: /UBL file/ })).toBeDisabled()
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: 'More' }).click()
    await expect(page.getByRole('menuitem', { name: /Delete draft/ })).toBeVisible()
    await page.keyboard.press('Escape')

    await page.getByRole('button', { name: 'Send', exact: true }).click()
    await page.getByRole('menuitem', { name: /Send by email/ }).click()
    const ask = page.getByRole('alertdialog')
    await expect(ask).toContainText('issued first')
    await ask.getByRole('button', { name: 'Issue and continue' }).click()

    const form = page.getByRole('dialog', { name: /Send invoice 2099-0004/ })
    await expect(form).toBeVisible()
    await expect(form.getByLabel('Email address 1')).toHaveValue('billing@example.com')
    await expect(page).not.toHaveURL(/send=/)
  })

  test('sending: marked as sent, an email planned and cancelled, and the UBL file', async ({ page, request }) => {
    // The shop's API sends only issued invoices; a draft is refused and nothing is emailed.
    const draft = await api<Inv>(request, mintToken(), '/invoices', { method: 'POST', body: { bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' } } })
    made.push(draft.id)
    for (const [method, path] of [['POST', 'send'], ['GET', 'ubl'], ['GET', 'email']] as const) {
      const res = await request.fetch(`${API_BASE_URL}/invoices/${draft.id}/${path}`, {
        method, headers: { Authorization: `Bearer ${mintToken()}` }, ...(method === 'POST' ? { data: { method: 'manual' } } : {}),
      })
      expect(res.status(), path).toBe(409)
      expect(await res.text()).toContain('INVOICE_NOT_ISSUED')
    }

    // The rest is answered by a stand-in: an issued invoice is permanent.
    const line = { id: 'l1', description: 'Coffee beans', quantity_milli: 2000, unit_price_minor: 1250, vat_code_id: null, vat_rate_basis_points: 2100, product_id: null, sku_id: null, amount_minor: 2500 }
    const issued = {
      ...draft, id: 'e2e-send', status: 'issued', number: '2099-0003', issue_date: '2099-01-01', due_date: '2099-01-15', overdue: false,
      bill_to: { ...(draft as unknown as { bill_to: object }).bill_to, email: 'billing@example.com' },
      lines: [line], totals: { net_minor: 2500, vat_minor: 525, gross_minor: 3025, by_rate: [{ rate_basis_points: 2100, net_minor: 2500, vat_minor: 525 }] },
      payments: [], credit_notes: [], credits_invoice_id: null, credits_invoice_number: '',
      settlement: { credited_minor: 0, paid_minor: 0, balance_minor: 3025, state: 'open' },
    }
    const sends: Record<string, unknown>[] = []
    const posted: unknown[] = []
    const reply = (data: unknown, status = 200) => ({ status, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data }) })
    await page.route(url => url.origin === API_ORIGIN && /\/invoices\/e2e-send/.test(url.pathname), async route => {
      const req = route.request()
      if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
      const path = new URL(req.url()).pathname
      if (path.endsWith('/e2e-send') && req.method() === 'GET') return route.fulfill(reply(issued))
      if (path.endsWith('/email')) {
        return route.fulfill(reply({ to: ['billing@example.com'], subject: 'Invoice {invoice_number}', body: 'Hello {customer}', language: 'en',
          values: { invoice_number: '2099-0003', customer: 'Jan Voorbeeld (e2e)' }, workflow_id: '', workflow_name: 'Standard' }))
      }
      if (path.endsWith('/sends') && req.method() === 'GET') return route.fulfill(reply(sends))
      if (path.endsWith('/send')) {
        const body = req.postDataJSON()
        posted.push(body)
        const s = body.scheduled_for
          ? { id: `s-${sends.length + 1}`, method: 'email', attach_ubl: false, scheduled_for: body.scheduled_for, sent_at: null, cancelled_at: null, waiting: true, recipients: body.recipients, created_at: new Date().toISOString() }
          : { id: `s-${sends.length + 1}`, method: body.method, attach_ubl: false, scheduled_for: null, sent_at: new Date().toISOString(), cancelled_at: null, waiting: false, created_at: new Date().toISOString() }
        sends.push(s)
        return route.fulfill(reply(s, 201))
      }
      if (/\/sends\/s-\d+$/.test(path) && req.method() === 'DELETE') {
        const s = sends.find(x => path.endsWith(`/${x.id}`))!
        Object.assign(s, { waiting: false, cancelled_at: new Date().toISOString(), recipients: undefined })
        return route.fulfill(reply(s))
      }
      if (path.endsWith('/ubl')) return route.fulfill({ status: 200, contentType: 'application/xml', headers: { 'access-control-allow-origin': '*', 'access-control-expose-headers': 'Content-Disposition', 'content-disposition': `attachment; filename="Acme BV - 2099-0003.xml"; filename*=UTF-8''Acme%20BV%20-%202099-0003.xml` }, body: '<Invoice/>' })
      return route.continue()
    })

    await page.goto('/invoices/e2e-send')
    await page.getByRole('button', { name: 'Send', exact: true }).click()
    await page.getByRole('menuitem', { name: /Mark as sent/ }).click()
    const form = page.getByRole('dialog', { name: /Send invoice 2099-0003/ })
    await expect(form.getByRole('radio', { name: /Send via Peppol/ })).toBeDisabled()
    await form.getByRole('button', { name: 'Mark as sent' }).click()
    await expect(page.getByRole('status')).toHaveText('Marked as sent')
    const sending = page.getByRole('region', { name: 'Sending' })
    await expect(sending).toContainText('Marked as sent')

    await page.getByRole('button', { name: 'Send', exact: true }).click()
    await page.getByRole('menuitem', { name: /Send by email/ }).click()
    await expect(form.getByLabel('Subject')).toHaveValue('Invoice {invoice_number}')
    await expect(form.getByTestId('send-preview-subject')).toHaveText('Invoice 2099-0003')
    await form.getByRole('radio', { name: /Later, at/ }).check()
    await page.screenshot({ path: 'e2e-screenshots/invoice-send-form.png', fullPage: true })
    await form.getByRole('button', { name: 'Plan the email' }).click()
    await expect(sending).toContainText('to billing@example.com')
    expect(posted[1]).toMatchObject({ method: 'email', recipients: ['billing@example.com'], subject: 'Invoice {invoice_number}' })
    await sending.getByRole('button', { name: 'Cancel' }).click()
    await expect(sending).toContainText('Planned email cancelled')

    const download = page.waitForEvent('download')
    await page.getByRole('button', { name: 'Download' }).click()
    await page.getByRole('menuitem', { name: /UBL file/ }).click()
    // Saved under the name the API gives (#270).
    expect((await download).suggestedFilename()).toBe('Acme BV - 2099-0003.xml')
    await page.screenshot({ path: 'e2e-screenshots/invoice-sending.png', fullPage: true })
  })

  test('a payment reminder sent by hand for an overdue invoice', async ({ page, request }) => {
    // The shop's API reminds only overdue invoices; a draft is refused and nothing is emailed.
    const draft = await api<Inv>(request, mintToken(), '/invoices', { method: 'POST', body: { bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' } } })
    made.push(draft.id)
    const refused = await request.post(`${API_BASE_URL}/invoices/${draft.id}/reminders`, { headers: { Authorization: `Bearer ${mintToken()}` } })
    expect(refused.status()).toBe(409)
    expect(await refused.text()).toContain('INVOICE_NOT_OVERDUE')

    // Sending is answered by a stand-in: no email goes to anyone.
    const line = { id: 'l1', description: 'Coffee beans', quantity_milli: 2000, unit_price_minor: 1250, vat_code_id: null, vat_rate_basis_points: 2100, product_id: null, sku_id: null, amount_minor: 2500 }
    const late = {
      ...draft, id: 'e2e-late', status: 'issued', number: '2099-0002', issue_date: '2020-01-01', due_date: '2020-01-15', overdue: true, reminders_sent: 1,
      lines: [line], totals: { net_minor: 2500, vat_minor: 525, gross_minor: 3025, by_rate: [{ rate_basis_points: 2100, net_minor: 2500, vat_minor: 525 }] },
      payments: [], credit_notes: [], credits_invoice_id: null, credits_invoice_number: '',
      settlement: { credited_minor: 0, paid_minor: 0, balance_minor: 3025, state: 'overdue' },
    }
    let sent = 0
    const reply = (data: unknown, status = 200) => ({ status, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data }) })
    await page.route(url => url.origin === API_ORIGIN && /\/invoices\/e2e-late/.test(url.pathname), async route => {
      const req = route.request()
      if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
      const path = new URL(req.url()).pathname
      if (path.endsWith('/e2e-late') && req.method() === 'GET') return route.fulfill(reply(late))
      if (path.endsWith('/e2e-late/reminders') && req.method() === 'GET') return route.fulfill(reply([{ id: 'rem-1', number: 1, sent_at: '2020-01-22T06:00:00Z', manual: false }]))
      if (path.endsWith('/e2e-late/reminders') && req.method() === 'POST') { sent++; return route.fulfill(reply({ id: 'rem-2', number: 2, sent_at: new Date().toISOString(), manual: true }, 201)) }
      return route.continue()
    })

    await page.goto('/invoices/e2e-late')
    const reminders = page.getByRole('region', { name: 'Payment reminders' })
    await expect(reminders).toContainText('Reminder 1 sent on')
    await reminders.getByRole('button', { name: 'Send reminder' }).click()
    await expect(reminders).toContainText('Reminder 2 sent on')
    await expect(reminders).toContainText('(by hand)')
    expect(sent).toBe(1)
    await page.screenshot({ path: 'e2e-screenshots/invoice-reminders.png', fullPage: true })
  })

  test('Edit takes an issued invoice nobody has seen back to a draft that keeps its number', async ({ page, request }) => {
    // The shop's API reopens only issued invoices; a draft is refused.
    const draft = await api<Inv>(request, mintToken(), '/invoices', { method: 'POST', body: { bill_to: { name: 'Jan Voorbeeld (e2e)', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: '', vat_number: '' } } })
    made.push(draft.id)
    const refused = await request.post(`${API_BASE_URL}/invoices/${draft.id}/reopen`, { headers: { Authorization: `Bearer ${mintToken()}` } })
    expect(refused.status()).toBe(409)
    expect(await refused.text()).toContain('INVOICE_NOT_ISSUED')

    // The rest is answered by a stand-in: an issued invoice is permanent.
    const line = { id: 'l1', description: 'Coffee beans', quantity_milli: 2000, unit_price_minor: 1250, vat_code_id: null, vat_rate_basis_points: 2100, product_id: null, sku_id: null, amount_minor: 2500 }
    const issued = {
      ...draft, id: 'e2e-reopen', status: 'issued', number: '2099-0003', issue_date: '2099-01-01', due_date: '2099-01-15', overdue: false,
      lines: [line], totals: { net_minor: 2500, vat_minor: 525, gross_minor: 3025, by_rate: [{ rate_basis_points: 2100, net_minor: 2500, vat_minor: 525 }] },
      payments: [], credit_notes: [], credits_invoice_id: null, credits_invoice_number: '',
      settlement: { credited_minor: 0, paid_minor: 0, balance_minor: 3025, state: 'open' },
    }
    const sent = { ...issued, id: 'e2e-reopen-sent', number: '2099-0004', sent_at: '2099-01-01T10:00:00Z' }
    const reopened = { ...issued, status: 'draft', due_date: null, settlement: null }
    let reopens = 0
    const reply = (data: unknown, status = 200) => ({ status, contentType: 'application/json', headers: { 'access-control-allow-origin': '*' }, body: JSON.stringify({ data }) })
    await page.route(url => url.origin === API_ORIGIN && /\/invoices\/e2e-reopen/.test(url.pathname), async route => {
      const req = route.request()
      if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: { 'access-control-allow-origin': '*', 'access-control-allow-headers': '*', 'access-control-allow-methods': '*' } })
      const path = new URL(req.url()).pathname
      if (path.endsWith('/e2e-reopen') && req.method() === 'GET') return route.fulfill(reply(reopens > 0 ? reopened : issued))
      if (path.endsWith('/e2e-reopen') && req.method() === 'PUT') return route.fulfill(reply(reopened))
      if (path.endsWith('/e2e-reopen/reopen') && req.method() === 'GET') return route.fulfill(reply({ allowed: true, code: null, message: null }))
      if (path.endsWith('/e2e-reopen/reopen') && req.method() === 'POST') { reopens++; return route.fulfill(reply(reopened)) }
      if (path.endsWith('/e2e-reopen-sent') && req.method() === 'GET') return route.fulfill(reply(sent))
      if (path.endsWith('/e2e-reopen-sent/reopen') && req.method() === 'GET') {
        return route.fulfill(reply({ allowed: false, code: 'INVOICE_REOPEN_SENT', message: 'sent' }))
      }
      if (/\/e2e-reopen(-sent)?\/(sends|reminders)$/.test(path)) return route.fulfill(reply([]))
      return route.continue()
    })

    await page.goto('/invoices/e2e-reopen-sent')
    const locked = page.getByRole('button', { name: 'Edit', exact: true })
    await expect(locked).toHaveAttribute('aria-disabled', 'true')
    await expect(locked).toHaveAttribute('title', /Make a credit note and a new invoice instead/)

    await page.goto('/invoices/e2e-reopen')
    const edit = page.getByRole('button', { name: 'Edit', exact: true })
    await expect(edit).toHaveAttribute('aria-disabled', 'false')
    await edit.click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toContainText('The invoice goes back to draft. Its number 2099-0003 is kept')
    await page.screenshot({ path: 'e2e-screenshots/invoice-reopen-confirm.png', fullPage: true })
    await dialog.getByRole('button', { name: 'Edit invoice' }).click()

    await expect(page.getByRole('heading', { name: 'Invoice 2099-0003 (reopened)' })).toBeVisible()
    await expect(page.getByText(/It keeps its number 2099-0003/)).toBeVisible()
    await expect(page.getByLabel('Invoice date')).toHaveAttribute('readonly', '')
    await expect(page.getByRole('button', { name: 'Issue invoice' })).toBeVisible()
    expect(reopens).toBe(1)
    await page.screenshot({ path: 'e2e-screenshots/invoice-reopened.png', fullPage: true })
  })

  test('the list narrows issued invoices by how far they are paid', async ({ page }) => {
    await page.goto('/invoices')
    const responses = page.waitForResponse(r => r.url().includes('/invoices?') && r.url().includes('state=paid'))
    await page.getByRole('group', { name: 'Show' }).getByRole('button', { name: 'Paid' }).click()
    expect((await responses).status()).toBe(200)
    await expect(page).toHaveURL(/show=paid/)
  })

  test('a sales order becomes a draft invoice, once', async ({ page, request }) => {
    const token = mintToken()
    type Listed = { id: string; number: string }
    const listed = await api<Listed[] | { sales_orders: Listed[] }>(request, token, '/sales-orders?per_page=25', { method: 'GET' })
    const orders = Array.isArray(listed) ? listed : listed.sales_orders
    let order: { id: string; number: string } | undefined
    for (const o of orders) {
      const has = await api<Inv[]>(request, token, `/invoices?sales_order_id=${o.id}`, { method: 'GET' })
      if (has.length === 0) { order = o; break }
    }
    test.skip(!order, 'no sales order without an invoice in this shop')

    await page.goto(`/sales-orders/${order!.id}`)
    await page.getByRole('button', { name: 'More' }).click()
    await page.getByRole('menuitem', { name: 'Convert to invoice' }).click()
    await expect(page).toHaveURL(/\/invoices\/[0-9a-f-]{36}$/)
    const id = page.url().split('/').pop()!
    made.push(id)
    await expect(page.getByLabel('Description 1')).not.toHaveValue('')
    await expect(page.getByLabel('Customer reference')).toHaveValue(order!.number)
    await page.screenshot({ path: 'e2e-screenshots/invoice-from-order.png', fullPage: true })

    await page.goto(`/sales-orders/${order!.id}`)
    await expect(page.getByRole('link', { name: 'Draft invoice' })).toBeVisible()
    const again = await request.fetch(`${API_BASE_URL}/invoices/from-order`, {
      method: 'POST', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { sales_order_id: order!.id },
    })
    expect(again.status()).toBe(409)
  })

  test('recurring invoices sit beside the invoices', async ({ page }) => {
    await page.goto('/invoices')
    await page.getByRole('link', { name: 'Recurring' }).click()
    await expect(page).toHaveURL(/\/invoices\/recurring$/)
    await expect(page.getByRole('button', { name: 'New recurring invoice' })).toBeVisible()
    await page.getByRole('button', { name: 'New recurring invoice' }).click()
    await expect(page.getByLabel('First invoice on')).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/recurring-invoice.png', fullPage: true })
  })

  test('an invoice made elsewhere is recorded with its original, then opened', async ({ page }) => {
    const number = `E2E-EXT-${Date.now()}`
    await page.goto('/invoices')
    await page.getByRole('button', { name: 'Record external invoice' }).click()
    await expect(page).toHaveURL(/\/invoices\/external\/new$/)
    await page.getByLabel('Billed to').fill('Jan Voorbeeld (e2e)')
    await page.getByLabel('Its number').fill(number)
    await page.getByLabel('Invoice date').fill('2026-10-01')
    await page.getByLabel('Description 1').fill('Catering')
    await page.getByLabel('Unit price 1').fill('100')
    await page.getByRole('combobox', { name: 'VAT 1' }).click()
    await page.getByRole('listbox', { name: 'VAT 1' }).getByRole('option').first().click()
    await page.getByLabel('Choose a file').setInputFiles({ name: 'original.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4\n%e2e\n') })
    await page.screenshot({ path: 'e2e-screenshots/external-invoice-new.png', fullPage: true })
    await page.getByRole('button', { name: 'Save' }).click()

    await expect(page).toHaveURL(/\/invoices\/[0-9a-f-]{36}$/)
    made.push(page.url().split('/').pop()!)
    await expect(page.getByRole('heading', { level: 1, name: new RegExp(`External invoice ${number}`) })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Send', exact: true })).toHaveCount(0)
    await page.getByRole('button', { name: 'Download' }).click()
    await expect(page.getByRole('menuitem', { name: 'Open original' })).toBeVisible()
    await expect(page.getByRole('menuitem', { name: 'PDF' })).toHaveCount(0)
    await page.keyboard.press('Escape')
    await page.getByRole('button', { name: 'More' }).click()
    await expect(page.getByRole('menuitem', { name: 'Edit', exact: true })).toBeVisible()
    await expect(page.getByRole('menuitem', { name: 'Credit invoice' })).toBeVisible()
    await page.keyboard.press('Escape')
    await page.screenshot({ path: 'e2e-screenshots/external-invoice.png', fullPage: true })

    // Searched: its date is in the past, so a busy list may not show it on page one.
    await page.goto(`/invoices?show=external&q=${encodeURIComponent(number)}`)
    const row = page.getByRole('row').filter({ hasText: number })
    await expect(row).toContainText('External')
  })
})
