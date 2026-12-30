// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { clearRulesCache } from '../../auth/useCanWrite'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import SalesOrders from '../SalesOrders'
import i18next from 'i18next'
import type { SalesOrder, SalesOrderDetail } from '../../oms/types'
import { AmountVisibilityProvider, maskMoney } from '../../format/amountVisibility'

const auth = vi.hoisted(() => ({ role: undefined as string | undefined, rules: [] as string[] }))
vi.mock('../../iam/api', () => ({
  getMyPermissions: vi.fn(async () => ({ permissions: auth.rules })),
}))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'test-token', user: auth.role ? { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 } : null,
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))

vi.mock('../../oms/api', () => ({
  listSalesOrders: vi.fn(),
  getSalesOrder: vi.fn(),
  listSalesOrderActivities: vi.fn(),
  createSalesOrder: vi.fn(),
  editSalesOrder: vi.fn(),
  updateSalesOrder: vi.fn(),
  deleteSalesOrder: vi.fn(),
  bulkUpdateSalesOrders: vi.fn(),
  salesOrderPdf: vi.fn(),
  sendSalesOrder: vi.fn(),
  setSalesOrderLayout: vi.fn(),
  salesOrderEmail: vi.fn(async () => ({ to: ['jan@example.com'], subject: 'Order confirmation 1001 from Example Shop B.V.', body: 'Dear Jan,', language: 'en' })),
  listSalesOrderSends: vi.fn(async () => []),
  cancelSalesOrderSend: vi.fn(),
  bulkSendSalesOrders: vi.fn(),
  bulkSalesOrderPdfs: vi.fn(),
}))

vi.mock('../../newsletter/download', () => ({ downloadBlob: vi.fn() }))

vi.mock('../../inventory/api', () => ({
  listWarehouses: vi.fn(),
}))

vi.mock('../../pms/api', () => ({
  listProducts: vi.fn(),
  getProduct: vi.fn(),
}))

vi.mock('../../settings/api', () => ({
  getTenantSettings: vi.fn(),
  updateTenantSettings: vi.fn(),
}))

vi.mock('../../settings/company/api', async importOriginal => ({
  ...await importOriginal<typeof import('../../settings/company/api')>(),
  getCompanyProfile: vi.fn().mockRejectedValue(new Error('no company profile in tests')),
}))

vi.mock('../../integrations/api', () => ({
  listConnections: vi.fn(),
}))

vi.mock('../../shipping/api', () => ({
  listShippingConnections: vi.fn(),
  exportMyParcelOrder: vi.fn(),
  createShipment: vi.fn(),
  getShippingSettings: vi.fn(),
  getShipmentLabel: vi.fn(),
  listShipmentsForOrder: vi.fn(),
  listShipmentTrackingEvents: vi.fn(),
  listShipmentCarrierEvents: vi.fn(),
  refreshShipmentTracking: vi.fn(),
  cancelShipment: vi.fn(),
}))

vi.mock('../../pricelist/api', () => ({ listPriceList: vi.fn(async () => ({ rows: [], total: 0, pricesIncludeTax: true })), setAutomaticCostPrice: vi.fn() }))
vi.mock('../../customers/api', () => ({ createCustomer: vi.fn(), getCustomer: vi.fn(), listContactPersons: vi.fn().mockResolvedValue([]), listContactChanges: vi.fn().mockResolvedValue([]), listEmailChanges: vi.fn().mockResolvedValue([]), getEmailChange: vi.fn(), setContactPreference: vi.fn() }))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn() }))
vi.mock('../../search/api', () => ({ globalSearch: vi.fn(async () => ({
  products: [], suppliers: [], sales_orders: [], customers: [{ id: 'cust-2', display_name: 'Example Shop B.V.', first_name: '', last_name: '', email: 'shop@example.com' }],
})) }))
// Draft orders, kept in memory.
const draftStore = vi.hoisted(() => ({ drafts: {} as Record<string, { id: string; content: Record<string, unknown> }>, next: 1 }))
vi.mock('../../oms/drafts/draftsApi', () => ({
  listOrderDrafts: vi.fn(async () => Object.values(draftStore.drafts).map(d => ({
    id: d.id, customer_name: ((d.content.billing as { company?: string } | undefined)?.company) ?? '', currency_code: (d.content.currency_code as string) ?? '',
    total_minor_units: (d.content.total_minor_units as number) ?? 0, line_count: ((d.content.line_items as unknown[]) ?? []).length,
    created_at: '2026-11-27T09:00:00Z', updated_at: '2026-11-27T09:00:00Z',
  }))),
  getOrderDraft: vi.fn(async (_t: string, id: string) => ({ ...draftStore.drafts[id], customer_name: '', currency_code: '', total_minor_units: 0, line_count: 0, created_at: '', updated_at: '' })),
  createOrderDraft: vi.fn(async (_t: string, content: Record<string, unknown>) => {
    const d = { id: `draft-${draftStore.next++}`, content }
    draftStore.drafts[d.id] = d
    return d
  }),
  updateOrderDraft: vi.fn(async (_t: string, id: string, content: Record<string, unknown>) => {
    draftStore.drafts[id] = { id, content }
    return draftStore.drafts[id]
  }),
  deleteOrderDraft: vi.fn(async (_t: string, id: string) => { delete draftStore.drafts[id] }),
}))

vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
// The order's / customer's Messages card (SentMessagesCard).
vi.mock('../../messagecenter/api', () => ({
  listSentEmails: vi.fn(async () => ({ items: [], total: 0, page: 1, per_page: 10 })),
  exportSentEmails: vi.fn(),
  eraseSentEmails: vi.fn(),
}))
vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setInvoiceSender: vi.fn(), setQuoteSender: vi.fn(), setSalesOrderSender: vi.fn(), setWorkflowSender: vi.fn() }))
import * as omsApi from '../../oms/api'
import * as draftsApi from '../../oms/drafts/draftsApi'
import * as layoutsApi from '../../layouts/api'
import * as inventoryApi from '../../inventory/api'
import * as pmsApi from '../../pms/api'
import * as tenantSettingsApi from '../../settings/api'
import * as bookkeepingApi from '../../bookkeeping/api'
import type { VatCode } from '../../bookkeeping/types'

const salesCode = (rate_basis_points: number, is_default: boolean): VatCode =>
  ({ id: 'code-1', key: '', name: `${rate_basis_points / 100}% btw`, kind: 'sales', rate_basis_points, boxes: [], active: true, position: 0, is_default })
import * as priceListApi from '../../pricelist/api'
import * as customersApi from '../../customers/api'
import * as integrationsApi from '../../integrations/api'
import * as shippingApi from '../../shipping/api'
import { acceptConfirm, dismissConfirm } from '../../test/confirm'
import { CodedApiError } from '../../api/codedApiError'
import { shippingConnectionsOf } from '../../test/shippingConnections'

function warehouse(overrides: Record<string, unknown> = {}) {
  return {
    id: 'wh-1', tenant_id: 'tenant-1', name: 'Main Warehouse',
    address1: '', address2: '', city: '', province: '', zip: '', country: '', phone: '', active: true,
    created_at: '', updated_at: '',
    ...overrides,
  }
}

function salesOrder(overrides: Partial<SalesOrder> = {}): SalesOrder {
  return {
    id: 'so-1', tenant_id: 'tenant-1', source: 'pos', external_order_id: 'ext-1', payment_status: 'paid',
    number: '1001', order_key: 'wc_order_abc', status: 'completed', currency_code: 'USD',
    discount_total_minor_units: 0, shipping_total_minor_units: 0, tax_total_minor_units: 0,
    total_minor_units: 5000, occurred_at: '2026-08-10T12:00:00Z', created_at: '2026-08-10T12:00:00Z',
    billing: { first_name: 'Jane', last_name: 'Doe', email: 'jane@example.com' },
    ...overrides,
  }
}

function detail(overrides: Partial<SalesOrderDetail> = {}): SalesOrderDetail {
  return {
    sales_order: salesOrder(),
    line_items: [{
      id: 'li-1', sku_id: 'sku-1', name: 'Blue Widget', sku_code: 'WID-BLU', barcode: '5601049213991',
      quantity: 2, price_minor_units: 2000, subtotal_minor_units: 4000, subtotal_tax_minor_units: 0,
      total_minor_units: 4000, total_tax_minor_units: 0,
    }],
    ...overrides,
  }
}

beforeEach(() => {
  auth.role = undefined
  auth.rules = []
  clearRulesCache()
  draftStore.drafts = {}
  draftStore.next = 1
  vi.clearAllMocks()
  vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [], total: 0 })
  vi.mocked(inventoryApi.listWarehouses).mockResolvedValue([warehouse()])
  vi.mocked(pmsApi.listProducts).mockResolvedValue({ products: [], total: 0 })
  vi.mocked(tenantSettingsApi.getTenantSettings).mockResolvedValue({
    tenant_id: 'tenant-1', default_currency: 'USD', timezone: '', date_format: '', language: '',
    prices_include_tax: true, default_tax_country: '', inventory_sync_rules_enabled: false, batch_expiry_threshold_days: 0, default_target_markup_basis_points: 0, updated_at: '',
  })
  vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([])
  vi.mocked(omsApi.bulkUpdateSalesOrders).mockResolvedValue({ updated: [], failed: [] })
  vi.mocked(omsApi.listSalesOrderActivities).mockResolvedValue({ activities: [] })
  vi.mocked(integrationsApi.listConnections).mockResolvedValue([])
  vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([]))
  vi.mocked(shippingApi.getShippingSettings).mockResolvedValue({ settings: null, carrier_overrides: [] })
  vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([])
  vi.mocked(shippingApi.listShipmentTrackingEvents).mockResolvedValue([])
  vi.mocked(shippingApi.listShipmentCarrierEvents).mockResolvedValue([])
  // openLabel.ts's blob->new-tab flow -- jsdom has no real implementation.
  URL.createObjectURL = vi.fn(() => 'blob:mock-url')
})

