import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Financial > Bank > Supplier payments: two booked purchase invoices of a
// placeholder supplier are paid in one payment batch, its SEPA file is
// downloaded and read back, and a made-up CAMT statement with one debit
// for the whole batch is matched with both payments at once. Everything
// the test made is undone and deleted again: the matches, the import, the
// batch, the account, the documents and the supplier; the modules it
// switched on are switched off again.
type Account = { id: string; name: string }
type Import = { id: string; added: number }
type Tx = { id: string; linked_minor: number }
type Matches = { payments: { payment_id: string }[]; allocations: { id: string }[] }
type Mod = { id: string; enabled: boolean }
type VatCode = { id: string; kind: string; active: boolean }
type Batch = { id: string; account_id: string }
type Doc = { id: string; status: string; reference: string; payments: { id: string }[]; totals: { gross_minor: number } }
type Supplier = { id: string; name: string }

const NAME = 'E2E payments account'
const IBAN = 'GB33BUKB20201555555555'
const SUPPLIER = 'Beispiel GmbH (e2e pay)'
const SUPPLIER_IBAN = 'NL20INGB0001234567'
const REF = 'E2E-PAY-'

const camtDebit = (amount: number, date: string) => `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02">
  <BkToCstmrStmt>
    <Stmt>
      <Id>E2E-PAY</Id>
      <Acct><Id><IBAN>${IBAN}</IBAN></Id><Ccy>EUR</Ccy></Acct>
      <Ntry>
        <Amt Ccy="EUR">${(amount / 100).toFixed(2)}</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts>BOOK</Sts>
        <BookgDt><Dt>${date}</Dt></BookgDt>
        <NtryDtls><TxDtls><RmtInf><Ustrd>SEPA batch payment</Ustrd></RmtInf></TxDtls></NtryDtls>
      </Ntry>
    </Stmt>
  </BkToCstmrStmt>
</Document>
`

