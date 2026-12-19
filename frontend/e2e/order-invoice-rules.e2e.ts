import { test, expect, api, mintToken } from './fixtures'

// Order -> invoice rules (Settings > Workflows). A rule that makes a draft
// is set up on the default workflow for one made-up payment method only,
// so no real order of the shop matches it while the test runs. A test
// order (one free line, no stock) is made and moved to the rule's status;
// the scheduler makes the draft. Rule, draft and order are deleted again.
type Workflow = { id: string; name: string; is_default: boolean }
type Rule = { id: string; name: string; payment_methods: string[]; payment_kinds: string[]; paid_at_checkout: boolean }
type Inv = { id: string; status: string; sales_order_id: string | null }
type VatCode = { id: string; kind: string; active: boolean }
type Warehouse = { id: string }
type Listed = { id: string; payment_method?: string }

const METHOD = 'e2e-rule-test'
const RULE = 'Draft on processing (e2e)'

test.describe('order -> invoice rules', () => {
  // One after the other: every test's cleanUp deletes all (e2e) rules and
  // every order paid with METHOD, so run beside the first test it deleted
  // that test's order before the rule form listed its method (#206).
  test.describe.configure({ mode: 'default' })

  let invoicesWasOn = false
  let orderId = ''

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    for (const w of await api<Workflow[]>(request, token, '/invoice-workflows', { method: 'GET' })) {
      for (const r of await api<Rule[]>(request, token, `/invoice-workflows/${w.id}/order-rules`, { method: 'GET' })) {
        if (r.name.endsWith('(e2e)')) await api(request, token, `/order-invoice-rules/${r.id}`, { method: 'DELETE' })
      }
    }
    // The test order, and any a failed earlier run left behind.
    const listed = await api<Listed[] | { sales_orders: Listed[] }>(request, token, '/sales-orders?per_page=50', { method: 'GET' })
    const ids = new Set((Array.isArray(listed) ? listed : listed.sales_orders).filter(o => o.payment_method === METHOD).map(o => o.id))
    if (orderId) ids.add(orderId)
    for (const id of ids) {
      for (const inv of await api<Inv[]>(request, token, `/invoices?sales_order_id=${id}`, { method: 'GET' })) {
        if (inv.status === 'draft') await api(request, token, `/invoices/${inv.id}`, { method: 'DELETE' })
      }
      await api(request, token, `/sales-orders/${id}`, { method: 'DELETE' }).catch(() => undefined)
    }
    orderId = ''
  }

  test.beforeEach(async ({ page, request }) => {
    const token = mintToken()
    const list = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    invoicesWasOn = list.find(m => m.id === 'invoices')?.enabled ?? false
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: true } })
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    await cleanUp(request)
  })

  test.afterEach(async ({ request }) => {
    await cleanUp(request)
    if (!invoicesWasOn) await api(request, mintToken(), '/settings/modules/invoices', { method: 'PUT', body: { enabled: false } })
  })

  test('a rule makes a draft invoice when an order reaches its status', async ({ page, request, token }) => {
    const [warehouse] = await api<Warehouse[]>(request, token, '/inventory/warehouses', { method: 'GET' })
    const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).find(c => c.kind === 'sales' && c.active)
    test.skip(!warehouse || !vat, 'tenant needs a warehouse and a sales VAT code')
    const { sales_order: order } = await api<{ sales_order: { id: string } }>(request, token, '/sales-orders', { method: 'POST', body: {
      warehouse_id: warehouse.id, currency_code: 'EUR', occurred_at: new Date().toISOString(), status: 'on-hold',
      payment_method: METHOD, payment_method_title: 'Rule test (e2e)',
      billing: { first_name: 'Jan', last_name: 'Voorbeeld (e2e)', email: 'jan@example.com' },
      total_minor_units: 1210, tax_total_minor_units: 210,
      line_items: [{ free_line: true, name: 'Workshop (e2e)', vat_code_id: vat!.id, quantity: 1, price_minor_units: 1000,
        subtotal_minor_units: 1000, subtotal_tax_minor_units: 210, total_minor_units: 1000, total_tax_minor_units: 210 }],
    } })
    orderId = order.id

    const flows = await api<Workflow[]>(request, token, '/invoice-workflows', { method: 'GET' })
    const standard = flows.find(w => w.is_default)!
    await page.goto(`/settings/workflows/${standard.id}`)
    const rules = page.getByRole('region', { name: 'Order → invoice rules' })
    await rules.getByRole('button', { name: 'Add a rule' }).click()
    const rule = rules.getByRole('group', { name: 'New rule' })
    await rule.getByLabel('Rule name').fill(RULE)
    await rule.getByRole('checkbox', { name: 'On', exact: true }).check()
    await rule.getByRole('checkbox', { name: 'Rule test (e2e)' }).check()
    // A kind too: an order matches any one ticked, so the code still does.
    await rule.getByRole('group', { name: 'Kind:' }).getByRole('checkbox', { name: 'Voucher' }).check()
    await expect(rule.getByRole('checkbox', { name: /^Paid at checkout \(\d+ methods?\)$/ })).not.toBeChecked()
    await rule.getByLabel('When the order is').selectOption('processing')
    await rule.getByLabel('Then').selectOption('draft')
    await rule.getByRole('button', { name: 'Save rule' }).click()
    await expect(rules.getByText(/Invoices orders made from/)).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/order-invoice-rules.png', fullPage: true })
    const saved = (await api<Rule[]>(request, token, `/invoice-workflows/${standard.id}/order-rules`, { method: 'GET' })).find(r => r.name === RULE)!
    expect(saved).toMatchObject({ payment_methods: [METHOD], payment_kinds: ['voucher'], paid_at_checkout: false })

    await api(request, token, `/sales-orders/${order.id}`, { method: 'PATCH', body: { status: 'processing' } })

    await expect.poll(async () => (await api<Inv[]>(request, token, `/invoices?sales_order_id=${order.id}`, { method: 'GET' }))
      .map(i => i.status), { timeout: 30_000 }).toEqual(['draft'])

    await page.goto(`/sales-orders/${order.id}`)
    await expect(page.getByText(`Invoice made by rule “${RULE}”`)).toBeVisible()
  })

  // The settings every rule shares: the name walk-in sales are billed to.
  // What the shop had is put back afterwards.
  test('the settings for every rule are saved from the workflow page', async ({ page, request, token }) => {
    type Settings = { walk_in_name: string }
    const before = await api<Settings>(request, token, '/order-invoice-rule-settings', { method: 'GET' })
    try {
      const flows = await api<Workflow[]>(request, token, '/invoice-workflows', { method: 'GET' })
      await page.goto(`/settings/workflows/${flows.find(w => w.is_default)!.id}`)
      const box = page.getByRole('region', { name: 'Settings for every rule' })
      await box.getByLabel('Bill sales without a customer to').fill('Till sale (e2e)')
      await box.getByRole('button', { name: 'Save settings' }).click()
      await expect(box.getByText('Saved.')).toBeVisible()
      await page.screenshot({ path: 'e2e-screenshots/order-rule-settings.png', fullPage: true })

      const after = await api<Settings>(request, token, '/order-invoice-rule-settings', { method: 'GET' })
      expect(after.walk_in_name).toBe('Till sale (e2e)')
    } finally {
      await api(request, mintToken(), '/order-invoice-rule-settings', { method: 'PUT', body: before })
    }
  })
})
