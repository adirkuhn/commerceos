import { randomUUID } from 'node:crypto'
import { test, expect, api, mintToken, API_BASE_URL, CONFIGURED } from './fixtures'

// Settings > Payment methods: each code the shop's orders carry, per
// channel, named and set to where its money goes. The tests work on a
// method of their own: an order paid by it is made first (a shop's real
// methods are left alone, and a new shop has none), and the method and the
// order are removed afterwards.
type Input = { channel: string; code: string; name: string; kind: string; account_id: string | null; not_paid_at_checkout: boolean }
type Method = Input & { title: string; order_count: number; saved: boolean }
type Methods = { methods: Method[]; accounts: { id: string; name: string; active: boolean }[] }

const CODE = 'e2e_voucher'
// The method the tests' own order is paid by.
const OWN = `e2e-pm-${randomUUID().slice(0, 8)}`
const input = (m: Input): Input => ({ channel: m.channel, code: m.code, name: m.name, kind: m.kind, account_id: m.account_id, not_paid_at_checkout: m.not_paid_at_checkout })

test.describe('payment methods', () => {
  // The tests change the one method: one after the other.
  test.describe.configure({ mode: 'serial' })
  let orderId = ''
  test.beforeAll(async ({ request }) => {
    if (!CONFIGURED) return
    const token = mintToken()
    const [warehouse] = await api<{ id: string }[]>(request, token, '/inventory/warehouses', { method: 'GET' })
    const made = await api<{ sales_order: { id: string } }>(request, token, '/sales-orders', { method: 'POST', body: {
      ...(warehouse ? { warehouse_id: warehouse.id } : {}), currency_code: 'EUR', occurred_at: new Date().toISOString(), status: 'on-hold',
      payment_method: OWN, payment_method_title: 'Payment test (e2e)',
      line_items: [{ free_line: true, name: 'Payment test (e2e)', quantity: 1, price_minor_units: 100 }],
    } })
    orderId = made.sales_order.id
  })
  test.afterAll(async ({ request }) => {
    if (!CONFIGURED) return
    const token = mintToken()
    if (orderId) await api(request, token, `/sales-orders/${orderId}`, { method: 'DELETE' }).catch(() => undefined)
    await api(request, token, '/payment-methods', { method: 'PUT', body: { methods: [], unset: [{ channel: 'manual', code: OWN }] } })
  })
  const own = (list: Methods) => list.methods.find(x => x.code === OWN)

  test('names a method and sets where its money goes, then undoes it', async ({ page, request, token }) => {
    const before = await api<Methods>(request, token, '/payment-methods', { method: 'GET' })
    const m = own(before)!
    expect(m, 'the order made for the test carries its method').toBeTruthy()
    try {
      await page.goto('/settings/payment-methods')
      await expect(page.getByRole('heading', { name: 'Payment methods' })).toBeVisible()

      const name = page.getByRole('textbox', { name: `Name for ${m.code}` })
      await name.fill('Renamed (e2e)')
      await name.press('Enter')
      await expect(page.getByRole('status')).toContainText('Saved.')

      // Where the money goes: not paid at checkout, or back to choose when it was.
      const where = page.getByRole('combobox', { name: 'Where the money of Renamed (e2e) goes' })
      const target = m.not_paid_at_checkout ? 'Needs mapping' : 'Not paid at checkout'
      await where.selectOption(m.not_paid_at_checkout ? '' : { label: 'Not paid at checkout' })
      await expect(page.getByRole('region', { name: target }).getByText(m.code, { exact: true })).toBeVisible()
      await page.screenshot({ path: 'e2e-screenshots/payment-methods.png', fullPage: true })

      await page.getByRole('button', { name: 'Undo' }).click()
      await expect(page.getByRole('region', { name: target }).getByText(m.code, { exact: true })).toHaveCount(0)
      const after = await api<Methods>(request, token, '/payment-methods', { method: 'GET' })
      expect(input(after.methods.find(x => x.channel === m.channel && x.code === m.code)!)).toEqual({ ...input(m), name: 'Renamed (e2e)' })
    } finally {
      await api(request, mintToken(), '/payment-methods', { method: 'PUT', body: { methods: [input(m)], unset: [] } })
    }
  })

  test('refuses what it should, and lets only owners and admins change methods', async ({ request, token }) => {
    const put = (body: unknown, as = token) => request.fetch(`${API_BASE_URL}/payment-methods`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${as}` }, data: body })
    const one = { channel: 'pos', code: CODE, name: '', kind: '', account_id: null, not_paid_at_checkout: false }

    expect((await put({ methods: [{ ...one, account_id: '00000000-0000-4000-8000-000000000000', not_paid_at_checkout: true }], unset: [] })).status()).toBe(422)
    expect((await put({ methods: [one, { ...one, code: CODE.toUpperCase() }], unset: [] })).status()).toBe(422)
    expect((await put({ methods: [{ ...one, channel: 'shop' }], unset: [] })).status()).toBe(400)
    expect((await put({ methods: [one], unset: [] }, mintToken('customer_staff'))).status()).toBe(403)
    expect((await request.fetch(`${API_BASE_URL}/payment-methods`, { headers: { Authorization: `Bearer ${mintToken('customer_staff')}` } })).status()).toBe(200)
  })

  test('shows a used method\'s last orders, each linked to the order', async ({ page, request, token }) => {
    const all = await api<Methods>(request, token, '/payment-methods', { method: 'GET' })
    const m = own(all)
    expect(m?.order_count).toBe(1)
    const one = await api<Method & { recent_orders: { id: string; number: string }[] }>(request, token,
      `/payment-method?${new URLSearchParams({ channel: m!.channel, code: m!.code.toUpperCase() })}`, { method: 'GET' })
    expect(one.recent_orders.length).toBe(Math.min(3, m!.order_count))

    await page.goto('/settings/payment-methods')
    const row = page.getByRole('listitem').filter({ has: page.getByText(m!.code, { exact: true }) }).first()
    await row.getByRole('button', { name: /orders?$/ }).click()
    const card = page.getByRole('dialog', { name: 'Last orders' })
    await expect(card.getByRole('link')).toHaveCount(one.recent_orders.length)
    await card.getByRole('link').first().click()
    await expect(page).toHaveURL(new RegExp(`/sales-orders/${one.recent_orders[0].id}$`))
  })

  test('drags a method onto another group, then undoes it', async ({ page, request, token }) => {
    const before = await api<Methods>(request, token, '/payment-methods', { method: 'GET' })
    const m = own(before)
    expect(m?.not_paid_at_checkout).toBe(false)
    try {
      await page.goto('/settings/payment-methods')
      const handle = page.getByTestId(`drag-${m!.channel}:${m!.code.toLowerCase()}`)
      await handle.hover()
      await page.mouse.down()
      await page.mouse.move(10, 10, { steps: 5 })
      const target = page.getByRole('region', { name: 'Not paid at checkout' })
      await target.hover()
      await page.mouse.up()

      await expect(target.getByText(m!.code, { exact: true })).toBeVisible()
      const moved = await api<Methods>(request, token, '/payment-methods', { method: 'GET' })
      expect(moved.methods.find(x => x.channel === m!.channel && x.code === m!.code)).toMatchObject({ account_id: null, not_paid_at_checkout: true })

      await page.getByRole('button', { name: 'Undo' }).click()
      await expect(target.getByText(m!.code, { exact: true })).toHaveCount(0)
    } finally {
      await api(request, mintToken(), '/payment-methods', { method: 'PUT', body: { methods: [input(m!)], unset: [] } })
    }
  })
})
