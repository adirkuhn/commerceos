import { test, expect, api, mintToken } from './fixtures'

// Invoice workflows (Settings > Workflows) and the payment text they put
// under invoices. Workflows and drafts made here are deleted again; a shop
// that had none keeps the standard workflow, stored on first use.
type Workflow = { id: string; name: string; is_default: boolean }
type Inv = { id: string; status: string; bill_to: { name: string } }

test.describe('invoice workflows', () => {
  test.describe.configure({ mode: 'serial' })
  let invoicesWasOn = false
  const drafts: string[] = []

  const cleanUp = async (request: Parameters<typeof api>[0]) => {
    const token = mintToken()
    for (const w of await api<Workflow[]>(request, token, '/invoice-workflows', { method: 'GET' })) {
      if (w.name.endsWith('(e2e)') && !w.is_default) await api(request, token, `/invoice-workflows/${w.id}`, { method: 'DELETE' })
    }
    for (const id of drafts.splice(0)) await api(request, token, `/invoices/${id}`, { method: 'DELETE' }).catch(() => undefined)
  }

  test.beforeEach(async ({ page, request }) => {
    await page.addInitScript(() => localStorage.setItem('commerceos.amounts', 'visible'))
    const token = mintToken()
    const list = await api<{ id: string; enabled: boolean }[]>(request, token, '/settings/modules', { method: 'GET' })
    invoicesWasOn = list.find(m => m.id === 'invoices')?.enabled ?? false
    if (!invoicesWasOn) await api(request, token, '/settings/modules/invoices', { method: 'PUT', body: { enabled: true } })
    await cleanUp(request)
  })

  test.afterEach(async ({ request }) => {
    await cleanUp(request)
    if (!invoicesWasOn) await api(request, mintToken(), '/settings/modules/invoices', { method: 'PUT', body: { enabled: false } })
  })

  test('a workflow with its own term and Dutch payment text, previewed on a sample invoice', async ({ page, request, token }) => {
    await page.goto('/settings/workflows')
    await expect(page.getByRole('heading', { name: 'Workflows' })).toBeVisible()
    await expect(page.getByText('Default', { exact: true }).first()).toBeVisible()

    await page.getByRole('button', { name: 'New workflow' }).click()
    await expect(page).toHaveURL(/\/settings\/workflows\/new$/)
    await page.getByLabel('Name').fill('Trade (e2e)')
    await page.getByLabel('Payment term (days)').fill('30')
    const year = new Date().getFullYear()
    await expect(page.getByTestId('workflow-next-number')).toHaveText(new RegExp(`^${year}-\\d{4,}$`))
    const format = page.getByLabel('Number format')
    await format.fill('TR{year}-')
    await expect(page.getByTestId('workflow-next-number')).toContainText('A number format has {number}')
    await page.getByRole('button', { name: '{number:4}' }).click()
    await expect(format).toHaveValue('TR{year}-{number:4}')
    await expect(page.getByTestId('workflow-next-number')).toHaveText(`TR${year}-0001`)
    await page.getByRole('region', { name: 'Payment text' }).getByRole('tab', { name: 'Dutch' }).click()
    const text = page.getByLabel('Payment text in Dutch')
    await text.fill('Betaal {amount} binnen 30 dagen met kenmerk ')
    await page.getByLabel('Insert', { exact: true }).selectOption('payment_reference')
    await expect(text).toHaveValue('Betaal {amount} binnen 30 dagen met kenmerk {payment_reference}')
    await expect(page.getByTestId('workflow-sample')).toContainText(/Betaal € [\d.,]+ binnen 30 dagen met kenmerk RF\d\d \d{4} 0001/)
    await page.screenshot({ path: 'e2e-screenshots/workflow-editor.png', fullPage: true })
    await page.getByRole('button', { name: 'Save' }).click()

    const row = page.getByTestId(/^workflow-/).filter({ hasText: 'Trade (e2e)' })
    await expect(row).toContainText('30 days to pay')
    await expect(row).toContainText('Numbers TR{year}-{number:4}')
    const saved = (await api<(Workflow & { payment_term_days: number; payment_texts: Record<string, string> })[]>(request, token, '/invoice-workflows', { method: 'GET' }))
      .find(w => w.name === 'Trade (e2e)')
    expect(saved).toMatchObject({ payment_term_days: 30, number_format: 'TR{year}-{number:4}', payment_texts: { nl: 'Betaal {amount} binnen 30 dagen met kenmerk {payment_reference}' } })
  })

  test('a workflow that reminds late invoices by itself, with a Dutch reminder of its own', async ({ page, request, token }) => {
    await page.goto('/settings/workflows/new')
    await page.getByLabel('Name').fill('Reminding (e2e)')
    const section = page.getByRole('region', { name: 'Payment reminders' })
    await section.getByLabel('Send payment reminders for late invoices by themselves').check()
    await section.getByLabel('First reminder, days after the due date').fill('3')
    await section.getByLabel('Reminders in all').fill('2')
    await section.getByRole('tab', { name: 'Dutch' }).click()
    await expect(section.getByLabel('Subject')).toHaveValue(/Herinnering/)
    const body = section.getByLabel('Text')
    await body.fill('Deze factuur is ')
    await section.getByLabel('Insert in the email').selectOption('days_overdue')
    await body.press('End')
    await body.pressSequentially(' dagen te laat; kenmerk {payment_reference}.')
    await expect(section.getByTestId('workflow-reminder-sample')).toContainText(/Deze factuur is 7 dagen te laat; kenmerk RF\d\d/)
    await section.screenshot({ path: 'e2e-screenshots/workflow-reminders.png' })
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByTestId(/^workflow-/).filter({ hasText: 'Reminding (e2e)' })).toBeVisible()

    const saved = (await api<(Workflow & { reminders: unknown; reminder_texts: unknown; reminder_subjects: unknown })[]>(request, token, '/invoice-workflows', { method: 'GET' }))
      .find(w => w.name === 'Reminding (e2e)')
    expect(saved).toMatchObject({ reminders: { on: true, first_after_days: 3, repeat_days: 14, max: 2 }, reminder_subjects: {},
      reminder_texts: { nl: 'Deze factuur is {days_overdue} dagen te laat; kenmerk {payment_reference}.' } })
  })

  test('a draft invoice shows its payment text, and follows another workflow', async ({ page, request, token }) => {
    const trade = await api<Workflow>(request, token, '/invoice-workflows', { method: 'POST', body: {
      name: 'Trade (e2e)', payment_term_days: 30, payment_texts: { en: 'Trade terms: pay {amount} by {due_date}.' } } })

    await page.goto('/invoices/new')
    const sheet = page.getByRole('article', { name: 'Invoice' })
    await page.getByLabel('Name', { exact: true }).fill('Jan Voorbeeld (e2e)')
    await sheet.getByLabel('Description 1').fill('Coffee beans')
    await sheet.getByLabel('Unit price 1').fill('10')
    await expect(page).toHaveURL(/\/invoices\/[0-9a-f-]{36}$/)
    drafts.push(page.url().split('/').pop()!)
    await sheet.getByLabel('Language', { exact: true }).selectOption('en')

    const payment = sheet.getByTestId('payment-text')
    await expect(payment).toContainText('Please pay', { timeout: 10000 })
    await expect(payment).toContainText(/mentioning RF\d\d /, { timeout: 10000 })
    await page.getByRole('combobox', { name: 'Workflow' }).selectOption({ label: 'Trade (e2e)' })
    // The amount is the invoice total: with or without VAT, by the shop's VAT set-up.
    await expect(payment).toContainText(/Trade terms: pay €\d+\.\d\d by \d\d-\d\d-\d{4}\./, { timeout: 10000 })
    await expect(sheet.getByRole('link', { name: 'Edit in workflow Trade (e2e)' })).toHaveAttribute('href', `/settings/workflows/${trade.id}`)
    await payment.scrollIntoViewIfNeeded()
    await page.screenshot({ path: 'e2e-screenshots/invoice-payment-text.png' })

    // The text shows before the draft is saved; read it once it is.
    await expect(page.getByTestId('save-status')).toHaveText('Draft saved', { timeout: 10000 })
    await expect.poll(async () => (await api<{ workflow_id: string | null }>(request, token, `/invoices/${drafts[0]}`, { method: 'GET' })).workflow_id).toBe(trade.id)
    const draft = await api<Inv & { workflow_id: string; payment_term_days: number }>(request, token, `/invoices/${drafts[0]}`, { method: 'GET' })
    expect(draft).toMatchObject({ workflow_id: trade.id, payment_term_days: 30 })
  })
})
