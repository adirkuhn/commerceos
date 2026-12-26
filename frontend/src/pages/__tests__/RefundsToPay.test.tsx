// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import RefundsToPay from '../RefundsToPay'
import type { RefundToPay, RefundToPayList } from '../../oms/types'
import { clearRulesCache } from '../../auth/useCanWrite'

vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../iam/api', () => ({ getMyPermissions: vi.fn(async () => ({ permissions: [] })) }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'tok', user: { user_id: 'u1', tenant_id: 't1', role: 'customer_owner', exp: 0, iat: 0 },
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))

const woo: RefundToPay = {
  refund: {
    id: 'r-1', sales_order_id: 'so-1', line_item_id: 'li-1', item_name: 'Product B', quantity: 1, amount_minor_units: 545,
    currency_code: 'EUR', state: 'open', reason: 'out of stock', reference: '', created_at: '2026-12-20T09:00:00Z',
    route: 'woocommerce', dispatch_state: 'failed', last_error: 'the gateway cannot refund', can_try_again: true, check_outcome: '',
  },
  order_number: '1001', ordered_at: '2026-12-19T09:00:00Z', customer_id: 'c-1', customer_name: 'Ada Example',
  payment_method: 'iDEAL', sales_channel_id: 'ch-1', sales_channel_name: 'Example shop', origin: 'woocommerce',
  shop_order_url: 'https://shop.example/wp-admin/admin.php?page=wc-orders&action=edit&id=1234',
}
const pos: RefundToPay = {
  ...woo, refund: { ...woo.refund, id: 'r-2', sales_order_id: 'so-2', item_name: 'Product C', quantity: 2, amount_minor_units: 1000,
    route: '', dispatch_state: 'by_hand', last_error: '', can_try_again: false },
  order_number: '1002', customer_id: null, customer_name: 'Bo Sample', payment_method: 'Cash', sales_channel_id: null,
  sales_channel_name: '', origin: 'pos', shop_order_url: '',
}

let rows: RefundToPay[] = []
let requests: string[] = []

function listOf(items: RefundToPay[]): RefundToPayList {
  return { refunds: items, total: items.length, by_state: { pending: 0, by_hand: 1, failed: 1, check_by_hand: 0 } }
}

beforeEach(() => {
  clearRulesCache()
  rows = [woo, pos]
  requests = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    requests.push(`${method} ${url.pathname}${url.search}`)
    let data: unknown = null
    if (url.pathname.endsWith('/sales-order-refunds')) data = listOf(rows)
    else if (url.pathname.endsWith('/sales-channels')) data = [{ id: 'ch-1', name: 'Example shop' }]
    else if (url.pathname.endsWith('/mark-paid')) {
      const parts = url.pathname.split('/')
      const id = parts[parts.length - 2]
      rows = rows.filter(r => r.refund.id !== id)
      data = { ...woo.refund, state: 'paid', dispatch_state: 'paid_by_hand' }
    }
    return { ok: true, status: 200, json: async () => ({ data, error: null }) }
  }))
})
afterEach(() => vi.unstubAllGlobals())

function Where() {
  const { search } = useLocation()
  return <div data-testid="where">{search}</div>
}

function renderAt(url = '/refunds-to-pay') {
  return render(<MemoryRouter initialEntries={[url]}><RefundsToPay /><Where /></MemoryRouter>)
}

describe('Refunds to pay', () => {
  it('lists every refund still to pay with its order, customer, payment and state', async () => {
    renderAt()
    const row = await screen.findByTestId('refund-r-1')
    expect(within(row).getByRole('link', { name: '#1001' })).toHaveAttribute('href', '/sales-orders/so-1')
    expect(within(row).getByRole('link', { name: 'Ada Example' })).toHaveAttribute('href', '/customers/c-1')
    expect(within(row).getByRole('link', { name: /Open in the shop/ })).toHaveAttribute('href', woo.shop_order_url)
    expect(row.textContent).toContain('€5.45')
    expect(row.textContent).toContain('iDEAL')
    expect(row.textContent).toContain('WooCommerce · Example shop')
    expect(row.textContent).toContain('Failed')
    expect(row.textContent).toContain('the gateway cannot refund')
    expect(row.textContent).not.toContain('woocommerce')

    const other = screen.getByTestId('refund-r-2')
    expect(other.textContent).toContain('2 × Product C')
    expect(other.textContent).toContain('By hand only')
    expect(within(other).queryByRole('link', { name: /Open in the shop/ })).toBeNull()
    expect(within(other).queryByRole('link', { name: 'Bo Sample' })).toBeNull()
    expect(screen.getByText('2 refunds to pay')).toBeInTheDocument()
  })

  it('keeps the filters in the URL and asks the API for them', async () => {
    renderAt()
    await screen.findByTestId('refund-r-1')

    fireEvent.click(screen.getByRole('button', { name: /^Failed/ }))
    await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('?state=failed'))
    fireEvent.change(screen.getByLabelText('Paid back through'), { target: { value: 'woocommerce' } })
    await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('?state=failed&route=woocommerce'))
    await screen.findByRole('option', { name: 'Example shop' })
    fireEvent.change(screen.getByLabelText('Sales channel'), { target: { value: 'ch-1' } })

    await waitFor(() => expect(requests.join('\n')).toContain('GET /api/v1/sales-order-refunds?state=failed&route=woocommerce&sales_channel_id=ch-1&page=1&per_page=50'))
    expect(screen.getByTestId('where').textContent).toBe('?state=failed&route=woocommerce&channel=ch-1')
  })

  it('reads the filters from the URL', async () => {
    renderAt('/refunds-to-pay?state=check_by_hand&route=none&page=2')
    await waitFor(() => expect(requests).toContain('GET /api/v1/sales-order-refunds?state=check_by_hand&route=none&page=2&per_page=50'))
    expect(screen.getByRole('button', { name: /^Check by hand/ })).toHaveAttribute('aria-pressed', 'true')
    expect((screen.getByLabelText('Paid back through') as HTMLSelectElement).value).toBe('none')
  })

  it('marks a refund as paid and it leaves the list', async () => {
    renderAt()
    const row = await screen.findByTestId('refund-r-1')
    fireEvent.click(within(row).getByRole('button', { name: 'Mark the refund for Product B as paid' }))
    const dialog = screen.getByRole('dialog', { name: 'Refund paid back' })
    fireEvent.change(within(dialog).getByLabelText('Reference (optional)'), { target: { value: 'bank-77' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Mark as paid' }))

    await waitFor(() => expect(screen.queryByTestId('refund-r-1')).toBeNull())
    expect(requests).toContain('POST /api/v1/sales-orders/so-1/refunds/r-1/mark-paid')
    expect(screen.getByTestId('refund-r-2')).toBeInTheDocument()
  })

  it('says when there is nothing to pay, and shows a failed load', async () => {
    rows = []
    renderAt()
    expect(await screen.findByText('No refunds to pay.')).toBeInTheDocument()

    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: false, status: 500, json: async () => ({ data: null, error: { code: 'INTERNAL', message: 'boom' } }) })))
    renderAt('/refunds-to-pay?state=failed')
    expect(await screen.findByRole('alert')).toHaveTextContent(/.+/)
  })
})
