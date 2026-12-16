import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Answering quotes online: the quote section of a workflow, the send form's
// link toggle, and the public page a quote's link opens (accept with a
// drawn signature, or decline). Nothing here sends mail or takes a real
// quote number: making a quote final, sending it and answering it go to
// stand-ins; the workflow's quote settings are put back as they were.
type Quote = { id: string; number: number | null }
type VatCode = { id: string; kind: string; active: boolean }
type QuoteSettings = { signing: boolean; link_days: number; shop_signs_first: boolean; auto_order: boolean; order_warehouse_id: string | null }
type Workflow = {
  id: string; name: string; is_default: boolean; payment_term_days: number; number_format: string; payment_texts: Record<string, string>
  reminders: unknown; reminder_subjects: Record<string, string>; reminder_texts: Record<string, string>
  email_subjects: Record<string, string>; email_texts: Record<string, string>
  paid_payment_texts: Record<string, string>; paid_email_subjects: Record<string, string>; paid_email_texts: Record<string, string>
  quotes: QuoteSettings; quote_email_subjects: Record<string, string>; quote_email_texts: Record<string, string>
}

const TOKEN = 'e2eTokenAbcdefghijklmnopqrstuvwxyz012345'

const publicQuote = (over: Record<string, unknown> = {}) => ({
  number: 'Q-9999', language: 'en', quote_date: '2026-12-03', valid_until: '2027-01-02', reference: 'Catering (e2e)', shop_name: 'Example Shop B.V.',
  shop_email: 'shop@example.com', customer_name: 'Beispiel GmbH', currency: 'EUR', prices_include_tax: false,
  lines: [{ description: 'Installation', quantity_milli: 1000, unit_price_minor: 5000, vat_rate_basis_points: 2100, amount_minor: 5000 }],
  net_minor: 5000, vat_minor: 1050, gross_minor: 6050, notes: '', status: 'sent', answerable: true, answer: null, answered_at: null, signer_name: '',
  ...over,
})

