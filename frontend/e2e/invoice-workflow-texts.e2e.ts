import { test as base, expect, api, mintToken, CONFIGURED, NOT_CONFIGURED_REASON } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// A workflow's invoice email, unpaid and paid, and an issued invoice moved
// to another workflow (#71, #72): the send form starts from the email that
// fits the invoice as it is now, a planned email still in the old
// workflow's words takes the new one's, and the invoice itself (number,
// payment text) stays as issued until a payment settles it (#191). Issuing posts to the books, so this runs
// on a throwaway test shop (e2e/test-shop.ts), purged afterwards.

const test = base.extend<object, { shopId: string }>({
  shopId: [async ({}, use) => {
    if (!CONFIGURED) {
      await use('')
      return
    }
    const id = createTestShop()
    try {
      await use(id)
    } finally {
      purgeTestShop(id)
    }
  }, { scope: 'worker' }],
  token: async ({ shopId }, use) => { await use(shopId ? mintToken('customer_owner', shopId) : '') },
})

type Mod = { id: string; enabled: boolean }
type VatCode = { id: string; kind: string; active: boolean; rate_basis_points: number }
type Workflow = { id: string; name: string; is_default: boolean; standard_email_subjects: Record<string, string> }
type Invoice = { id: string; number: string; status: string; workflow_id: string | null; totals: { gross_minor: number } }
type SentEmail = { invoice_id: string | null; subject: string; status: string }

const TRADE_UNPAID = 'Trade invoice {invoice_number}'
const TRADE_PAID = 'Trade invoice {invoice_number}, paid: thank you'

test.describe('invoice emails follow the workflow and whether the invoice is paid', () => {
  test.skip(!CONFIGURED, NOT_CONFIGURED_REASON)
  test.setTimeout(3 * 60_000)

  test('unpaid, moved to another workflow, then paid', async ({ page, request, token }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const call = <T,>(path: string, method = 'GET', body?: unknown) => api<T>(request, token, path, { method, body })

    for (const id of ['contacts', 'sales', 'invoices', 'financial']) {
      const mods = await call<Mod[]>('/settings/modules')
      if (!mods.find(m => m.id === id)?.enabled) await call(`/settings/modules/${id}`, 'PUT', { enabled: true })
    }
    await page.goto('/settings/chart')
    await page.getByRole('button', { name: 'Set up chart of accounts' }).click()
    await page.getByRole('button', { name: 'Start bookkeeping' }).click()
    await expect(page.getByTestId('chart-held')).toHaveCount(0)

    let trade!: Workflow
    let standard = ''
    await test.step('a workflow with its own email for unpaid and for paid invoices', async () => {
      trade = await call<Workflow>('/invoice-workflows', 'POST', {
        name: 'Trade (e2e)', payment_term_days: 30, payment_texts: {},
        email_subjects: { en: TRADE_UNPAID }, paid_email_subjects: { en: TRADE_PAID },
      })
      standard = trade.standard_email_subjects.en
      expect(standard, 'the standard invoice email has an English subject').toBeTruthy()
      await page.goto(`/settings/workflows/${trade.id}`)
      const email = page.getByRole('region', { name: 'Invoice email' })
      await email.getByRole('tab', { name: 'English' }).click()
      await expect(email.getByLabel('Subject')).toHaveValue(TRADE_UNPAID)
      await email.getByRole('tab', { name: 'Paid', exact: true }).click()
      await email.getByRole('tab', { name: 'English' }).click()
      await expect(email.getByLabel('Subject')).toHaveValue(TRADE_PAID)
      await page.screenshot({ path: 'e2e-screenshots/workflow-paid-email.png', fullPage: true })
    })

    const vat = (await call<VatCode[]>('/vat-codes')).find(c => c.kind === 'sales' && c.active && c.rate_basis_points === 2100)!
    const draft = await call<Invoice>('/invoices', 'POST', {
      bill_to: { name: 'Jan Voorbeeld', attention: '', address_1: '', address_2: '', postcode: '', city: '', country: '', email: 'jan@example.com', vat_number: '' },
      language: 'en', lines: [{ description: 'Catering', quantity_milli: 1000, unit_price_minor: 10000, vat_code_id: vat.id }],
    })
    const issued = await call<Invoice>(`/invoices/${draft.id}/issue`, 'POST')
    expect(issued.status).toBe('issued')
    expect(issued.workflow_id).toBeNull()

    const form = page.getByRole('dialog', { name: new RegExp(`Send invoice ${issued.number}`) })
    const openSendForm = async () => {
      await page.getByRole('button', { name: 'Send', exact: true }).click()
      await page.getByRole('menuitem', { name: /Send by email/ }).click()
      await expect(form).toBeVisible()
    }
    const planned = async () => (await call<{ items: SentEmail[] }>('/sent-emails?source=invoice&status=scheduled')).items
      .filter(e => e.invoice_id === issued.id)

    let paymentText = ''
    await test.step('issued and unpaid: the default workflow\'s email; plan it for later', async () => {
      await page.goto(`/invoices/${issued.id}`)
      paymentText = (await page.getByTestId('payment-text').textContent()) ?? ''
      expect(paymentText, 'unpaid: the invoice asks to be paid').toMatch(/Please pay /)
      await openSendForm()
      await expect(form.getByLabel('Subject')).toHaveValue(standard)
      await form.getByRole('radio', { name: /Later, at/ }).check()
      await form.getByRole('button', { name: 'Plan the email' }).click()
      await expect(form).toHaveCount(0)
      await expect.poll(async () => (await planned()).length).toBe(1)
    })

    await test.step('moved to the trade workflow: its email from now on, the invoice as issued', async () => {
      const rail = page.getByRole('region', { name: 'Workflow' })
      await expect(rail).toContainText('Changes the emails and reminders from now on. The number and the text on the invoice stay as issued.')
      await rail.getByLabel('Workflow').selectOption({ label: 'Trade (e2e)' })
      await expect.poll(async () => (await call<Invoice>(`/invoices/${issued.id}`)).workflow_id).toBe(trade.id)

      const moved = await call<Invoice>(`/invoices/${issued.id}`)
      expect(moved.number).toBe(issued.number)
      await expect(page.getByTestId('payment-text')).toHaveText(paymentText)
      const [email] = await planned()
      expect(email.subject, 'the planned email in the old words takes the new workflow\'s').toBe(TRADE_UNPAID)

      await openSendForm()
      await expect(form.getByLabel('Subject')).toHaveValue(TRADE_UNPAID)
      await form.getByRole('button', { name: 'Cancel' }).last().click()
      await expect(form).toHaveCount(0)
    })

    await test.step('paid in full: the trade workflow\'s paid email', async () => {
      const today = new Date().toISOString().slice(0, 10)
      await call(`/invoices/${issued.id}/payments`, 'POST', { paid_on: today, amount_minor: issued.totals.gross_minor })
      await page.reload()
      await openSendForm()
      await expect(form.getByLabel('Subject')).toHaveValue(TRADE_PAID)
      await expect(form.getByTestId('send-preview-subject')).toHaveText(`Trade invoice ${issued.number}, paid: thank you`)
      await page.screenshot({ path: 'e2e-screenshots/invoice-paid-send-form.png', fullPage: true })
      // Settled in full by a later payment, the invoice says so instead of
      // asking to be paid (#191).
      await expect(page.getByTestId('payment-text')).toHaveText('This invoice has already been paid. Thank you!')
    })
  })
})
