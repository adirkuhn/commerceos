import { test, expect, api, mintToken } from './fixtures'

// Financial > Incoming: an uploaded PDF with a text layer is read in the
// background and its draft filled in -- reference, date and lines, each
// marked as read. The test's supplier, documents and module switches are
// undone afterwards. All data is made up.
type Doc = { id: string; status: string; reading?: { status: string } | null }
type Mod = { id: string; enabled: boolean }
type Supplier = { id: string; name: string }

const FILE = 'e2e-incoming-reading.pdf'
const SUPPLIER = 'E2E Beispiel Lieferant GmbH'
const IBAN = 'NL91ABNA0417164300'

const LINES = [
  SUPPLIER,
  'Example Street 1',
  '1234 AB Amsterdam',
  `IBAN ${IBAN}`,
  '',
  'Factuur',
  'Factuurnummer: E2E-READ-17',
  'Factuurdatum: 12-05-2026',
  '',
  'Omschrijving              Aantal    Prijs     Totaal',
  'Printer paper                  2    50,00     100,00',
  '',
  'Subtotaal                                     100,00',
  'BTW 21%                                        21,00',
  'Totaal                                        121,00',
]

// A one-page PDF whose text layer holds lines, written by hand so the test
// needs no PDF library.
function pdfWithText(lines: string[]): Buffer {
  const esc = (s: string) => s.replace(/\\/g, '\\\\').replace(/\(/g, '\\(').replace(/\)/g, '\\)')
  const content = ['BT', '/F1 10 Tf', '12 TL', '40 800 Td', ...lines.map(l => `(${esc(l)}) Tj T*`), 'ET'].join('\n')
  const objects = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>',
    '<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>',
    `<< /Length ${Buffer.byteLength(content)} >>\nstream\n${content}\nendstream`,
  ]
  let out = '%PDF-1.4\n'
  const offsets: number[] = []
  objects.forEach((o, i) => {
    offsets.push(Buffer.byteLength(out))
    out += `${i + 1} 0 obj\n${o}\nendobj\n`
  })
  const xref = Buffer.byteLength(out)
  out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.map(o => `${String(o).padStart(10, '0')} 00000 n \n`).join('')}`
  out += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`
  return Buffer.from(out, 'latin1')
}

test.describe('reading incoming documents', () => {
  const switched: string[] = []

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    for (const d of await api<Doc[]>(request, token, `/incoming-documents?q=${encodeURIComponent(FILE)}`, { method: 'GET' })) {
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

  test('an uploaded invoice is read and its draft filled in', async ({ page, request, token }) => {
    await api(request, token, '/suppliers', { method: 'POST', body: { name: SUPPLIER, status: 'active', details: {
      address_1: '', address_2: '', postcode: '', city: '', vat_number: '', kvk_number: '', iban: IBAN, bic: '',
    } } })

    await page.goto('/incoming')
    await page.getByLabel('Add as').selectOption('purchase_invoice')
    await page.getByTestId('incoming-file-input').setInputFiles({ name: FILE, mimeType: 'application/pdf', buffer: pdfWithText(LINES) })
    await page.getByRole('button', { name: FILE }).click()

    const reading = page.getByTestId('incoming-reading')
    await expect(reading).toContainText(/Filled in \d+ fields/, { timeout: 30_000 })
    await expect(page.getByLabel("Supplier's number")).toHaveValue('E2E-READ-17')
    await expect(page.getByLabel('Date', { exact: true })).toHaveValue('2026-05-12')
    // Read lines show as a table; the editor opens on a click.
    await expect(page.getByTestId('incoming-details')).toContainText('Printer paper')
    await expect(page.getByTestId('incoming-gross')).toContainText('121.00')
    await expect(page.locator('[data-mark="read"]').first()).toBeVisible()
    await expect(page.getByRole('img', { name: `Found by IBAN '${IBAN}'` })).toBeVisible()
    await expect(page.getByTestId('incoming-reading-sender')).toHaveCount(0)
  })
})
