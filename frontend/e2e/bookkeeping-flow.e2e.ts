import { test as base, expect, api, mintToken, API_BASE_URL, CONFIGURED, NOT_CONFIGURED_REASON, shopDate } from './fixtures'
import { createTestShop, purgeTestShop } from './test-shop'

// The whole bookkeeping year of a fresh shop, on screen: set up the books,
// invoice, buy, import the bank and match, keep stock in the books, file the
// VAT return, close the year and read the reports. Postings are permanent,
// so this never runs on the dev shop: each run gets a throwaway test shop
// (e2e/test-shop.ts) that is purged afterwards, also when a step fails.
//
// The documents are dated in Q4 2025, so that quarter and that year have
// ended and can be filed and closed. Stock movements can't be backdated:
// they post today, in the open year.

const test = base.extend<object, { shopId: string }>({
  shopId: [async ({}, use) => {
    if (!CONFIGURED) {
      await use('')
      return
    }
    // No timezone yet: step 2 chooses it, as a new shop does.
    const id = createTestShop('')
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
type Invoice = { id: string; number: string; status: string; payment_reference: string; totals: { gross_minor: number } }
type Doc = { id: string; status: string; totals?: { gross_minor: number } }
type Account = { id: string; name: string }

const IBAN = 'NL91ABNA0417164300'
const CUSTOMER = 'Jan Voorbeeld'
const SUPPLIER_NUMBER = 'BG-2025-118'

const camt = (entries: { amount: number; credit: boolean; date: string; text: string }[]) => `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02">
  <BkToCstmrStmt>
    <Stmt>
      <Id>E2E-FLOW</Id>
      <Acct><Id><IBAN>${IBAN}</IBAN></Id><Ccy>EUR</Ccy></Acct>
${entries.map(e => `      <Ntry>
        <Amt Ccy="EUR">${(e.amount / 100).toFixed(2)}</Amt><CdtDbtInd>${e.credit ? 'CRDT' : 'DBIT'}</CdtDbtInd><Sts>BOOK</Sts>
        <BookgDt><Dt>${e.date}</Dt></BookgDt>
        <NtryDtls><TxDtls>
          <RltdPties>${e.credit ? `<Dbtr><Nm>${CUSTOMER}</Nm></Dbtr>` : '<Cdtr><Nm>Beispiel GmbH</Nm></Cdtr>'}</RltdPties>
          <RmtInf><Ustrd>${e.text}</Ustrd></RmtInf>
        </TxDtls></NtryDtls>
      </Ntry>`).join('\n')}
    </Stmt>
  </BkToCstmrStmt>
</Document>
`

const PDF = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n')

test.describe('a fresh shop keeps its books for a year', () => {
  test.skip(!CONFIGURED, NOT_CONFIGURED_REASON)
  test.setTimeout(6 * 60_000)
  test.use({ actionTimeout: 20_000 })

  test('set up, invoice, buy, bank, stock, VAT return, year close, reports', async ({ page, request, token }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const call = <T,>(path: string, method = 'GET', body?: unknown) => api<T>(request, token, path, { method, body })

    await test.step('switch the modules on', async () => {
      for (const id of ['contacts', 'catalog', 'warehouse', 'sales', 'buying', 'invoices', 'financial', 'reports']) {
        const mods = await call<Mod[]>('/settings/modules')
        if (!mods.find(m => m.id === id)?.enabled) await call(`/settings/modules/${id}`, 'PUT', { enabled: true })
      }
    })

    await test.step('1. set up the chart of accounts from the Dutch standard chart', async () => {
      await page.goto('/settings/chart')
      await page.getByRole('button', { name: 'Set up chart of accounts' }).click()
      // A new chart is held: nothing is posted until bookkeeping is started.
      await page.getByRole('button', { name: 'Start bookkeeping' }).click()
      await expect(page.getByTestId('chart-held')).toHaveCount(0)
      await expect(page.getByRole('columnheader', { name: 'Number' }).first()).toBeVisible()
    })

    await test.step('2. company profile and timezone', async () => {
      await page.goto('/settings')
      await page.getByLabel('Legal name').fill('Example Shop B.V.')
      await page.getByLabel('VAT number').fill('NL123456782B01')
      await page.getByLabel('Country').selectOption('NL')
      await page.getByRole('button', { name: 'Save changes' }).click()
      await expect(page.getByRole('button', { name: 'Save changes' })).toBeDisabled()

      await page.goto('/settings/localization')
      await page.getByLabel('Timezone').selectOption('Europe/Amsterdam')
      await page.getByRole('button', { name: 'Save changes' }).click()
      await expect(page.getByText('Saved.', { exact: true })).toBeVisible()
      expect((await call<{ timezone: string }>('/settings/tenant')).timezone).toBe('Europe/Amsterdam')
    })

    const vatCodes = await call<VatCode[]>('/vat-codes')
    const salesVat = vatCodes.find(c => c.kind === 'sales' && c.active && c.rate_basis_points === 2100)
    expect(salesVat, 'the Dutch 21% sales VAT code was seeded').toBeTruthy()

    let invoice!: Invoice
    await test.step('3. issue an invoice dated in Q4 2025', async () => {
      await page.goto('/invoices/new')
      await page.getByLabel('Name', { exact: true }).fill(CUSTOMER)
      await page.getByLabel('Description 1').fill('Catering')
      await page.getByLabel('Quantity 1').fill('1')
      await page.getByLabel('Unit price 1').fill('100')
      await page.getByRole('combobox', { name: 'VAT 1' }).click()
      await page.getByRole('listbox', { name: 'VAT 1' }).getByRole('option', { name: '21% VAT', exact: true }).click()
      await page.locator('#invoice-date').fill('2025-11-10')
      await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
      await page.getByRole('button', { name: 'Issue invoice' }).click()
      await page.getByRole('alertdialog').getByRole('button', { name: 'Issue invoice' }).click()
      await expect(page.getByRole('button', { name: 'Issue invoice' })).toHaveCount(0)
      const id = page.url().split('/').pop()!
      await expect.poll(async () => (await call<Invoice>(`/invoices/${id}`)).status, { timeout: 15_000 }).not.toBe('draft')
      invoice = await call<Invoice>(`/invoices/${id}`)
      expect(invoice.totals.gross_minor).toBe(12100)
    })

    let purchaseId = ''
    await test.step('4. book a purchase dated in Q4 2025', async () => {
      await page.goto('/incoming')
      await page.getByLabel('Add as').selectOption('receipt')
      await page.getByTestId('incoming-file-input').setInputFiles({ name: 'e2e-purchase.pdf', mimeType: 'application/pdf', buffer: PDF })
      await page.getByRole('button', { name: 'e2e-purchase.pdf' }).click()
      await page.getByLabel("Supplier's number").fill(SUPPLIER_NUMBER)
      await page.getByLabel('Date', { exact: true }).fill('2025-11-12')
      await page.getByRole('button', { name: 'Add a line' }).click()
      await page.getByLabel('Description 1').fill('Coffee for the shop')
      await page.getByLabel('Price 1').fill('60.50')
      // A cost category, so the purchase lands in profit and loss (no category: suspense).
      await page.getByRole('combobox', { name: 'Category 1' }).click()
      await page.getByRole('listbox', { name: 'Category 1' }).getByRole('option').nth(1).click()
      await expect(page.getByText('Saved')).toBeVisible()
      await page.getByRole('button', { name: 'Book', exact: true }).click()
      await expect(page.getByText('Booked documents are fixed. Unbook one to change it.')).toBeVisible()
      const docs = await call<Doc[]>(`/incoming-documents?q=${SUPPLIER_NUMBER}`)
      expect(docs).toHaveLength(1)
      purchaseId = docs[0].id
    })

    await test.step('5. import the bank statement and match both payments', async () => {
      await page.goto('/bank')
      await page.getByRole('button', { name: 'New account' }).click()
      const form = page.getByRole('dialog')
      await form.getByLabel('Name').fill('Example bank')
      await form.getByLabel('IBAN').fill(IBAN)
      await form.getByRole('button', { name: 'Save' }).click()
      await expect(page.getByRole('heading', { name: 'Example bank' })).toBeVisible()

      const purchase = await call<{ totals: { gross_minor: number } }>(`/incoming-documents/${purchaseId}`)
      const rf = invoice.payment_reference.replace(/(.{4})/g, '$1 ').trim()
      await page.getByRole('button', { name: 'Import statement' }).click()
      const dialog = page.getByRole('dialog')
      await dialog.getByLabel('Statement file').setInputFiles({
        name: 'e2e-flow.xml', mimeType: 'text/xml', buffer: Buffer.from(camt([
          { amount: invoice.totals.gross_minor, credit: true, date: '2025-11-20', text: `Payment ${rf}` },
          { amount: purchase.totals.gross_minor, credit: false, date: '2025-11-21', text: `Invoice ${SUPPLIER_NUMBER}` },
        ])),
      })
      await dialog.getByRole('button', { name: 'Import', exact: true }).click()
      await expect(dialog.getByText('Example bank: 2 added, 0 already there')).toBeVisible()
      await dialog.getByRole('button', { name: 'Close' }).click()

      const rows = page.getByRole('row')
      await expect(rows.filter({ hasText: rf })).toContainText('Matched')
      const out = rows.filter({ hasText: SUPPLIER_NUMBER })
      await out.click()
      const panel = page.getByRole('dialog', { name: 'Match transaction' })
      await panel.getByRole('listitem').filter({ hasText: SUPPLIER_NUMBER }).getByRole('button', { name: 'Match' }).click()
      await page.keyboard.press('Escape')
      await expect(out).toContainText('Matched')
    })

    await test.step('6. the journal holds the entries and the trial balance balances', async () => {
      await expect.poll(async () => (await call<unknown[]>('/journal-entries')).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(4)
      await page.goto('/bookkeeping/journal')
      await expect(page.getByRole('row').filter({ hasText: invoice.number }).first()).toBeVisible()
      await page.goto('/bookkeeping/trial-balance')
      await page.getByLabel('From', { exact: true }).first().fill('2025-01-01')
      await page.getByLabel('To', { exact: true }).first().fill('2025-12-31')
      await expect(page.getByText('Debits equal credits.')).toBeVisible()
    })

    await test.step('7. keep stock in the books, receive a purchase order and sell', async () => {
      const today = shopDate()
      await page.goto('/settings/bookkeeping')
      const section = page.getByTestId('stock-books')
      await section.getByLabel('Start date').fill(today)
      await section.getByRole('button', { name: 'Start keeping stock in the books' }).click()
      await expect(section.getByText(/On since/)).toBeVisible()

      const warehouse = await call<{ id: string }>('/inventory/warehouses', 'POST', { name: 'Main warehouse' })
      const product = await call<{ id: string }>('/pms/products', 'POST', { name: 'Carne Seca', status: 'active' })
      const variant = await call<{ id: string }>(`/pms/products/${product.id}/variants`, 'POST', { name: 'Default' })
      const sku = await call<{ id: string }>(`/pms/variants/${variant.id}/skus`, 'POST', {
        sku_code: 'E2E-CARNE', price_minor_units: 2500, currency_code: 'EUR', status: 'active',
      })
      const supplier = await call<{ id: string }>('/suppliers', 'POST', { name: 'Beispiel GmbH', status: 'active' })
      const po = await call<{ id: string }>('/procurement/purchase-orders', 'POST', { supplier_id: supplier.id, warehouse_id: warehouse.id, currency_code: 'EUR' })
      const line = await call<{ id: string }>(`/procurement/purchase-orders/${po.id}/line-items`, 'POST', {
        sku_id: sku.id, raw_description: 'Carne Seca', quantity: 10, unit_cost_minor_units: 1000,
      })
      await call(`/inventory/skus/${sku.id}/receive`, 'POST', {
        warehouse_id: warehouse.id, quantity: 10, lot_number: 'E2E-LOT', purchase_order_line_item_id: line.id, unit_cost_minor_units: 1000,
      })
      await call('/sales-orders', 'POST', {
        warehouse_id: warehouse.id, currency_code: 'EUR', status: 'completed', occurred_at: new Date().toISOString(),
        billing: { first_name: CUSTOMER }, total_minor_units: 7500,
        line_items: [{ sku_id: sku.id, quantity: 3, price_minor_units: 2500, total_minor_units: 7500 }],
      })

      await page.goto('/bookkeeping/reports/stock')
      await expect(page.getByRole('cell', { name: 'Carne Seca' })).toBeVisible({ timeout: 30_000 })
      // 10 received at 10.00, 3 sold: 7 left at cost, and the stock account says the same.
      await expect.poll(async () => call<{ total: number; booked: number; difference: number }>(`/stock-valuation?date=${today}`), { timeout: 30_000 })
        .toMatchObject({ total: 7000, booked: 7000, difference: 0 })
    })

    await test.step('8. file the VAT return for Q4 2025', async () => {
      await page.goto('/bookkeeping/vat')
      await page.getByRole('table').getByRole('row').filter({ hasText: '2025' }).first().click()
      await expect(page.getByText('Sales taxed at the standard rate')).toBeVisible()
      await page.getByRole('button', { name: 'Mark as filed' }).click()
      await page.getByRole('dialog').getByRole('button', { name: 'Mark as filed' }).click()
      await expect(page.getByRole('dialog')).toHaveCount(0)
      await expect(page.getByText('These are the amounts as filed.', { exact: false })).toBeVisible()
    })

    await test.step('9. close the year 2025', async () => {
      await page.goto('/bookkeeping/periods')
      const years = page.getByRole('region', { name: 'Financial years' })
      await years.getByRole('row').filter({ hasText: '2025' }).getByRole('button', { name: 'Close year' }).click()
      await page.getByRole('dialog').getByRole('button', { name: 'Close year' }).click()
      await expect(page.getByRole('dialog')).toHaveCount(0)
      await expect(years.getByRole('row').filter({ hasText: '2025' })).toContainText('Closed')
    })

    await test.step('10. the reports agree', async () => {
      await page.goto('/bookkeeping/reports')
      // The balance sheet only says something when it does not balance.
      await expect(page.getByTestId('report-total-debit')).toBeVisible()
      await expect(page.getByText('Assets and liabilities differ: check the trial balance.')).toHaveCount(0)
      type Box = { box: string; turnover: number; vat: number }
      type Return = { period: { start_date: string }; status: string; boxes: { boxes: Box[]; owed: number; reclaim: number; payable: number } }
      type TB = { rows: { debit_minor: number; credit_minor: number; closing_minor: number; type: string }[] }
      const sheet = await call<{ balanced: boolean; assets: { totals: number[] }[] }>('/balance-sheet?date=2025-12-31')
      const pl = await call<{ result: number[] }>('/profit-and-loss?from=2025-01-01&to=2025-12-31')
      const tb = await call<TB>('/trial-balance?from=2025-01-01&to=2025-12-31')
      const returns = await call<Return[]>('/vat-returns')
      const purchase = await call<{ totals: { net_minor: number; vat_minor: number; gross_minor: number } }>(`/incoming-documents/${purchaseId}`)

      // The trial balance balances, and the balance sheet's assets are the
      // trial balance's asset accounts at the year end.
      const debit = tb.rows.reduce((n, r) => n + r.debit_minor, 0)
      const credit = tb.rows.reduce((n, r) => n + r.credit_minor, 0)
      expect(debit).toBe(credit)
      expect(sheet.balanced).toBe(true)
      const assetTypes = ['fixed_assets', 'current_assets', 'liquid_assets']
      const tbAssets = tb.rows.filter(r => assetTypes.includes(r.type)).reduce((n, r) => n + r.closing_minor, 0)
      expect(sheet.assets.reduce((n, a) => n + a.totals[0], 0)).toBe(tbAssets)
      // Cash: the invoice came in, the purchase went out.
      expect(tbAssets).toBe(invoice.totals.gross_minor - purchase.totals.gross_minor)

      // Profit and loss: the sale less the purchase, both without VAT.
      expect(pl.result[0]).toBe(10000 - purchase.totals.net_minor)

      // The filed Q4 2025 return: 21% sales in 1a, the purchase VAT in 5b.
      const q4 = returns.find(r => r.period.start_date.startsWith('2025'))
      expect(q4?.status).toBe('filed')
      const box = (name: string) => q4!.boxes.boxes.find(b => b.box === name)!
      expect(box('1a').turnover).toBe(100)
      expect(box('1a').vat).toBe(21)
      expect(box('5b').vat).toBe(Math.ceil(purchase.totals.vat_minor / 100))
      expect(q4!.boxes.payable).toBe(q4!.boxes.owed - q4!.boxes.reclaim)
    })

    await test.step('11. a late invoice dated in the filed quarter becomes a correction', async () => {
      await page.goto('/invoices/new')
      await page.getByLabel('Name', { exact: true }).fill(CUSTOMER)
      await page.getByLabel('Description 1').fill('Late catering')
      await page.getByLabel('Quantity 1').fill('1')
      await page.getByLabel('Unit price 1').fill('50')
      await page.getByRole('combobox', { name: 'VAT 1' }).click()
      // The code used before is offered again at the top, and in the full list.
      await page.getByRole('listbox', { name: 'VAT 1' }).getByRole('option', { name: '21% VAT', exact: true }).first().click()
      await page.locator('#invoice-date').fill('2025-12-15')
      await expect(page.getByTestId('save-status')).toHaveText('Draft saved')
      await page.getByRole('button', { name: 'Issue invoice' }).click()
      await page.getByRole('alertdialog').getByRole('button', { name: 'Issue invoice' }).click()
      await expect(page.getByRole('button', { name: 'Issue invoice' })).toHaveCount(0)

      // Booked in the first open period, as a correction of the filed return.
      await expect(async () => {
        await page.reload()
        await expect(page.getByTestId('booked-as-correction')).toContainText('a correction of the filed VAT return', { timeout: 3_000 })
      }).toPass({ timeout: 30_000 })
      type Box = { box: string; turnover: number; vat: number }
      type Return = { period: { id: string; start_date: string }; boxes: { boxes: Box[] }; changed_since_filed: boolean; correction?: { entries: number; boxes: { boxes: Box[] } } }
      // The list only flags the change; the correction is on the period's own return.
      const listed = (await call<Return[]>('/vat-returns')).find(r => r.period.start_date.startsWith('2025'))!
      expect(listed.changed_since_filed).toBe(true)
      const q4 = await call<Return>(`/vat-returns/${listed.period.id}`)
      expect(q4.boxes.boxes.find(b => b.box === '1a')!.vat, 'the filed return stays as filed').toBe(21)
      expect(q4.correction?.entries).toBe(1)
      expect(q4.correction!.boxes.boxes.find(b => b.box === '1a')).toMatchObject({ turnover: 50, vat: 10 })
      await page.screenshot({ path: 'e2e-screenshots/bookkeeping-late-invoice.png', fullPage: true })
    })
  })
})