// Stands in for CommandPalette's openRecord: a `navigate()` call to a
// per-record URL fired while SalesOrders is already mounted, without
// SalesOrders itself remounting -- exactly the reported bug's trigger.
function NavigateToOrderButton({ id }: { id: string }) {
  const navigate = useNavigate()
  return <button onClick={() => navigate(`/sales-orders/${id}`)}>simulate search result click</button>
}

function shipment(overrides: Partial<import('../../shipping/types').Shipment> = {}): import('../../shipping/types').Shipment {
  return {
    id: 'ship-1', sales_order_id: 'so-1', connection_id: 'conn-mp-1', carrier: 1, barcode: '3SMYPA1',
    status: 1, status_main: 'registered', label_format: 'pdf',
    recipient: { person: 'Jane Doe', street: 'Damrak', city: 'Amsterdam', cc: 'NL' },
    created_at: '2026-08-23T00:00:00Z',
    ...overrides,
  }
}

describe('Sales orders list', () => {
  it('offers a read-only user holding the rule a new order', async () => {
    auth.role = 'customer_user'
    auth.rules = ['oms.sales_orders.create']
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    expect(await screen.findByRole('button', { name: 'New sales order' })).toBeInTheDocument()
  })

  it('offers a read-only user no new order', async () => {
    auth.role = 'customer_user'
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    expect(await screen.findByText('No sales orders yet')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New sales order' })).not.toBeInTheDocument()
  })

  it('shows an empty state when there are no sales orders', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)

    expect(await screen.findByText('No sales orders yet')).toBeInTheDocument()
  })

  it('lists sales orders with customer, status, and total', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)

    expect(await screen.findByText('#1001')).toBeInTheDocument()
    expect(screen.getByText('Jane Doe')).toBeInTheDocument()
    expect(screen.getByText('Completed', { selector: 'span.rounded-sm' })).toBeInTheDocument()
    expect(screen.getByText('$50.00')).toBeInTheDocument()
  })

  it('hides order totals while amounts are hidden; revealing one does not open the order', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<AmountVisibilityProvider><MemoryRouter><SalesOrders /></MemoryRouter></AmountVisibilityProvider>)

    expect(await screen.findByText('#1001')).toBeInTheDocument()
    expect(screen.queryByText('$50.00')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show amount' }))
    expect(screen.getByText('$50.00')).toBeInTheDocument()
    expect(omsApi.getSalesOrder).not.toHaveBeenCalled()
  })

  it('shows a fulfilled/unfulfilled badge per order', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({
      salesOrders: [salesOrder({ id: 'so-1', number: '1001', fulfilled: true }), salesOrder({ id: 'so-2', number: '1002', fulfilled: false })],
      total: 2,
    })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    expect(screen.getByText('Fulfilled')).toBeInTheDocument()
    expect(screen.getByText('Unfulfilled')).toBeInTheDocument()
  })

  it('shows whether each order is paid', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({
      salesOrders: [
        salesOrder({ id: 'so-1', number: '1001', payment_status: 'paid' }),
        salesOrder({ id: 'so-2', number: '1002', status: 'pending', payment_status: 'awaiting_payment' }),
      ],
      total: 2,
    })
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)

    expect(await screen.findByText('Paid')).toBeInTheDocument()
    const unpaidRow = screen.getByText('#1002').closest('tr') as HTMLElement
    expect(within(unpaidRow).getByText('Awaiting payment')).toBeInTheDocument()
  })

  it('paginates using the server page param', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 25 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    expect(screen.getByText('Page 1 of 2')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))

    expect(omsApi.listSalesOrders).toHaveBeenCalledWith('test-token', { page: 2, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [] })
  })

  it('defaults to sorting by date, most recent first', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    expect(omsApi.listSalesOrders).toHaveBeenCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [] })
  })

  it('clicking a column header sorts by that field', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    await userEvent.click(screen.getByRole('columnheader', { name: /Total/ }))

    expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'total', sortDir: 'desc', status: [], source: [] })
  })

  it('clicking the active column header again flips the direction', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    await userEvent.click(screen.getByRole('columnheader', { name: 'Order' }))

    expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'asc', status: [], source: [] })
  })

  it('changing sort resets back to page 1', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 25 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 2, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [] }))

    await userEvent.click(screen.getByRole('columnheader', { name: /Customer/ }))

    expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'customer', sortDir: 'desc', status: [], source: [] })
  })

  it('clicking a channel filter button narrows to that source and resets to page 1', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 25 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 2, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [] }))

    await userEvent.click(screen.getByRole('button', { name: 'WOO' }))

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: ['woocommerce'] }))
  })

  it('clicking multiple channel filter buttons combines them, and clicking again removes one', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    await userEvent.click(screen.getByRole('button', { name: 'POS' }))
    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: ['pos'] }))

    await userEvent.click(screen.getByRole('button', { name: 'Manual' }))
    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: ['pos', 'manual'] }))

    await userEvent.click(screen.getByRole('button', { name: 'POS' }))
    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: ['manual'] }))
  })

  it('filters storefront orders by their own channel button', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    await userEvent.click(screen.getByRole('button', { name: 'Storefront' }))
    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', { page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: ['internal'] }))
  })

  it('renders all the channel filter buttons, none active by default', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    for (const label of ['POS', 'WOO', 'Bol', 'Manual', 'Storefront', 'WhatsApp']) {
      const button = screen.getByRole('button', { name: label })
      expect(button).toHaveAttribute('aria-pressed', 'false')
    }
  })

  it('clicking a status filter button narrows the list by that status', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    await userEvent.click(screen.getByRole('button', { name: 'Shipped' }))

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: ['shipped'], source: [],
    }))
  })

  it('picking a fulfillment substatus narrows the list by fulfilled', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    await userEvent.selectOptions(screen.getByLabelText('Filter by fulfilled substatus'), 'true')

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [], fulfilled: true,
    }))

    await userEvent.selectOptions(screen.getByLabelText('Filter by fulfilled substatus'), 'false')

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [], fulfilled: false,
    }))
  })

  it('status and fulfillment substatus filters combine', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    await userEvent.click(screen.getByRole('button', { name: 'Processing' }))
    await userEvent.selectOptions(screen.getByLabelText('Filter by fulfilled substatus'), 'false')

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: ['processing'], source: [], fulfilled: false,
    }))
  })

  it('restores filters/sort/page from the URL on load, so a refresh keeps them', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(
      <MemoryRouter initialEntries={['/sales-orders?source=pos&status=shipped&fulfilled=true&sort_by=total&sort_dir=asc&page=2']}>
        <SalesOrders />
      </MemoryRouter>,
    )
    await screen.findByText('#1001')

    expect(omsApi.listSalesOrders).toHaveBeenCalledWith('test-token', {
      page: 2, perPage: 20, sortBy: 'total', sortDir: 'asc', status: ['shipped'], source: ['pos'], fulfilled: true,
    })
    expect(screen.getByRole('button', { name: 'POS' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: 'Shipped' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByLabelText('Filter by fulfilled substatus')).toHaveValue('true')
  })

  // Reported: the Customer detail page's "Orders" stat should link here and
  // show that customer's own orders, newest first -- not a manual filter
  // button, arrives purely via ?customer_id= on the URL (see Customers.tsx).
  it('filters to one customer via ?customer_id= and shows a clearable chip for it', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(
      <MemoryRouter initialEntries={['/sales-orders?customer_id=cust-1']}>
        <SalesOrders />
      </MemoryRouter>,
    )
    await screen.findByText('#1001')

    expect(omsApi.listSalesOrders).toHaveBeenCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [], customerId: 'cust-1',
    })
    expect(screen.getByText('Filtered to one customer')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Clear customer filter' }))

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [],
    }))
    expect(screen.queryByText('Filtered to one customer')).not.toBeInTheDocument()
  })

  // The Today page's "orders to ship today" View button lands here with
  // ?ship_due=true -- a clearable chip, like the customer filter.
  it('filters to orders due to ship today via ?ship_due=true and shows a clearable chip', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(
      <MemoryRouter initialEntries={['/sales-orders?ship_due=true']}>
        <SalesOrders />
      </MemoryRouter>,
    )
    await screen.findByText('#1001')

    expect(omsApi.listSalesOrders).toHaveBeenCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [], shipDue: true,
    })
    expect(screen.getByText('Due to ship today')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Clear ship-today filter' }))

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [],
    }))
    expect(vi.mocked(omsApi.listSalesOrders).mock.lastCall?.[1]?.shipDue).toBeUndefined()
    expect(screen.queryByText('Due to ship today')).not.toBeInTheDocument()
  })

  // #295: "Refund to pay" narrows to orders still owing a refund; it is
  // kept in the URL (?refund=open) and each such row says how much.
  it('filters to orders with a refund to pay and shows what each still owes back', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({ open_refund_minor_units: 545 })], total: 1 })

    render(
      <MemoryRouter initialEntries={['/sales-orders?refund=open']}>
        <SalesOrders />
      </MemoryRouter>,
    )
    await screen.findByText('#1001')

    expect(omsApi.listSalesOrders).toHaveBeenCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [], refund: 'open',
    })
    const toggle = screen.getByRole('button', { name: 'Refund to pay' })
    expect(toggle).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByText(/Refund to pay:/).textContent).toContain('$5.45')

    await userEvent.click(toggle)

    await waitFor(() => expect(vi.mocked(omsApi.listSalesOrders).mock.lastCall?.[1]?.refund).toBeUndefined())
    expect(screen.getByRole('button', { name: 'Refund to pay' })).toHaveAttribute('aria-pressed', 'false')
  })

  // An own-delivery order shows its booked day + time range in the row.
  it('marks an order the shop delivers itself with its booked day and time range', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [
      salesOrder({ local_delivery: { date: '2026-12-12', slot_start: '09:00', slot_end: '22:00', presence_confirmed_at: null } }),
      salesOrder({ id: 'so-2', number: '1002' }),
    ], total: 2 })

    render(<MemoryRouter initialEntries={['/sales-orders']}><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1002')

    expect(screen.getAllByText(/^Own delivery/)).toHaveLength(1)
    expect(screen.getByText('Own delivery: Sat, Dec 12, 09:00–22:00')).toBeInTheDocument()
  })

  // ?delivery_day= narrows to one booked delivery day; picking or clearing
  // the day keeps it in the URL like every other filter.
  it('filters to one delivery day from the URL and clears it', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter initialEntries={['/sales-orders?delivery_day=2026-12-12']}><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    expect(omsApi.listSalesOrders).toHaveBeenCalledWith('test-token', expect.objectContaining({ deliveryFrom: '2026-12-12', deliveryTo: '2026-12-12' }))
    expect(screen.getByLabelText('Delivery day')).toHaveValue('2026-12-12')

    await userEvent.click(screen.getByRole('button', { name: 'Clear delivery day' }))

    await waitFor(() => expect(vi.mocked(omsApi.listSalesOrders).mock.lastCall?.[1]?.deliveryFrom).toBeUndefined())
    expect(screen.getByLabelText('Delivery day')).toHaveValue('')
  })

  it('picking a delivery day filters to it', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter initialEntries={['/sales-orders']}><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    fireEvent.change(screen.getByLabelText('Delivery day'), { target: { value: '2026-12-19' } })

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', expect.objectContaining({ deliveryFrom: '2026-12-19', deliveryTo: '2026-12-19', page: 1 })))
  })

  it('does not show the customer chip or Clear filters when no customer filter is active', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    expect(screen.queryByText('Filtered to one customer')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Clear filters' })).not.toBeInTheDocument()
  })

  it('shows a Clear filters button only when a filter is active, and it clears everything', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    expect(screen.queryByRole('button', { name: 'Clear filters' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'POS' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Clear filters' }))

    await waitFor(() => expect(omsApi.listSalesOrders).toHaveBeenLastCalledWith('test-token', {
      page: 1, perPage: 20, sortBy: 'occurred_at', sortDir: 'desc', status: [], source: [],
    }))
    expect(screen.getByRole('button', { name: 'POS' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByRole('button', { name: 'Clear filters' })).not.toBeInTheDocument()
  })
})

describe('Sales orders bulk actions', () => {
  it('selecting a row reveals the bulk action bar, applying calls the API for the selected ids after confirmation', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({
      salesOrders: [salesOrder({ id: 'so-1', number: '1001' }), salesOrder({ id: 'so-2', number: '1002' })], total: 2,
    })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')

    expect(screen.queryByText('2 selected')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select order #1001' }))
    expect(screen.getByText('1 selected')).toBeInTheDocument()

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Bulk change status' }), 'processing')
    await userEvent.click(screen.getByRole('button', { name: 'Apply' }))
    expect(await screen.findByRole('alertdialog', { name: 'Apply this change to 1 order?' })).toBeInTheDocument()
    await acceptConfirm()

    await waitFor(() => expect(omsApi.bulkUpdateSalesOrders).toHaveBeenCalledWith('test-token', {
      orderIds: ['so-1'], status: 'processing', fulfilled: undefined,
    }))
    // selection clears and the bar disappears after a successful apply
    await waitFor(() => expect(screen.queryByText('1 selected')).not.toBeInTheDocument())
  })

  it('does not apply when the confirm dialog is dismissed', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({ id: 'so-1', number: '1001' })], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select order #1001' }))
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Bulk change fulfilled' }), 'true')
    await userEvent.click(screen.getByRole('button', { name: 'Apply' }))

    await dismissConfirm()
    expect(omsApi.bulkUpdateSalesOrders).not.toHaveBeenCalled()
  })

  it('selecting a row does not open the order detail page', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({ id: 'so-1', number: '1001' })], total: 1 })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select order #1001' }))

    expect(omsApi.getSalesOrder).not.toHaveBeenCalled()
  })

  it('the select-all checkbox selects every order on the current page', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({
      salesOrders: [salesOrder({ id: 'so-1', number: '1001' }), salesOrder({ id: 'so-2', number: '1002' })], total: 2,
    })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select all orders on this page' }))

    expect(screen.getByText('2 selected')).toBeInTheDocument()
  })

  it('reports partial failures without discarding the successful updates', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({ id: 'so-1', number: '1001' })], total: 1 })
    vi.mocked(omsApi.bulkUpdateSalesOrders).mockResolvedValue({ updated: [], failed: [{ orderId: 'so-1', error: 'sales order not found' }] })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select order #1001' }))
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Bulk change status' }), 'cancelled')
    await userEvent.click(screen.getByRole('button', { name: 'Apply' }))

    await acceptConfirm()
    expect(await screen.findByText(/sales order not found/)).toBeInTheDocument()
  })
})

