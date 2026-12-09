import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// Financial > Bank, matching: two invoices made elsewhere are recorded
// (external invoices, so the shop's own number series is not touched), a
// CAMT statement (made up here, placeholder data) pays one by its RF
// reference -- it is matched by itself on import -- and the other by its
// number, matched by hand from the suggestions. Everything the test made
// is undone and deleted again: the matches, the import, the account, the
// invoices; the modules it switched on are switched off again.
type Account = { id: string; name: string }
type Import = { id: string; added: number }
type Tx = { id: string; linked_minor: number }
type Matches = { payments: { payment_id: string }[]; allocations: { id: string }[] }
type Mod = { id: string; enabled: boolean }
type VatCode = { id: string; kind: string; active: boolean }
type Invoice = { id: string; number: string; payment_reference: string; totals: { gross_minor: number }; bill_to: { name: string } }

const NAME = 'E2E matching account'
const IBAN = 'DE89370400440532013000'
const CUSTOMER = 'Jan Voorbeeld (e2e bank)'

const camt = (entries: { amount: number; text: string }[]) => `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02">
  <BkToCstmrStmt>
    <Stmt>
      <Id>E2E-MATCH</Id>
      <Acct><Id><IBAN>${IBAN}</IBAN></Id><Ccy>EUR</Ccy></Acct>
${entries.map((e, i) => `      <Ntry>
        <Amt Ccy="EUR">${(e.amount / 100).toFixed(2)}</Amt><CdtDbtInd>CRDT</CdtDbtInd><Sts>BOOK</Sts>
        <BookgDt><Dt>2026-11-0${i + 3}</Dt></BookgDt>
        <NtryDtls><TxDtls>
          <RltdPties><Dbtr><Nm>Jan Voorbeeld</Nm></Dbtr></RltdPties>
          <RmtInf><Ustrd>${e.text}</Ustrd></RmtInf>
        </TxDtls></NtryDtls>
      </Ntry>`).join('\n')}
    </Stmt>
  </BkToCstmrStmt>
</Document>
`

test.describe('bank matching', () => {
  const switched: string[] = []

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    for (const a of (await api<Account[]>(request, token, '/bank-accounts', { method: 'GET' })).filter(a => a.name === NAME)) {
      for (const tx of await api<Tx[]>(request, token, `/bank-transactions?account_id=${a.id}&per_page=200`, { method: 'GET' })) {
        if (tx.linked_minor === 0) continue
        const m = await api<Matches>(request, token, `/bank-transactions/${tx.id}/matches`, { method: 'GET' })
        for (const p of m.payments) await api(request, token, `/bank-transactions/${tx.id}/matches/payments/${p.payment_id}`, { method: 'DELETE' })
        for (const al of m.allocations) await api(request, token, `/bank-transactions/${tx.id}/matches/allocations/${al.id}`, { method: 'DELETE' })
      }
      for (const i of await api<Import[]>(request, token, `/bank-accounts/${a.id}/imports`, { method: 'GET' })) {
        if (i.added > 0) await api(request, token, `/bank-imports/${i.id}`, { method: 'DELETE' })
      }
      await api(request, token, `/bank-accounts/${a.id}`, { method: 'DELETE' })
    }
    const externals = await api<Invoice[]>(request, token, `/invoices?external=true&q=${encodeURIComponent('(e2e bank)')}`, { method: 'GET' })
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

  test('an RF payment is matched by itself, another by hand from the suggestions', async ({ page, request }) => {
    const token = mintToken()
    const vat = (await api<VatCode[]>(request, token, '/vat-codes', { method: 'GET' })).find(c => c.kind === 'sales' && c.active)
    expect(vat, 'the shop has a sales VAT code').toBeTruthy()
    const suffix = String(Date.now()).slice(-6)
    const record = async (number: string): Promise<Invoice> => {
      const res = await request.post(`${API_BASE_URL}/invoices/external`, {
        headers: { Authorization: `Bearer ${token}` },
        multipart: { invoice: JSON.stringify({
          number, date: '2026-11-01', bill_to: { name: CUSTOMER }, currency: 'EUR',
          lines: [{ description: 'Catering', quantity_milli: 1000, unit_price_minor: 10000, vat_code_id: vat!.id }],
        }) },
      })
      expect(res.status(), await res.text()).toBe(201)
      return ((await res.json()) as { data: Invoice }).data
    }
    const byRF = await record(`E2E-RF-${suffix}`)
    const byNumber = await record(`E2E-NR-${suffix}`)
    expect(byRF.payment_reference).toMatch(/^RF/)
    const account = await api<Account>(request, token, '/bank-accounts', {
      method: 'POST', body: { name: NAME, kind: 'bank', iban: IBAN, currency: 'EUR', active: true },
    })

    await page.goto(`/bank/${account.id}`)
    await expect(page.getByRole('heading', { name: NAME })).toBeVisible()
    await page.getByRole('button', { name: 'Import statement' }).click()
    const dialog = page.getByRole('dialog')
    const rf = byRF.payment_reference.replace(/(.{4})/g, '$1 ').trim()
    await dialog.getByLabel('Statement file').setInputFiles({
      name: 'e2e-matching.xml', mimeType: 'text/xml', buffer: Buffer.from(camt([
        { amount: byRF.totals.gross_minor, text: `Payment ${rf}` },
        { amount: byNumber.totals.gross_minor, text: `Invoice ${byNumber.number} thanks` },
      ])),
    })
    await dialog.getByRole('button', { name: 'Import', exact: true }).click()
    await expect(dialog.getByText(`${NAME}: 2 added, 0 already there`)).toBeVisible()
    await dialog.getByRole('button', { name: 'Close' }).click()

    const rows = page.getByRole('row')
    await expect(rows.filter({ hasText: rf })).toContainText('Matched')
    const second = rows.filter({ hasText: byNumber.number })
    await expect(second).toContainText('To match')

    await second.click()
    const panel = page.getByRole('dialog', { name: 'Match transaction' })
    const suggestion = panel.getByRole('listitem').filter({ hasText: byNumber.number })
    await expect(suggestion).toContainText('number in the text')
    await expect(suggestion).toContainText('same amount')
    await suggestion.getByRole('button', { name: 'Match' }).click()
    await expect(panel.getByRole('link', { name: `Invoice ${byNumber.number}` })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(second).toContainText('Matched')

    // Undo the automatic match and do it again by hand: it reads as such.
    await rows.filter({ hasText: rf }).click()
    const auto = panel.getByRole('listitem').filter({ hasText: byRF.number })
    await expect(auto).toContainText('automatically')
    await auto.getByRole('button', { name: 'Undo this match' }).click()
    await expect(panel.getByRole('listitem').filter({ hasText: byRF.number }).getByRole('button', { name: 'Match' })).toBeEnabled()
    await page.keyboard.press('1')
    await expect(panel.getByRole('link', { name: `Invoice ${byRF.number}` })).toBeVisible()
    await page.keyboard.press('Escape')

    await page.goto(`/invoices/${byRF.id}`)
    await expect(page.getByRole('link', { name: new RegExp(`Paid via bank: ${NAME}`) })).toBeVisible()
  })
})