test.describe('answering quotes online', () => {
  test.describe.configure({ mode: 'serial' })

  test('a wrong link is refused by the API without a login, and the page says it does not work', async ({ page, request }) => {
    const res = await request.fetch(`${API_BASE_URL}/public/quotes/${TOKEN}`)
    expect(res.status()).toBe(404)
    expect((await res.json()).error.code).toBe('QUOTE_LINK_NOT_FOUND')

    await page.goto(`/q/${TOKEN}`)
    await expect(page.getByRole('heading', { name: 'This link does not work (any more)' })).toBeVisible()
  })

  test('the customer reads the quote and accepts it with a drawn signature', async ({ page }) => {
    let accepted: Record<string, string> | null = null
    await page.route(`**/public/quotes/${TOKEN}`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: publicQuote() }) }))
    await page.route(`**/public/quotes/${TOKEN}/accept`, async route => {
      accepted = route.request().postDataJSON()
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: publicQuote({
        status: 'accepted', answerable: false, answer: 'accepted', answered_at: new Date().toISOString(), signer_name: accepted!.name,
      }) }) })
    })

    await page.goto(`/q/${TOKEN}`)
    await expect(page.getByRole('heading', { name: 'Quote Q-9999' })).toBeVisible()
    await expect(page.getByTestId('quote-total')).toContainText('60.50')
    await page.getByRole('button', { name: 'Accept the quote' }).click()
    await page.getByLabel('Your name').fill('Jan Voorbeeld')
    await page.getByLabel('Your email address').fill('jan@example.com')

    const pad = page.getByTestId('signature-pad')
    const box = (await pad.boundingBox())!
    await page.mouse.move(box.x + 20, box.y + box.height / 2)
    await page.mouse.down()
    for (let i = 1; i <= 10; i++) await page.mouse.move(box.x + 20 + i * 20, box.y + box.height / 2 + (i % 2 ? -12 : 12))
    await page.mouse.up()
    await page.screenshot({ path: 'e2e-screenshots/quote-online-accept.png' })
    await page.getByRole('button', { name: 'Sign and accept' }).click()

    await expect(page.getByRole('status')).toContainText('Accepted by Jan Voorbeeld')
    expect(accepted).toMatchObject({ name: 'Jan Voorbeeld', email: 'jan@example.com' })
    expect(accepted!.signature).toMatch(/^data:image\/png;base64,/)
  })

  test('the customer declines with a reason, in the quote’s language', async ({ page }) => {
    let reason: unknown = null
    await page.route(`**/public/quotes/${TOKEN}`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: publicQuote({ language: 'nl' }) }) }))
    await page.route(`**/public/quotes/${TOKEN}/reject`, async route => {
      reason = route.request().postDataJSON()
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: publicQuote({
        language: 'nl', status: 'rejected', answerable: false, answer: 'rejected', answered_at: new Date().toISOString(),
      }) }) })
    })

    await page.goto(`/q/${TOKEN}`)
    await expect(page.getByRole('heading', { name: 'Offerte Q-9999' })).toBeVisible()
    await page.getByRole('button', { name: 'Afwijzen' }).click()
    await page.getByLabel('Waarom niet? (optioneel)').fill('Te duur')
    await page.getByRole('button', { name: 'Offerte afwijzen' }).click()

    await expect(page.getByRole('status')).toContainText('Afgewezen op')
    expect(reason).toEqual({ reason: 'Te duur' })
  })

  test.describe('the shop', () => {
    let original: Workflow | null = null
    const made: string[] = []

    test.beforeEach(async ({ page, request }) => {
      await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
      const token = mintToken()
      original = (await api<Workflow[]>(request, token, '/invoice-workflows', { method: 'GET' })).find(w => w.is_default) ?? null
      const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).find(c => c.kind === 'sales' && c.active)
      const q = await api<Quote>(request, token, '/quotes', { method: 'POST', body: {
        reference_text: 'Online quote (e2e)', prices_include_tax: true, discount_basis_points: 0, currency_code: 'EUR',
        lines: [{ description: 'Installation', vat_code_id: vat!.id, quantity: 1, unit_price_minor_units: 6050 }],
      } })
      made.push(q.id)
    })

    test.afterEach(async ({ request }) => {
      const token = mintToken()
      if (original) {
        const w = original
        await api(request, token, `/invoice-workflows/${w.id}`, { method: 'PUT', body: {
          name: w.name, payment_term_days: w.payment_term_days, number_format: w.number_format, payment_texts: w.payment_texts,
          reminders: w.reminders, reminder_subjects: w.reminder_subjects, reminder_texts: w.reminder_texts,
          email_subjects: w.email_subjects, email_texts: w.email_texts,
          paid_payment_texts: w.paid_payment_texts, paid_email_subjects: w.paid_email_subjects, paid_email_texts: w.paid_email_texts,
          quotes: w.quotes, quote_email_subjects: w.quote_email_subjects, quote_email_texts: w.quote_email_texts,
        } })
      }
      for (const id of made.splice(0)) {
        const q = await api<Quote>(request, token, `/quotes/${id}`, { method: 'GET' }).catch(() => null)
        if (q && q.number === null) await api(request, token, `/quotes/${id}`, { method: 'DELETE' })
      }
    })

    test('switches on online answering in the default workflow', async ({ page, request }) => {
      test.skip(!original, 'the shop has no stored workflow yet')
      await page.goto(`/settings/workflows/${original!.id}`)
      const quotes = page.getByRole('region', { name: 'Quotes' })
      await quotes.getByRole('checkbox', { name: 'Customers can accept or decline quotes online' }).check()
      await quotes.getByLabel('Link valid (days)').fill('21')
      await quotes.getByRole('checkbox', { name: 'The shop can sign a quote before sending it' }).check()
      await page.screenshot({ path: 'e2e-screenshots/workflow-quotes.png' })
      await page.getByRole('button', { name: 'Save', exact: true }).click()
      await expect(page.getByRole('heading', { name: 'Workflows' })).toBeVisible()

      const saved = await api<Workflow>(request, mintToken(), `/invoice-workflows/${original!.id}`, { method: 'GET' })
      expect(saved.quotes).toMatchObject({ signing: true, link_days: 21, shop_signs_first: true, auto_order: false })
    })

    test('sends a quote with a link to answer online', async ({ page, request }) => {
      const id = made[0]
      const final = { ...(await api<Record<string, unknown>>(request, mintToken(), `/quotes/${id}`, { method: 'GET' })), number: 9999, reference: 'Q-9999', status: 'final' }
      const answering = { status: 'final', signing: true, shop_signs_first: false, link_expires_at: null, answer: null, answered_at: null,
        shop_signer: null, customer_signer: null, reject_reason: '' }
      let sent: Record<string, unknown> | null = null
      await page.route(`**/quotes/${id}/finalise`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: final }) }))
      await page.route(`**/quotes/${id}/answering`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: answering }) }))
      await page.route(`**/quotes/${id}/email**`, route => {
        const online = new URL(route.request().url()).searchParams.get('online') === 'true'
        return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: {
          to: ['jan@example.com'], subject: online ? 'Quote Q-9999 to answer online' : 'Quote Q-9999', body: 'Hello', language: 'en',
        } }) })
      })
      await page.route(`**/quotes/${id}/send`, async route => {
        sent = route.request().postDataJSON()
        await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: {
          id: 's-1', method: 'email', scheduled_for: null, sent_at: new Date().toISOString(), cancelled_at: null, waiting: false, online: true, created_at: new Date().toISOString(),
        } }) })
      })

      await page.goto(`/quotes/${id}`)
      await expect(page.getByRole('article', { name: 'Quote' })).toBeVisible()
      await page.getByRole('button', { name: 'Send' }).click()
      await page.getByRole('menuitem', { name: /Send by email/ }).click()
      await page.getByRole('alertdialog', { name: 'Make the quote final and send it?' }).getByRole('button', { name: 'Make final and continue' }).click()

      const form = page.getByRole('dialog', { name: 'Send quote Q-9999' })
      await expect(form.getByRole('checkbox', { name: /accept or decline online/ })).toBeChecked()
      await expect(form.getByLabel('Subject')).toHaveValue('Quote Q-9999 to answer online')
      await page.screenshot({ path: 'e2e-screenshots/quote-send-online.png' })
      await form.getByRole('button', { name: 'Send now' }).click()

      await expect(page.getByRole('status').filter({ hasText: 'Sent' })).toBeVisible()
      expect(sent).toMatchObject({ method: 'email', online: true, recipients: ['jan@example.com'], subject: 'Quote Q-9999 to answer online' })
    })
  })
})
