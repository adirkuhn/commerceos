import { test, expect, api, mintToken } from './fixtures'

// Financial > Bank: an account is made, a CAMT statement (made up here,
// placeholder data) is read into it by its IBAN, a CSV is mapped once and
// read, and reading the same files again skips every row. Every account
// the test made (found by its name) is emptied by undoing its imports and
// deleted again; the modules it switched on are switched off again.
type Account = { id: string; name: string }
type Import = { id: string; added: number }
type Mod = { id: string; enabled: boolean }

const NAME = 'E2E bank account'
const IBAN = 'NL20INGB0001234567'

const CAMT = `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02">
  <BkToCstmrStmt>
    <Stmt>
      <Id>E2E-1</Id>
      <Acct><Id><IBAN>${IBAN}</IBAN></Id><Ccy>EUR</Ccy></Acct>
      <Ntry>
        <Amt Ccy="EUR">125.00</Amt><CdtDbtInd>CRDT</CdtDbtInd><Sts>BOOK</Sts>
        <BookgDt><Dt>2026-11-03</Dt></BookgDt><ValDt><Dt>2026-11-03</Dt></ValDt>
        <NtryDtls><TxDtls>
          <RltdPties><Dbtr><Nm>Example Client B.V.</Nm></Dbtr><DbtrAcct><Id><IBAN>NL91ABNA0417164300</IBAN></Id></DbtrAcct></RltdPties>
          <RmtInf><Ustrd>Invoice 2026-0001</Ustrd></RmtInf>
        </TxDtls></NtryDtls>
      </Ntry>
      <Ntry>
        <Amt Ccy="EUR">25.50</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts>BOOK</Sts>
        <BookgDt><Dt>2026-11-04</Dt></BookgDt>
        <NtryDtls><TxDtls>
          <RltdPties><Cdtr><Nm>Hosting Company</Nm></Cdtr></RltdPties>
          <RmtInf><Ustrd>Monthly hosting</Ustrd></RmtInf>
        </TxDtls></NtryDtls>
      </Ntry>
    </Stmt>
  </BkToCstmrStmt>
</Document>
`
const CSV = 'Datum;Omschrijving;Bedrag\n05-11-2026;Jan Voorbeeld;40,00\n06-11-2026;Coffee beans;-12,50\n'

test.describe('bank accounts', () => {
  const switched: string[] = []

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    for (const a of (await api<Account[]>(request, token, '/bank-accounts', { method: 'GET' })).filter(a => a.name === NAME)) {
      for (const i of await api<Import[]>(request, token, `/bank-accounts/${a.id}/imports`, { method: 'GET' })) {
        if (i.added > 0) await api(request, token, `/bank-imports/${i.id}`, { method: 'DELETE' })
      }
      await api(request, token, `/bank-accounts/${a.id}`, { method: 'DELETE' })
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

  test('add an account, read a CAMT file and a mapped CSV, and skip them the second time', async ({ page }) => {
    await page.goto('/bank')
    await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: 'Bank' })).toHaveAttribute('aria-current', 'page')

    await page.getByRole('button', { name: 'New account' }).click()
    const form = page.getByRole('dialog')
    await form.getByLabel('Name').fill(NAME)
    await form.getByLabel('IBAN').fill(IBAN)
    await form.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('heading', { name: NAME })).toBeVisible()

    const importFile = async (name: string, mimeType: string, body: string) => {
      await page.getByRole('button', { name: 'Import statement' }).click()
      const dialog = page.getByRole('dialog')
      await dialog.getByLabel('Statement file').setInputFiles({ name, mimeType, buffer: Buffer.from(body) })
      return dialog
    }

    let dialog = await importFile('e2e-statement.xml', 'text/xml', CAMT)
    await expect(dialog.getByText('Recognised as CAMT (ISO 20022).')).toBeVisible()
    await dialog.getByRole('button', { name: 'Import', exact: true }).click()
    await expect(dialog.getByText(`${NAME}: 2 added, 0 already there`)).toBeVisible()
    await dialog.getByRole('button', { name: 'Close' }).click()
    await expect(page.getByRole('row').filter({ hasText: 'Example Client B.V.' })).toContainText('€125.00')

    dialog = await importFile('e2e-statement.csv', 'text/csv', CSV)
    const map = dialog.getByRole('region', { name: 'Which column holds what?' })
    await map.getByLabel('Column 1').selectOption('date')
    await map.getByLabel('Column 2').selectOption('description')
    await map.getByLabel('Column 3').selectOption('amount')
    await map.getByLabel('Decimal comma (1.234,56)').check()
    await dialog.getByRole('button', { name: 'Save columns and import' }).click()
    await expect(dialog.getByText(`${NAME}: 2 added, 0 already there`)).toBeVisible()
    await dialog.getByRole('button', { name: 'Close' }).click()
    await expect(page.getByText('4 transactions')).toBeVisible()

    dialog = await importFile('e2e-statement.xml', 'text/xml', CAMT)
    await dialog.getByRole('button', { name: 'Import', exact: true }).click()
    await expect(dialog.getByText(`${NAME}: 0 added, 2 already there`)).toBeVisible()
    await dialog.getByRole('button', { name: 'Close' }).click()

    dialog = await importFile('e2e-statement.csv', 'text/csv', CSV)
    await expect(dialog.getByText("This account's CSV columns are already set.")).toBeVisible()
    await dialog.getByRole('button', { name: 'Import', exact: true }).click()
    await expect(dialog.getByText(`${NAME}: 0 added, 2 already there`)).toBeVisible()
    await dialog.getByRole('button', { name: 'Close' }).click()

    // 125.00 - 25.50 + 40.00 - 12.50
    await expect(page.getByText('€127.00').first()).toBeVisible()
    await page.getByRole('group', { name: 'Show' }).getByRole('button', { name: 'Money out' }).click()
    await expect(page.getByText('2 transactions')).toBeVisible()
  })
})