describe('Sales order detail page', () => {
  it('opens the detail page and shows line items when clicking a row', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('Blue Widget')).toBeInTheDocument()
    expect(screen.getByText('WID-BLU')).toBeInTheDocument()
    expect(screen.getByText('5601049213991')).toBeInTheDocument()
    expect(omsApi.getSalesOrder).toHaveBeenCalledWith('test-token', 'so-1')
  })

  it('hides line prices and order totals while amounts are hidden', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<AmountVisibilityProvider><MemoryRouter><SalesOrders /></MemoryRouter></AmountVisibilityProvider>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('Blue Widget')).toBeInTheDocument()
    expect(screen.queryByText('$20.00')).not.toBeInTheDocument()
    expect(screen.queryByText('$40.00')).not.toBeInTheDocument()
    expect(screen.queryByText('$50.00')).not.toBeInTheDocument()
    expect(screen.getAllByText(maskMoney('USD')).length).toBeGreaterThanOrEqual(3)
  })

  it('shows the sold expiry date reported by WooCommerce when a line item has one', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      line_items: [{
        id: 'li-1', sku_id: 'sku-1', name: 'Blue Widget', sku_code: 'WID-BLU', barcode: '5601049213991',
        quantity: 2, price_minor_units: 2000, subtotal_minor_units: 4000, subtotal_tax_minor_units: 0,
        total_minor_units: 4000, total_tax_minor_units: 0, sold_expiry_date: '2027-06-12',
      }],
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText(/Sold exp\./)).toBeInTheDocument()
  })

  it('shows no expiry line when the line item has none (the normal case)', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    await screen.findByText('Blue Widget')
    expect(screen.queryByText(/Sold exp\./)).not.toBeInTheDocument()
  })

  it('shows the ship-by date when the order has one, in the tenant date format', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({ ship_by_date: '2026-10-14' }) }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('Ship by')).toBeInTheDocument()
    expect(screen.getByText('14/10/2026')).toBeInTheDocument()
  })

  it('shows no ship-by line when the order has no deadline', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    await screen.findByText('Blue Widget')
    expect(screen.queryByText('Ship by')).not.toBeInTheDocument()
  })

  it('links the customer name to their customer page when the order has a customer_id', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ customer_id: 'cust-1', billing: { first_name: 'Jane', last_name: 'Doe', email: 'jane@example.com' } }),
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByRole('link', { name: 'Jane Doe' })).toHaveAttribute('href', '/customers/cust-1')
  })

  it('shows the customer name as plain text for a guest order with no customer_id', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ customer_id: null, billing: { first_name: 'Jane', last_name: 'Doe', email: 'jane@example.com' } }),
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    await screen.findByText('Blue Widget')
    expect(screen.queryByRole('link', { name: 'Jane Doe' })).not.toBeInTheDocument()
    expect(screen.getAllByText('Jane Doe').length).toBeGreaterThan(0)
  })

  it('has no customer box: the quote link and ship-by sit in the header, the email in Bill to', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ customer_id: 'cust-1', quote_id: 'q-1', ship_by_date: '2026-10-14', billing: { first_name: 'Jan', last_name: 'Voorbeeld', email: 'jan@example.com' } }),
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByRole('link', { name: /from quote/i })).toHaveAttribute('href', '/quotes/q-1')
    expect(screen.queryByRole('heading', { name: 'Customer' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit customer' })).not.toBeInTheDocument()
    const billTo = screen.getByRole('region', { name: 'Bill to' })
    expect(within(billTo).getByRole('link', { name: 'Jan Voorbeeld' })).toHaveAttribute('href', '/customers/cust-1')
    expect(within(billTo).getByText('jan@example.com')).toBeInTheDocument()
  })

  it('changes the customer from Bill to: the pick is saved with its addresses', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ customer_id: 'cust-1', billing: { first_name: 'Jan', last_name: 'Voorbeeld' } }),
    }))
    vi.mocked(customersApi.getCustomer).mockResolvedValue({ id: 'cust-2', billing: { company: 'Example Shop B.V.', city: 'Rotterdam' } } as Awaited<ReturnType<typeof customersApi.getCustomer>>)
    vi.mocked(omsApi.updateSalesOrder).mockResolvedValue(salesOrder({ customer_id: 'cust-2', billing: { company: 'Example Shop B.V.', city: 'Rotterdam' } }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    const billTo = await screen.findByRole('region', { name: 'Bill to' })
    await userEvent.click(within(billTo).getByRole('button', { name: 'Change' }))
    await userEvent.type(within(billTo).getByRole('textbox', { name: 'Customer' }), 'exa')
    await userEvent.click(await within(billTo).findByRole('button', { name: /Example Shop B\.V\./ }))

    await waitFor(() => expect(omsApi.updateSalesOrder).toHaveBeenCalledWith('test-token', 'so-1', { customer_id: 'cust-2', billing: { company: 'Example Shop B.V.', city: 'Rotterdam' } }))
    await waitFor(() => expect(within(screen.getByRole('region', { name: 'Bill to' })).queryByRole('textbox', { name: 'Customer' })).not.toBeInTheDocument())
  })

  it('shows "No notes" when the order has no customer note', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({ customer_note: '' }) }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('No notes')).toBeInTheDocument()
  })

  it('editing the note saves it via update and shows the new text', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValueOnce(detail({ sales_order: salesOrder({ customer_note: '' }) }))
    vi.mocked(omsApi.updateSalesOrder).mockResolvedValue(salesOrder({ customer_note: 'Call before delivery' }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('No notes')

    vi.mocked(omsApi.getSalesOrder).mockResolvedValueOnce(detail({ sales_order: salesOrder({ customer_note: 'Call before delivery' }) }))
    await userEvent.click(screen.getByRole('button', { name: 'Edit notes' }))
    await userEvent.type(screen.getByLabelText('Notes'), 'Call before delivery')
    await userEvent.click(screen.getByRole('button', { name: 'Save note' }))

    await waitFor(() => expect(omsApi.updateSalesOrder).toHaveBeenCalledWith('test-token', 'so-1', { customer_note: 'Call before delivery' }))
    // On the sheet and in the notes card beside it.
    await waitFor(() => expect(screen.getAllByText('Call before delivery')).toHaveLength(2))
  })

  it('Cancel discards the note draft without saving', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({ customer_note: 'Original note' }) }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findAllByText('Original note')

    await userEvent.click(screen.getByRole('button', { name: 'Edit notes' }))
    await userEvent.clear(screen.getByLabelText('Notes'))
    await userEvent.type(screen.getByLabelText('Notes'), 'Discarded draft')
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(omsApi.updateSalesOrder).not.toHaveBeenCalled()
    expect(screen.getAllByText('Original note')).toHaveLength(2)
  })

  // Reported bug: clicking a sales-order result in global search did
  // nothing when already on the Sales Orders page. Root cause: selectedId
  // was `useState(() => searchParams.get('id'))` -- a lazy initializer that
  // only runs on mount. CommandPalette's navigate('/sales-orders?id=...')
  // doesn't remount this page (same route, just a query-string change), so
  // the initializer never re-ran and the detail view never opened. Fixed by
  // reading the id from location.pathname on every render instead.
  it('opens order detail when navigated to its URL while already mounted on the list (search result click)', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({ id: 'so-1', number: '22455' })], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({ id: 'so-1', number: '22455' }) }))

    render(
      <MemoryRouter initialEntries={['/sales-orders']}>
        <NavigateToOrderButton id="so-1" />
        <SalesOrders />
      </MemoryRouter>,
    )
    await screen.findByText('#22455')

    await userEvent.click(screen.getByText('simulate search result click'))

    expect(await screen.findByText('Blue Widget')).toBeInTheDocument()
    expect(omsApi.getSalesOrder).toHaveBeenCalledWith('test-token', 'so-1')
  })

  it('shows the order activity log when it has entries', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(omsApi.listSalesOrderActivities).mockResolvedValue({
      activities: [{
        id: 'a-1', sales_order_id: 'so-1', user_id: 'user-1', activity_type: 'myparcel_shipment_created',
        summary: 'Shipment created via MyParcel', metadata: {}, created_at: '2026-08-26T00:00:00Z',
      }],
    })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('Shipment created via MyParcel')).toBeInTheDocument()
    expect(screen.getByText('Timeline')).toBeInTheDocument()
  })

  it('does not show Create label when no shipping connection exists', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    expect(screen.queryByRole('button', { name: 'Create label' })).not.toBeInTheDocument()
  })

  it('offers to reprint instead of creating a new label when a shipment already exists for the order', async () => {
    vi.mocked(integrationsApi.listConnections).mockResolvedValue([
      { id: 'conn-mp-1', provider: 'myparcel', store_url: '', status: 'connected', created_at: '2026-08-01T00:00:00Z' },
    ])
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([{ id: 'conn-mp-1', provider: 'myparcel' }]))
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([{
      id: 'ship-existing', sales_order_id: 'so-1', connection_id: 'conn-mp-1', carrier: 1, barcode: '3SMYPA9',
      status: 1, status_main: 'registered', label_format: 'pdf',
      recipient: { person: 'Jane Doe', street: 'Damrak', city: 'Amsterdam', cc: 'NL' },
      created_at: '2026-08-23T00:00:00Z',
    }])
    vi.mocked(shippingApi.getShipmentLabel).mockResolvedValue(new Blob(['%PDF-fake'], { type: 'application/pdf' }))
    const fakeTab = { close: vi.fn(), location: { href: '' } } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(fakeTab)

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.click(screen.getByRole('button', { name: 'Create label' }))
    expect(await screen.findByText('Label already exists')).toBeInTheDocument()
    expect(screen.queryByText('Confirm shipping address')).not.toBeInTheDocument()
    expect(shippingApi.exportMyParcelOrder).not.toHaveBeenCalled()
    expect(shippingApi.createShipment).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: /Download & print again/ }))
    expect(await screen.findByText('Label opened in a new tab')).toBeInTheDocument()
    expect(fakeTab.location.href).toBe('blob:mock-url')
    expect(shippingApi.createShipment).not.toHaveBeenCalled()
  })

  it('shows a Shipments section with each shipment\'s tracking timeline', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment()])
    vi.mocked(shippingApi.listShipmentTrackingEvents).mockResolvedValue([
      { id: 'evt-1', shipment_id: 'ship-1', status: 3, status_main: 'enroute', status_label: 'Enroute - handed to carrier', source: 'webhook', occurred_at: '2026-08-24T10:00:00Z' },
    ])

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    expect(await screen.findByText('Shipments')).toBeInTheDocument()
    expect(screen.getByText('PostNL')).toBeInTheDocument()
    expect(screen.getByText('3SMYPA1', { exact: false })).toBeInTheDocument()
    expect(screen.getByText('Enroute - handed to carrier')).toBeInTheDocument()
    expect(shippingApi.listShipmentTrackingEvents).toHaveBeenCalledWith('test-token', 'ship-1')
  })

  it('links the barcode to the carrier tracking page when tracking_url is set', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([
      shipment({ tracking_url: 'https://postnl.nl/tracktrace/?B=3SMYPA1&P=1251%20SB&D=NL&T=C&L=EN' }),
    ])

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    await screen.findByText('Shipments')

    const link = screen.getByRole('link', { name: '3SMYPA1' })
    expect(link).toHaveAttribute('href', 'https://postnl.nl/tracktrace/?B=3SMYPA1&P=1251%20SB&D=NL&T=C&L=EN')
    expect(link).toHaveAttribute('target', '_blank')
  })

  it('shows the barcode as plain text (no link) when tracking_url is not set', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment()])

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    await screen.findByText('Shipments')

    expect(screen.getByText('3SMYPA1', { exact: false })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: '3SMYPA1' })).not.toBeInTheDocument()
  })

  it('lets staff delete a wrong-carrier shipment directly from the Shipments section', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder)
      .mockResolvedValueOnce([shipment()])
      .mockResolvedValueOnce([shipment({
        cancelled_at: '2026-08-31T10:00:00Z',
        cancel_note: "MyParcel could not delete this shipment (422); marked as cancelled locally.",
      })])
    vi.mocked(shippingApi.listShipmentTrackingEvents).mockResolvedValue([])
    vi.mocked(shippingApi.cancelShipment).mockResolvedValue({
      deleted_on_myparcel: false,
      message: "MyParcel could not delete this shipment (422); marked as cancelled locally.",
    })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    await screen.findByText('Shipments')

    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))

    await acceptConfirm()
    await waitFor(() => expect(shippingApi.cancelShipment).toHaveBeenCalledWith('test-token', 'ship-1'))
    expect(await screen.findByText('Cancelled', { selector: 'span' })).toBeInTheDocument()
    expect(await screen.findByText(/could not delete this shipment/)).toBeInTheDocument()
    // Re-fetches the shipment list, which now excludes it from the delete
    // affordance (already cancelled).
    expect(shippingApi.listShipmentsForOrder).toHaveBeenCalledTimes(2)
    expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument()
  })

  it('does not delete the shipment when the confirm dialog is dismissed', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment()])
    vi.mocked(shippingApi.listShipmentTrackingEvents).mockResolvedValue([])

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    await screen.findByText('Shipments')

    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))

    await dismissConfirm()
    expect(shippingApi.cancelShipment).not.toHaveBeenCalled()
  })

  it('shows an empty-tracking state when a shipment has no events yet', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment()])

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    expect(await screen.findByText('No tracking updates yet.')).toBeInTheDocument()
  })

  it('Refresh from provider fetches a new tracking event and prepends it without a full reload', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment()])
    vi.mocked(shippingApi.listShipmentTrackingEvents).mockResolvedValue([
      { id: 'evt-1', shipment_id: 'ship-1', status: 2, status_main: 'registered', status_label: 'Pending - registered', source: 'webhook', occurred_at: '2026-08-24T09:00:00Z' },
    ])
    vi.mocked(shippingApi.refreshShipmentTracking).mockResolvedValue(
      { id: 'evt-2', shipment_id: 'ship-1', status: 7, status_main: 'delivered', status_label: 'Delivered - at recipient', source: 'manual', occurred_at: '2026-08-24T11:00:00Z' },
    )

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Pending - registered')

    await userEvent.click(screen.getByRole('button', { name: 'Refresh from provider' }))

    expect(await screen.findByText('Delivered - at recipient')).toBeInTheDocument()
    expect(screen.getByText('Pending - registered')).toBeInTheDocument()
    expect(shippingApi.refreshShipmentTracking).toHaveBeenCalledWith('test-token', 'ship-1')
  })

  it('shows an error and keeps the existing timeline when Refresh from provider fails', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(shippingApi.listShipmentsForOrder).mockResolvedValue([shipment()])
    vi.mocked(shippingApi.refreshShipmentTracking).mockRejectedValue(new Error('myparcel unreachable'))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('No tracking updates yet.')

    await userEvent.click(screen.getByRole('button', { name: 'Refresh from provider' }))

    expect(await screen.findByText('myparcel unreachable')).toBeInTheDocument()
  })

  it('warns and blocks the label while PostNL misses a sender address', async () => {
    vi.mocked(integrationsApi.listConnections).mockResolvedValue([
      { id: 'conn-pn-1', provider: 'postnl', store_url: '', status: 'connected', created_at: '2026-08-01T00:00:00Z' },
    ])
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([{ id: 'conn-pn-1', provider: 'postnl', missing: ['sender_address'] }]))
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({
      shipping: { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', city: 'Amsterdam', postcode: '1012AB', country: 'NL', email: 'jane@example.com' },
    })], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({
      shipping: { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', city: 'Amsterdam', postcode: '1012AB', country: 'NL', email: 'jane@example.com' },
    }) }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    await userEvent.click(screen.getByRole('button', { name: 'Create label' }))
    expect(await screen.findByText('PostNL needs a sender address before it can create labels.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Review label' })).toBeDisabled()
    expect(shippingApi.createShipment).not.toHaveBeenCalled()
  })

  it('exports the order to MyParcel, creates the shipment, and shows Print label afterward', async () => {
    vi.mocked(integrationsApi.listConnections).mockResolvedValue([
      { id: 'conn-mp-1', provider: 'myparcel', store_url: '', status: 'connected', created_at: '2026-08-01T00:00:00Z' },
    ])
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([{ id: 'conn-mp-1', provider: 'myparcel' }]))
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({
      salesOrders: [salesOrder({
        shipping: { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', city: 'Amsterdam', postcode: '1012AB', country: 'NL', email: 'jane@example.com' },
      })],
      total: 1,
    })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({
        shipping: { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', city: 'Amsterdam', postcode: '1012AB', country: 'NL', email: 'jane@example.com' },
      }),
    }))
    vi.mocked(shippingApi.exportMyParcelOrder).mockResolvedValue({
      id: 'export-1', connection_id: 'conn-mp-1', sales_order_id: 'so-1', myparcel_uuid: 'order-uuid-1', status: 'open',
    })
    vi.mocked(shippingApi.createShipment).mockResolvedValue({
      id: 'ship-1', sales_order_id: 'so-1', connection_id: 'conn-mp-1', carrier: 1, barcode: '3SMYPA1',
      status: 1, status_main: 'registered', label_format: 'pdf',
      recipient: { person: 'Jane Doe', street: 'Damrak', city: 'Amsterdam', cc: 'NL' },
      created_at: '2026-08-23T00:00:00Z',
    })
    // Print label always opens the label in a new tab now (the click
    // itself is the print intent) -- give it something to fetch so it
    // doesn't hang.
    vi.mocked(shippingApi.getShipmentLabel).mockResolvedValue(new Blob(['%PDF-fake'], { type: 'application/pdf' }))
    const fakeTab = { close: vi.fn(), location: { href: '' } } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(fakeTab)

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.click(screen.getByRole('button', { name: 'Create label' }))
    expect(await screen.findByText('Confirm shipping address')).toBeInTheDocument()

    // Confirming the address only previews now -- nothing is created yet.
    await userEvent.click(screen.getByRole('button', { name: 'Review label' }))
    expect(await screen.findByText('Ready to print')).toBeInTheDocument()
    expect(shippingApi.exportMyParcelOrder).not.toHaveBeenCalled()
    expect(shippingApi.createShipment).not.toHaveBeenCalled()

    // Print label is what actually creates the shipment.
    await userEvent.click(screen.getByRole('button', { name: 'Print label' }))

    await waitFor(() => expect(shippingApi.exportMyParcelOrder).toHaveBeenCalledWith('test-token', 'conn-mp-1', 'so-1', expect.objectContaining({ carrier: 1 })))
    expect(shippingApi.createShipment).toHaveBeenCalledWith('test-token', expect.objectContaining({ connection_id: 'conn-mp-1', sales_order_id: 'so-1' }))
    // The label opened in a new tab on its own -- the underlying "Print
    // label" re-access button (auto_print_enabled is off here) is already
    // visible, no overlay to close.
    expect(await screen.findByRole('button', { name: 'Print label' })).toBeInTheDocument()
    expect(fakeTab.location.href).toBe('blob:mock-url')
  })

  it('a label through a provider picked per label skips the MyParcel export and the carrier choice', async () => {
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([
      { id: 'conn-mp-1', provider: 'myparcel' }, { id: 'conn-pn-1', provider: 'postnl' },
    ]))
    vi.mocked(shippingApi.getShippingSettings).mockResolvedValue({ settings: null, carrier_overrides: [] })
    const address = { first_name: 'Jane', last_name: 'Doe', address_1: 'Hauptstrasse 1', city: 'Berlin', postcode: '10115', country: 'DE', email: 'jane@example.com' }
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({ shipping: address })], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({ shipping: address }) }))
    vi.mocked(shippingApi.createShipment).mockResolvedValue({
      id: 'ship-1', sales_order_id: 'so-1', connection_id: 'conn-pn-1', carrier: 1, barcode: '3SPN1',
      status: 1, status_main: 'registered', label_format: 'pdf',
      recipient: { person: 'Jane Doe', street: 'Hauptstrasse', city: 'Berlin', cc: 'DE' },
      created_at: '2026-08-23T00:00:00Z',
    })
    vi.mocked(shippingApi.getShipmentLabel).mockResolvedValue(new Blob(['%PDF-fake'], { type: 'application/pdf' }))
    vi.spyOn(window, 'open').mockReturnValue({ close: vi.fn(), location: { href: '' } } as unknown as Window)

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    await userEvent.click(await screen.findByRole('button', { name: 'Create label' }))

    const provider = await screen.findByLabelText('Shipping provider')
    expect(provider).toHaveValue('conn-mp-1')
    expect(screen.getByLabelText('Carrier')).toBeInTheDocument()
    await userEvent.selectOptions(provider, 'conn-pn-1')
    expect(screen.queryByLabelText('Carrier')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Review label' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Print label' }))

    await waitFor(() => expect(shippingApi.createShipment).toHaveBeenCalledWith('test-token', expect.objectContaining({ connection_id: 'conn-pn-1' })))
    expect(shippingApi.exportMyParcelOrder).not.toHaveBeenCalled()
  })

  it('auto-opens the print view when auto_print_enabled is on, and offers Retry print', async () => {
    vi.mocked(integrationsApi.listConnections).mockResolvedValue([
      { id: 'conn-mp-1', provider: 'myparcel', store_url: '', status: 'connected', created_at: '2026-08-01T00:00:00Z' },
    ])
    vi.mocked(shippingApi.listShippingConnections).mockResolvedValue(shippingConnectionsOf([{ id: 'conn-mp-1', provider: 'myparcel' }]))
    vi.mocked(shippingApi.getShippingSettings).mockResolvedValue({
      settings: {
        connection_id: 'conn-mp-1', default_carrier: 1, default_package_type: 1, default_label_format: 'pdf',
        default_signature_required: false, default_only_recipient: false, insure_by_default: false,
        myparcel_account_id: null, myparcel_shop_id: null, auto_print_enabled: true,
      },
      carrier_overrides: [],
    })
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({
      salesOrders: [salesOrder({
        shipping: { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', city: 'Amsterdam', postcode: '1012AB', country: 'NL', email: 'jane@example.com' },
      })],
      total: 1,
    })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({
        shipping: { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', city: 'Amsterdam', postcode: '1012AB', country: 'NL', email: 'jane@example.com' },
      }),
    }))
    vi.mocked(shippingApi.exportMyParcelOrder).mockResolvedValue({
      id: 'export-1', connection_id: 'conn-mp-1', sales_order_id: 'so-1', myparcel_uuid: 'order-uuid-1', status: 'open',
    })
    vi.mocked(shippingApi.createShipment).mockResolvedValue({
      id: 'ship-1', sales_order_id: 'so-1', connection_id: 'conn-mp-1', carrier: 1, barcode: '3SMYPA1',
      status: 1, status_main: 'registered', label_format: 'pdf',
      recipient: { person: 'Jane Doe', street: 'Damrak', city: 'Amsterdam', cc: 'NL' },
      created_at: '2026-08-23T00:00:00Z',
    })
    // Print label opens the label in a new tab on its own -- give it
    // something to fetch so it doesn't hang.
    vi.mocked(shippingApi.getShipmentLabel).mockResolvedValue(new Blob(['%PDF-fake'], { type: 'application/pdf' }))
    const fakeTab = { close: vi.fn(), location: { href: '' } } as unknown as Window
    vi.spyOn(window, 'open').mockReturnValue(fakeTab)

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.click(screen.getByRole('button', { name: 'Create label' }))
    expect(await screen.findByText('Confirm shipping address')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Review label' }))
    expect(await screen.findByText('Ready to print')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Print label' }))

    // The label opens in a new tab on its own -- no overlay to close.
    expect(await screen.findByText('Label opened in a new tab')).toBeInTheDocument()

    expect(await screen.findByRole('button', { name: 'Retry print' })).toBeInTheDocument()
  })

  it('shows no timeline section when the activity log is empty', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    expect(screen.queryByText('Timeline')).not.toBeInTheDocument()
  })

  it('Picking list opens the printable view and triggers the browser print dialog', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    const printSpy = vi.fn()
    vi.stubGlobal('print', printSpy)

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Print picking list' }))

    expect(await screen.findByText('Picking list')).toBeInTheDocument()
    expect(printSpy).toHaveBeenCalled()

    await userEvent.click(screen.getByTitle('Close'))
    expect(screen.getByText('Blue Widget')).toBeInTheDocument()
  })

  it('picks the layout the order confirmation prints in, with the way to the editor', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(omsApi.setSalesOrderLayout).mockResolvedValue()
    vi.mocked(layoutsApi.listLayouts).mockResolvedValue([
      { id: 'l-1', kind: 'order', name: 'Shop', is_default: true } as never, { id: 'l-2', kind: 'order', name: 'Bright', is_default: false } as never,
      { id: 'l-3', kind: 'quote', name: 'Quotes', is_default: true } as never,
    ])

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    const picker = await screen.findByLabelText('Layout')
    expect(within(picker).getByRole('option', { name: 'Default (Shop)' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Edit layouts' })).toHaveAttribute('href', '/settings/layouts')

    await waitFor(() => expect(within(picker).getAllByRole('option')).toHaveLength(2))
    await userEvent.selectOptions(picker, 'l-2')

    await waitFor(() => expect(omsApi.setSalesOrderLayout).toHaveBeenCalledWith('test-token', 'so-1', 'l-2'))
  })

  it('opens the order confirmation as a PDF and sends it by email to more than one address', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(omsApi.salesOrderPdf).mockResolvedValue(new Blob(['%PDF']))
    vi.mocked(omsApi.sendSalesOrder).mockResolvedValue({ id: 's-1', method: 'email', scheduled_for: null, sent_at: '2026-12-02T10:00:00Z', failed_at: null, cancelled_at: null, state: 'sent' as const, waiting: false, created_at: '2026-12-02T10:00:00Z' })
    const tab = { location: { href: '' }, close: vi.fn() }
    const open = vi.spyOn(window, 'open').mockReturnValue(tab as never)
    URL.createObjectURL = vi.fn(() => 'blob:order')

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    expect(screen.queryByTitle('Print invoice')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Download' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Order confirmation (PDF)' }))
    await waitFor(() => expect(tab.location.href).toBe('blob:order'))

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Email the confirmation/ }))
    const dialog = await screen.findByRole('dialog', { name: 'Send order confirmation 1001' })
    await waitFor(() => expect(within(dialog).getByLabelText('Subject')).toHaveValue('Order confirmation 1001 from Example Shop B.V.'))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add an address' }))
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Email address 2' }), 'piet@example.com')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Send now' }))
    await waitFor(() => expect(omsApi.sendSalesOrder).toHaveBeenCalledWith('test-token', 'so-1', expect.objectContaining({
      method: 'email', recipients: ['jan@example.com', 'piet@example.com'],
    })))
    expect(await screen.findByText('Sent', { selector: '[role="status"]' })).toBeInTheDocument()
    open.mockRestore()
  })

  it('cancels the order from More, after asking', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({ status: 'processing' }) }))
    vi.mocked(omsApi.updateSalesOrder).mockResolvedValue(salesOrder({ status: 'cancelled' }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')
    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Cancel order' }))
    await userEvent.click(within(await screen.findByRole('alertdialog', { name: 'Cancel order 1001?' })).getByRole('button', { name: 'Cancel order' }))

    await waitFor(() => expect(omsApi.updateSalesOrder).toHaveBeenCalledWith('test-token', 'so-1', expect.objectContaining({ status: 'cancelled' })))
  })

  it('emails and downloads the confirmations of the checked orders', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.bulkSendSalesOrders).mockResolvedValue([{ id: 'so-1', ok: false, error_code: 'BULK_NO_EMAIL' }])
    vi.mocked(omsApi.bulkSalesOrderPdfs).mockResolvedValue({ zip: new Blob(['PK']), name: 'orders-2026-12-02.zip', leftOut: [] })

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await screen.findByText('#1001')
    await userEvent.click(screen.getByRole('checkbox', { name: /Select order/ }))

    await userEvent.click(screen.getByRole('button', { name: 'Email confirmations' }))
    await userEvent.click(within(await screen.findByRole('alertdialog', { name: 'Email 1 order confirmation?' })).getByRole('button', { name: 'Send' }))
    expect(omsApi.bulkSendSalesOrders).toHaveBeenCalledWith('test-token', 'send', ['so-1'])
    const summary = await screen.findByRole('dialog', { name: '0 confirmations sent' })
    expect(within(summary).getByText('No email address to send it to.')).toBeInTheDocument()
    await userEvent.click(within(summary).getByRole('button', { name: 'Close' }))

    await userEvent.click(screen.getByRole('checkbox', { name: /Select order/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Download PDFs' }))
    await waitFor(() => expect(omsApi.bulkSalesOrderPdfs).toHaveBeenCalledWith('test-token', ['so-1']))
  })

  it('flags a line item with no sku_id as not linked to a product yet', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      line_items: [{
        id: 'li-2', sku_id: null, name: 'Mystery Item', sku_code: 'UNKNOWN-SKU', barcode: '',
        quantity: 1, price_minor_units: 500, subtotal_minor_units: 500, subtotal_tax_minor_units: 0,
        total_minor_units: 500, total_tax_minor_units: 0,
      }],
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('Mystery Item')).toBeInTheDocument()
    expect(screen.getByText('Not linked to a product yet')).toBeInTheDocument()
  })

  it('does not flag a line item that has a sku_id', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('Blue Widget')).toBeInTheDocument()
    expect(screen.queryByText('Not linked to a product yet')).not.toBeInTheDocument()
  })

  it('shows source and shipping method', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ source: 'woocommerce', shipping_method_title: 'Flat rate' }),
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('WOO')).toBeInTheDocument()
    expect(screen.getByText('Flat rate')).toBeInTheDocument()
  })

  it('shows payment_method_title when present', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ payment_method: 'cod', payment_method_title: 'Cash on delivery' }),
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('Cash on delivery')).toBeInTheDocument()
  })

  it('falls back to payment_method when payment_method_title is empty (POS orders)', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ source: 'manual', payment_method: 'pos', payment_method_title: '' }),
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('pos', { selector: 'span' })).toBeInTheDocument()
  })

  it('hides the Payment row when neither payment_method nor payment_method_title is set', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({
      sales_order: salesOrder({ payment_method: undefined, payment_method_title: undefined }),
    }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    expect(screen.queryByText('Payment:')).not.toBeInTheDocument()
  })

  it('Back returns to the list', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.click(screen.getByRole('button', { name: /Sales Order/ }))

    expect(await screen.findByText('#1001')).toBeInTheDocument()
    expect(screen.queryByText('Blue Widget')).not.toBeInTheDocument()
  })

  it('shows an error if fetching the detail fails', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockRejectedValue(new Error('not found'))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))

    expect(await screen.findByText('not found')).toBeInTheDocument()
  })

  it('changes status via the dropdown and calls updateSalesOrder', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(omsApi.updateSalesOrder).mockResolvedValue(salesOrder({ status: 'cancelled' }))

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.selectOptions(screen.getByDisplayValue('Completed'), 'cancelled')

    expect(omsApi.updateSalesOrder).toHaveBeenCalledWith('test-token', 'so-1', { status: 'cancelled' })
  })

  it('deletes the sales order after confirmation and returns to the list', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())
    vi.mocked(omsApi.deleteSalesOrder).mockResolvedValue(null)

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.click(screen.getByTitle('Delete sales order'))

    await acceptConfirm()
    expect(omsApi.deleteSalesOrder).toHaveBeenCalledWith('test-token', 'so-1')
    expect(await screen.findByRole('button', { name: 'New sales order' })).toBeInTheDocument()
  })

  it('does not delete when the confirm dialog is dismissed', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder()], total: 1 })
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByText('#1001'))
    await screen.findByText('Blue Widget')

    await userEvent.click(screen.getByTitle('Delete sales order'))

    await dismissConfirm()
    expect(omsApi.deleteSalesOrder).not.toHaveBeenCalled()
  })
})