function today(): string {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

test.describe('supplier payments', () => {
  const switched: string[] = []

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    const accounts = (await api<Account[]>(request, token, '/bank-accounts', { method: 'GET' })).filter(a => a.name === NAME)
    for (const a of accounts) {
      for (const tx of await api<Tx[]>(request, token, `/bank-transactions?account_id=${a.id}&per_page=200`, { method: 'GET' })) {
        if (tx.linked_minor === 0) continue
        const m = await api<Matches>(request, token, `/bank-transactions/${tx.id}/matches`, { method: 'GET' })
        for (const p of m.payments) await api(request, token, `/bank-transactions/${tx.id}/matches/payments/${p.payment_id}`, { method: 'DELETE' })
        for (const al of m.allocations) await api(request, token, `/bank-transactions/${tx.id}/matches/allocations/${al.id}`, { method: 'DELETE' })
      }
      for (const b of (await api<Batch[]>(request, token, '/payment-batches', { method: 'GET' })).filter(b => b.account_id === a.id)) {
        await api(request, token, `/payment-batches/${b.id}`, { method: 'DELETE' })
      }
      for (const i of await api<Import[]>(request, token, `/bank-accounts/${a.id}/imports`, { method: 'GET' })) {
        if (i.added > 0) await api(request, token, `/bank-imports/${i.id}`, { method: 'DELETE' })
      }
      await api(request, token, `/bank-accounts/${a.id}`, { method: 'DELETE' })
    }
    for (const d of await api<Doc[]>(request, token, `/incoming-documents?q=${encodeURIComponent(REF)}`, { method: 'GET' })) {
      if (!d.reference.startsWith(REF)) continue
      for (const p of d.payments) await api(request, token, `/incoming-documents/${d.id}/payments/${p.id}`, { method: 'DELETE' })
      if (d.status === 'booked') await api(request, token, `/incoming-documents/${d.id}/reopen`, { method: 'POST' })
      await api(request, token, `/incoming-documents/${d.id}`, { method: 'DELETE' })
    }
    for (const s of await api<Supplier[]>(request, token, '/suppliers', { method: 'GET' })) {
      if (s.name === SUPPLIER) await api(request, token, `/suppliers/${s.id}`, { method: 'DELETE' })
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

  test('two invoices paid in one batch, its file downloaded, and one debit matched with both', async ({ page, request }) => {
    const token = mintToken()
    const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).find(c => c.kind === 'purchase' && c.active)
    expect(vat, 'the shop has a purchase VAT code').toBeTruthy()
    const supplier = await api<Supplier>(request, token, '/suppliers', { method: 'POST', body: { name: SUPPLIER, status: 'active', details: {
      address_1: '', address_2: '', postcode: '', city: '', vat_number: '', kvk_number: '', iban: SUPPLIER_IBAN, bic: '',
    } } })
    const suffix = String(Date.now()).slice(-6)
    const bill = async (n: number, price: number): Promise<Doc> => {
      const res = await request.post(`${API_BASE_URL}/incoming-documents`, {
        headers: { Authorization: `Bearer ${token}` }, multipart: { kind: 'purchase_invoice', currency: 'EUR' },
      })
      expect(res.status(), await res.text()).toBe(201)
      const draft = ((await res.json()) as { data: Doc }).data
      await api(request, token, `/incoming-documents/${draft.id}`, { method: 'PUT', body: {
        kind: 'purchase_invoice', supplier_id: supplier.id, reference: `${REF}${suffix}-${n}`, corrects_reference: '', document_date: today(), currency: 'EUR',
        due_date: null, notes: '', prices_include_tax: false, lines: [{ description: 'Packaging', quantity_milli: 1000, unit_price_minor: price, vat_code_id: vat!.id }],
      } })
      return api<Doc>(request, token, `/incoming-documents/${draft.id}/book`, { method: 'POST' })
    }
    const first = await bill(1, 5000)
    const second = await bill(2, 2500)
    const total = first.totals.gross_minor + second.totals.gross_minor
    const account = await api<Account>(request, token, '/bank-accounts', {
      method: 'POST', body: { name: NAME, kind: 'bank', iban: IBAN, currency: 'EUR', active: true },
    })

    // Make the batch from the two documents.
    await page.goto(`/bank/payments?pay=${first.id},${second.id}`)
    const dialog = page.getByRole('dialog', { name: 'New payment batch' })
    await dialog.getByLabel('Pay from').selectOption({ label: `${NAME} · ${IBAN}` })
    await dialog.getByRole('button', { name: 'Make batch' }).click()
    await expect(dialog).toBeHidden()
    const batches = page.getByRole('region', { name: 'Payment batches' })
    const row = batches.getByRole('listitem').filter({ hasText: NAME })
    await expect(row).toContainText('Not downloaded')

    // Download its SEPA file and read it back.
    const download = page.waitForEvent('download')
    await row.getByRole('button', { name: 'Download file' }).click()
    const file = await download
    const stream = await file.createReadStream()
    const chunks: Buffer[] = []
    for await (const c of stream) chunks.push(c as Buffer)
    const xml = Buffer.concat(chunks).toString('utf8')
    expect(xml).toContain('urn:iso:std:iso:20022:tech:xsd:pain.001.001.09')
    expect(xml).toContain('<NbOfTxs>2</NbOfTxs>')
    expect(xml).toContain(`<CtrlSum>${(total / 100).toFixed(2)}</CtrlSum>`)
    expect(xml).toContain(`<IBAN>${SUPPLIER_IBAN}</IBAN>`)
    expect(xml).toContain(`<Ustrd>${REF}${suffix}-1</Ustrd>`)
    await expect(row).toContainText('Waiting for the bank')

    // The bank shows one debit for the whole batch.
    const res = await request.post(`${API_BASE_URL}/bank-imports`, {
      headers: { Authorization: `Bearer ${token}` },
      multipart: { account_id: account.id, file: { name: 'e2e-payments.xml', mimeType: 'text/xml', buffer: Buffer.from(camtDebit(total, today())) } },
    })
    expect(res.status(), await res.text()).toBe(201)

    await page.goto(`/bank/${account.id}`)
    await page.getByRole('row').filter({ hasText: 'SEPA batch payment' }).click()
    const panel = page.getByRole('dialog', { name: 'Match transaction' })
    await expect(panel.getByText(/2 payments still open/)).toBeVisible()
    await panel.getByRole('button', { name: 'Match whole batch' }).click()
    await expect(panel.getByRole('link', { name: `Document ${REF}${suffix}-1` })).toBeVisible()
    await expect(panel.getByRole('link', { name: `Document ${REF}${suffix}-2` })).toBeVisible()
    await page.keyboard.press('Escape')

    await page.goto('/bank/payments')
    await expect(page.getByRole('region', { name: 'Payment batches' }).getByRole('listitem').filter({ hasText: NAME })).toContainText('Paid')
  })
})