describe('Create sales order', () => {
  it('opening New Sales Order shows a blank create form', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))

    expect(screen.getByText('New sales order', { selector: 'h1' })).toBeInTheDocument()
    expect(await screen.findByText('Main Warehouse')).toBeInTheDocument()
  })

  it('draws the new order as a sheet: billed-to, number, date, lines and totals; warehouse and shipping beside it', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))

    const sheet = screen.getByRole('article', { name: 'Sales order' })
    expect(within(sheet).getByText('Bill to')).toBeInTheDocument()
    expect(within(sheet).getByLabelText('First name')).toBeInTheDocument()
    expect(within(sheet).getByLabelText('Order number')).toBeInTheDocument()
    expect(within(sheet).getByTestId('order-total')).toBeInTheDocument()
    expect(within(sheet).getByRole('textbox', { name: /search products/i })).toBeInTheDocument()
    const rail = screen.getByRole('complementary')
    expect(within(rail).getByLabelText('Warehouse')).toBeInTheDocument()
    expect(within(rail).getByRole('checkbox', { name: 'Same as billing' })).toBeChecked()
  })

  it('Discard draft on an untouched form returns to the list, saving nothing', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.click(screen.getByRole('button', { name: 'Discard draft' }))

    expect(omsApi.createSalesOrder).not.toHaveBeenCalled()
    expect(await screen.findByRole('button', { name: 'New sales order' })).toBeInTheDocument()
    expect(draftsApi.createOrderDraft).not.toHaveBeenCalled()
  })

  it('saves the order as a draft while it is typed; the list shows it as a draft; it opens again', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    expect(screen.getByText(/A draft has no number and takes no stock/)).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Company', { selector: '#billing-company' }), 'Example Shop B.V.')

    await waitFor(() => expect(screen.getByTestId('save-status')).toHaveTextContent('Draft saved'), { timeout: 3000 })
    expect(draftsApi.createOrderDraft).toHaveBeenCalledTimes(1)
    expect(draftStore.drafts['draft-1'].content).toMatchObject({ billing: { company: 'Example Shop B.V.' } })
    expect(omsApi.createSalesOrder).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Sales Order' }))
    const row = await screen.findByTestId('order-draft-draft-1')
    expect(row).toHaveTextContent('Example Shop B.V.')
    expect(row).toHaveTextContent('Draft')

    await userEvent.click(within(row).getByRole('button', { name: 'Open draft' }))
    await waitFor(() => expect(screen.getByLabelText('Company', { selector: '#billing-company' })).toHaveValue('Example Shop B.V.'))
  })

  it('creating the order confirms its draft', async () => {
    vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([salesCode(2100, true)])
    vi.mocked(omsApi.createSalesOrder).mockResolvedValue(detail())
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.selectOptions(screen.getByLabelText('Warehouse'), 'wh-1')
    await userEvent.click(screen.getByRole('button', { name: 'Add free line' }))
    await userEvent.type(screen.getByLabelText('Free line 1'), 'Installation')
    await waitFor(() => expect(draftsApi.createOrderDraft).toHaveBeenCalled(), { timeout: 3000 })

    await userEvent.click(screen.getByRole('button', { name: 'Create sales order' }))

    await waitFor(() => expect(omsApi.createSalesOrder).toHaveBeenCalledWith('test-token', expect.objectContaining({ draft_id: 'draft-1' })))
  })

  it('confirming a colleague\'s draft without the drafts\' rule shows why it was refused', async () => {
    vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([salesCode(2100, true)])
    vi.mocked(omsApi.createSalesOrder).mockRejectedValue(new CodedApiError('SALES_ORDER_DRAFT_NOT_YOURS', 'not yours'))
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.selectOptions(screen.getByLabelText('Warehouse'), 'wh-1')
    await userEvent.click(screen.getByRole('button', { name: 'Add free line' }))
    await userEvent.type(screen.getByLabelText('Free line 1'), 'Installation')
    await waitFor(() => expect(draftsApi.createOrderDraft).toHaveBeenCalled(), { timeout: 3000 })

    await userEvent.click(screen.getByRole('button', { name: 'Create sales order' }))

    expect(await screen.findByText(/You can change, confirm or discard only the draft orders you started/)).toBeInTheDocument()
    expect(screen.getByText('New sales order', { selector: 'h1' })).toBeInTheDocument()
  })

  it('Discard draft throws a saved draft away after asking', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.type(screen.getByLabelText('Company', { selector: '#billing-company' }), 'Example Shop B.V.')
    await waitFor(() => expect(draftsApi.createOrderDraft).toHaveBeenCalled(), { timeout: 3000 })

    await userEvent.click(screen.getByRole('button', { name: 'Discard draft' }))
    await acceptConfirm()

    await waitFor(() => expect(draftsApi.deleteOrderDraft).toHaveBeenCalledWith('test-token', 'draft-1'))
    expect(await screen.findByRole('button', { name: 'New sales order' })).toBeInTheDocument()
  })
  it('adds products at their price, with shipping and a fee, as an order awaiting payment in the shop currency', async () => {
    vi.mocked(tenantSettingsApi.getTenantSettings).mockResolvedValue({
      tenant_id: 'tenant-1', default_currency: 'EUR', timezone: '', date_format: '', language: '',
      prices_include_tax: true, default_tax_country: 'NL', inventory_sync_rules_enabled: false, batch_expiry_threshold_days: 0, default_target_markup_basis_points: 0, updated_at: '',
    } as never)
    vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([salesCode(2100, true)])
    vi.mocked(priceListApi.listPriceList).mockResolvedValue({ pricesIncludeTax: true, total: 1, rows: [{
      product_id: 'product-1', product_name: 'Widget', variant_name: '', sku_id: 'sku-1', sku_code: 'WID-001', unit_type: 'unit',
      currency_code: 'EUR', price_minor_units: 1210, sale_price_minor_units: 1089, cost_price_minor_units: 500,
      available_quantity: 3, earliest_expiry: null, tax_rate_basis_points: 2100, target_markup_basis_points: 0,
    }] })
    vi.mocked(omsApi.createSalesOrder).mockResolvedValue(detail())

    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    expect(screen.queryByLabelText(/currency/i)).not.toBeInTheDocument()
    await userEvent.selectOptions(screen.getByLabelText('Warehouse'), 'wh-1')
    await userEvent.type(screen.getByRole('textbox', { name: /search products/i }), 'wid')
    const add = await screen.findByRole('button', { name: /add widget WID-001/i })
    await userEvent.click(add)
    await userEvent.click(add) // same product again: quantity 2, not a second line
    await waitFor(() => expect(screen.getByRole('spinbutton', { name: 'Qty WID-001' })).toHaveValue(2))

    const shipping = screen.getByRole('textbox', { name: 'Shipping' })
    await userEvent.clear(shipping)
    await userEvent.type(shipping, '6,95{enter}')
    await userEvent.type(screen.getByRole('textbox', { name: 'Extra fee' }), 'Pallet')
    const fee = screen.getByRole('textbox', { name: 'Fee amount' })
    await userEvent.clear(fee)
    await userEvent.type(fee, '25{enter}')

    // 2 x 10.89 (sale price) + 6.95 + 25.00, VAT inside
    await waitFor(() => expect(screen.getByTestId('order-total')).toHaveTextContent('€53.73'))
    // Subtotal is excluding VAT; the 21% VAT inside lines, shipping and fee: 3.78 + 1.21 + 4.34.
    expect(screen.getByTestId('order-subtotal')).toHaveTextContent('€44.40')
    expect(screen.getByTestId('order-tax')).toHaveTextContent('€9.33')
    expect(screen.getByText('VAT 21%')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Create sales order' }))
    await waitFor(() => expect(omsApi.createSalesOrder).toHaveBeenCalledWith('test-token', expect.objectContaining({
      warehouse_id: 'wh-1', status: 'awaiting_payment', currency_code: 'EUR',
      shipping_total_minor_units: 695, fee_label: 'Pallet', fee_total_minor_units: 2500, total_minor_units: 5373,
      line_items: [expect.objectContaining({ sku_id: 'sku-1', name: 'Widget', quantity: 2, price_minor_units: 1089, total_minor_units: 2178 })],
    })))
  })

  it('adds a free line: billed under its description at its VAT, sent without a product', async () => {
    vi.mocked(tenantSettingsApi.getTenantSettings).mockResolvedValue({
      tenant_id: 'tenant-1', default_currency: 'EUR', timezone: '', date_format: '', language: '',
      prices_include_tax: true, default_tax_country: 'NL', inventory_sync_rules_enabled: false, batch_expiry_threshold_days: 0, default_target_markup_basis_points: 0, updated_at: '',
    } as never)
    vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([salesCode(2100, true)])
    vi.mocked(omsApi.createSalesOrder).mockResolvedValue(detail())
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.selectOptions(screen.getByLabelText('Warehouse'), 'wh-1')
    await waitFor(() => expect(bookkeepingApi.listVatCodes).toHaveBeenCalled())

    await userEvent.click(screen.getByRole('button', { name: 'Add free line' }))
    await userEvent.type(screen.getByLabelText('Free line 1'), 'Installation')
    const price = screen.getByLabelText('Price of free line 1')
    await userEvent.clear(price)
    await userEvent.type(price, '60,50{enter}')
    expect(screen.getByText('Not stocked or picked')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByTestId('order-total')).toHaveTextContent('€60.50'))

    await userEvent.click(screen.getByRole('button', { name: 'Create sales order' }))
    await waitFor(() => expect(omsApi.createSalesOrder).toHaveBeenCalledWith('test-token', expect.objectContaining({
      line_items: [expect.objectContaining({ free_line: true, vat_code_id: 'code-1', name: 'Installation', quantity: 1, price_minor_units: 6050, total_tax_minor_units: 1050 })],
    })))
  })

  it('a free line needs its description', async () => {
    vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([salesCode(2100, true)])
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.selectOptions(screen.getByLabelText('Warehouse'), 'wh-1')
    await waitFor(() => expect(bookkeepingApi.listVatCodes).toHaveBeenCalled())

    await userEvent.click(screen.getByRole('button', { name: 'Add free line' }))
    await userEvent.click(screen.getByRole('button', { name: 'Create sales order' }))

    expect(await screen.findByText('Every free line needs a description and its VAT.')).toBeInTheDocument()
    expect(omsApi.createSalesOrder).not.toHaveBeenCalled()
  })

  it('needs at least one product', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.selectOptions(screen.getByLabelText('Warehouse'), 'wh-1')

    await userEvent.click(screen.getByRole('button', { name: 'Create sales order' }))

    expect(await screen.findByText('Add at least one product.')).toBeInTheDocument()
    expect(omsApi.createSalesOrder).not.toHaveBeenCalled()
  })

  it('creates a new company customer without a person or email and fills the addresses from it', async () => {
    vi.mocked(customersApi.createCustomer).mockResolvedValue({
      id: 'c-9', tenant_id: 'tenant-1', email: '', first_name: '', last_name: '', is_paying_customer: false, date_created: '', date_modified: '',
      customer_type: 'company', company_name: 'Padaria Lima', display_name: 'Padaria Lima', client_number: '12',
      billing: { company: 'Padaria Lima', city: 'Delft', country: 'NL' }, shipping: { company: 'Padaria Lima', city: 'Delft', country: 'NL' },
    })
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))

    await userEvent.click(screen.getByRole('button', { name: 'New customer' }))
    await userEvent.click(screen.getByRole('radio', { name: 'Company' }))
    await userEvent.type(screen.getByLabelText('Company name', { selector: '#new-customer-company_name' }), 'Padaria Lima')
    await userEvent.click(screen.getByRole('button', { name: 'Create customer' }))

    expect(await screen.findByText('Padaria Lima', { selector: 'p, span' })).toBeInTheDocument()
    expect(vi.mocked(customersApi.createCustomer).mock.calls[0][1]).toMatchObject({ customer_type: 'company', company_name: 'Padaria Lima', email: '' })
    // The customer shows as an address block; its fields open to change it for this order.
    expect(screen.getByText('Delft')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Edit address for this document' }))
    expect(screen.getByLabelText('City', { selector: '#billing-city' })).toHaveValue('Delft')
    expect(screen.getByLabelText('Company', { selector: '#billing-company' })).toHaveValue('Padaria Lima')
  })

  it('warns when no VAT is set up, so the order would get no VAT', async () => {
    vi.mocked(tenantSettingsApi.getTenantSettings).mockResolvedValue({
      tenant_id: 'tenant-1', default_currency: 'EUR', timezone: '', date_format: '', language: '',
      prices_include_tax: true, default_tax_country: 'NL', inventory_sync_rules_enabled: false, batch_expiry_threshold_days: 0, default_target_markup_basis_points: 0, updated_at: '',
    } as never)
    vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([salesCode(900, false)])
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))

    expect(await screen.findByText(/No VAT is set up yet/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Import your country’s VAT/ })).toHaveAttribute('href', '/settings/vat-codes')
  })

  it('shows no VAT warning when the shop has a default VAT code', async () => {
    vi.mocked(tenantSettingsApi.getTenantSettings).mockResolvedValue({
      tenant_id: 'tenant-1', default_currency: 'EUR', timezone: '', date_format: '', language: '',
      prices_include_tax: true, default_tax_country: 'NL', inventory_sync_rules_enabled: false, batch_expiry_threshold_days: 0, default_target_markup_basis_points: 0, updated_at: '',
    } as never)
    vi.mocked(bookkeepingApi.listVatCodes).mockResolvedValue([salesCode(900, true)])
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await screen.findByRole('button', { name: 'Create sales order' })

    await waitFor(() => expect(bookkeepingApi.listVatCodes).toHaveBeenCalled())
    expect(screen.queryByRole('link', { name: /Import your country’s VAT/ })).not.toBeInTheDocument()
  })

  it('opens the new customer as a private customer', async () => {
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.click(screen.getByRole('button', { name: 'New customer' }))

    expect(screen.getByRole('radio', { name: 'Private' })).toHaveAttribute('aria-checked', 'true')
  })

  it('creating a customer does not submit the order', async () => {
    vi.mocked(customersApi.createCustomer).mockResolvedValue({
      id: 'c-9', tenant_id: 'tenant-1', email: '', first_name: '', last_name: '', is_paying_customer: false, date_created: '', date_modified: '',
      customer_type: 'company', company_name: 'Padaria Lima', display_name: 'Padaria Lima',
      billing: { company: 'Padaria Lima', city: 'Delft', country: 'NL' },
    })
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.click(screen.getByRole('button', { name: 'New customer' }))
    await userEvent.click(screen.getByRole('radio', { name: 'Company' }))
    await userEvent.type(screen.getByLabelText('Company name', { selector: '#new-customer-company_name' }), 'Padaria Lima')
    await userEvent.click(screen.getByRole('button', { name: 'Create customer' }))

    expect(await screen.findByText('Padaria Lima', { selector: 'p, span' })).toBeInTheDocument()
    expect(screen.queryByText('Choose a warehouse.')).not.toBeInTheDocument()
    expect(screen.queryByText('Add at least one product.')).not.toBeInTheDocument()
    expect(omsApi.createSalesOrder).not.toHaveBeenCalled()
  })

  it('addresses a company order to its contact person', async () => {
    vi.mocked(customersApi.createCustomer).mockResolvedValue({
      id: 'c-9', tenant_id: 'tenant-1', email: '', first_name: '', last_name: '', is_paying_customer: false, date_created: '', date_modified: '',
      customer_type: 'company', company_name: 'Example Shop B.V.', display_name: 'Example Shop B.V.',
      billing: { company: 'Example Shop B.V.', city: 'Utrecht', country: 'NL' },
    })
    vi.mocked(customersApi.listContactPersons).mockResolvedValue([
      { id: 'cp-1', customer_id: 'c-9', first_name: 'Jan', last_name: 'Voorbeeld', role: '', email: 'jan@example.com', phone: '', created_at: '' },
      { id: 'cp-2', customer_id: 'c-9', first_name: 'Sara', last_name: 'Dijk', role: 'Accounts', email: '', phone: '', created_at: '' },
    ])
    render(<MemoryRouter><SalesOrders /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'New sales order' }))
    await userEvent.click(screen.getByRole('button', { name: 'New customer' }))
    await userEvent.click(screen.getByRole('radio', { name: 'Company' }))
    await userEvent.type(screen.getByLabelText('Company name', { selector: '#new-customer-company_name' }), 'Example Shop B.V.')
    await userEvent.click(screen.getByRole('button', { name: 'Create customer' }))

    // The address block names the person under the company.
    expect(await screen.findByText('Jan Voorbeeld', { selector: 'address span' })).toBeInTheDocument()

    await userEvent.selectOptions(screen.getByLabelText('Contact person'), 'cp-2')
    expect(screen.getByText('Sara Dijk', { selector: 'address span' })).toBeInTheDocument()
  })

})

describe('Edit sales order', () => {
  const manual = () => detail({ sales_order: salesOrder({ source: 'manual', status: 'processing', number: 'CO-1001', warehouse_id: 'wh-1', currency_code: 'EUR' }) })

  it('edits a manual order from its page: quantity changed, order saved in place', async () => {
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(manual())
    vi.mocked(priceListApi.listPriceList).mockResolvedValue({ pricesIncludeTax: true, total: 1, rows: [{
      product_id: 'p-1', product_name: 'Blue Widget', variant_name: '', sku_id: 'sku-1', sku_code: 'WID-BLU', unit_type: 'unit',
      currency_code: 'EUR', price_minor_units: 2000, available_quantity: 5, tax_rate_basis_points: 2100, target_markup_basis_points: 0,
    }] })
    vi.mocked(omsApi.editSalesOrder).mockResolvedValue(manual())
    render(<MemoryRouter initialEntries={['/sales-orders/so-1']}><SalesOrders /></MemoryRouter>)

    await userEvent.click(await screen.findByRole('link', { name: 'Edit' }))
    expect(await screen.findByRole('heading', { name: 'Edit order #CO-1001' })).toBeInTheDocument()
    const qty = await screen.findByLabelText('Qty WID-BLU')
    expect(qty).toHaveValue(2)
    expect(screen.queryByLabelText('Status')).not.toBeInTheDocument()

    fireEvent.change(qty, { target: { value: '3' } })
    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }))

    await waitFor(() => expect(omsApi.editSalesOrder).toHaveBeenCalled())
    const [, id, input] = vi.mocked(omsApi.editSalesOrder).mock.calls[0]
    expect(id).toBe('so-1')
    expect(input).toMatchObject({ number: 'CO-1001', warehouse_id: 'wh-1' })
    expect(input.line_items[0]).toMatchObject({ sku_id: 'sku-1', quantity: 3, total_minor_units: 6000, total_tax_minor_units: 1041 })
    expect(omsApi.createSalesOrder).not.toHaveBeenCalled()
  })

  it('offers no Edit for a channel order', async () => {
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(detail({ sales_order: salesOrder({ source: 'woocommerce', status: 'processing' }) }))
    render(<MemoryRouter initialEntries={['/sales-orders/so-1']}><SalesOrders /></MemoryRouter>)

    expect(await screen.findByText('Blue Widget')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Edit' })).not.toBeInTheDocument()
  })

  it('shows the save error from the server', async () => {
    vi.mocked(omsApi.getSalesOrder).mockResolvedValue(manual())
    vi.mocked(omsApi.editSalesOrder).mockRejectedValue(new Error('picking started'))
    render(<MemoryRouter initialEntries={['/sales-orders/so-1/edit']}><SalesOrders /></MemoryRouter>)

    await userEvent.click(await screen.findByRole('button', { name: 'Save changes' }))

    expect(await screen.findByText(/picking started|Could not save the order/)).toBeInTheDocument()
  })
})

describe('Sales orders list in Portuguese', () => {
  it('renders its texts and status labels in pt-BR', async () => {
    vi.mocked(omsApi.listSalesOrders).mockResolvedValue({ salesOrders: [salesOrder({ status: 'completed' })], total: 1 })
    await i18next.changeLanguage('pt-BR')
    try {
      render(<MemoryRouter><SalesOrders /></MemoryRouter>)
      expect(await screen.findByText('1 pedido de venda')).toBeInTheDocument()
      expect(screen.getByText('Concluído', { selector: 'span' })).toBeInTheDocument()
    } finally {
      await i18next.changeLanguage('en')
    }
  })
})
