import { getCustomer, getEmailChange } from '../customers/api'
import { getSupplier } from '../suppliers/api'
import { getProduct, getSKUSummary } from '../pms/api'
import { getSalesOrder, getSalesOrderRefund } from '../oms/api'
import { customerName } from '../oms/salesOrderDisplay'
import { getQuote } from '../quotes/quotesApi'
import { getInvoice } from '../invoices/api'
import { getPurchaseOrder } from '../procurement/api'
import { getCompanyProfile } from '../settings/company/api'
import { getBatch, getSKUStockLevel, getWarehouse } from '../inventory/api'
import { getCourier, getPayout } from '../deliveries/courierApi'
import { fetchIncomingThumbnail, getIncoming } from '../incoming/api'
import { getPromotion } from '../promotions/api'
import { getCollection } from '../collections/api'
import { getRecurring } from '../invoices/recurring/api'
import type { RecurringUnit } from '../invoices/recurring/types'
import { getAsset } from '../fixedassets/api'
import { getPartner } from '../owners/api'
import { getTenantSettings } from '../settings/api'
import { FALLBACK_CURRENCY } from '../journal/useBooks'
import { getEntry } from '../journal/api'
import { getAccount, getProviderPayout, getTransaction, listTransactions } from '../bank/api'
import { rateText } from '../deliveries/statement'
import { listMembers } from '../team/api'
import type { CompanyMember } from '../team/types'
import { shortUserId } from '../packing/lockDisplay'
import i18next from 'i18next'
import { getShipment } from '../shipping/api'
import { shipmentCarrierCapabilities, shipmentCarrierLabel } from '../shipping/carrierLabel'
import { myParcelStatusText } from '../shipping/myParcelStatusText'
import { formatMoney } from '../format/money'
import { cached, forgetAll } from './entityCache'
import type { EntityType } from './entityTypes'

// A fact on a card: its label (a key under entities:facts), and its value,
// formatted by the card (money in minor units, a date, or plain text).
export type FactLabel =
  | 'clientNumber' | 'email' | 'oldEmail' | 'phone' | 'city' | 'country' | 'vatNumber' | 'sku' | 'variant' | 'price' | 'salePrice' | 'priceFrom' | 'variants'
  | 'customer' | 'subject' | 'date' | 'due' | 'validUntil' | 'expected' | 'total' | 'legalName' | 'chamberOfCommerce'
  | 'supplier' | 'inStock' | 'available' | 'kind' | 'rate' | 'courier' | 'period' | 'shipments' | 'invoice' | 'paidOn'
  | 'starts' | 'ends' | 'skus' | 'slug' | 'products' | 'conditions' | 'every' | 'next'
  | 'purchased' | 'cost' | 'bookValue' | 'disposedOn' | 'amount' | 'account' | 'address'
  | 'product' | 'warehouse' | 'expires' | 'onHand' | 'carrier' | 'tracking' | 'order' | 'balance' | 'statementBalance'
  | 'provider' | 'iban' | 'currency' | 'toMatch' | 'role' | 'lastLogin'

export type Fact =
  | { label: FactLabel; kind: 'text'; value: string }
  | { label: FactLabel; kind: 'money'; minor: number; currency: string }
  | { label: FactLabel; kind: 'date'; value: string }
  // A fixed word, translated under entities:terms.
  | { label: FactLabel; kind: 'term'; value: string }
  // Two days, from - to.
  | { label: FactLabel; kind: 'period'; from: string; to: string }
  // How often something repeats: every count units (week, month...).
  | { label: FactLabel; kind: 'every'; count: number; unit: RecurringUnit }

// What a hover card shows about a record.
export interface EntitySummary {
  // '' when the record has no name or number of its own; the card then
  // names its type.
  title: string
  // A status key, shown as a tag (translated under entities:status).
  status?: string
  facts: Fact[]
}

// What a card may add when the module behind it is on.
export interface SummaryOptions {
  // Stock levels (the warehouse module).
  stock?: boolean
}

type Loader = (token: string, id: string, opts: SummaryOptions) => Promise<EntitySummary>

const text = (label: FactLabel, value: string | null | undefined): Fact[] =>
  value && value.trim() ? [{ label, kind: 'text', value: value.trim() }] : []
const money = (label: FactLabel, minor: number | null | undefined, currency: string | null | undefined): Fact[] =>
  minor == null || !currency ? [] : [{ label, kind: 'money', minor, currency }]
const date = (label: FactLabel, value: string | null | undefined): Fact[] => (value ? [{ label, kind: 'date', value }] : [])
const joined = (...parts: (string | null | undefined)[]) => parts.map(p => p?.trim()).filter(Boolean).join(' ')

// The shop's currency, which the books are kept in: amounts with no
// currency of their own (an asset, an entry) are in it.
const shopCurrency = (token: string): Promise<string> =>
  cached('shop:currency', () => getTenantSettings(token).then(s => s.default_currency || FALLBACK_CURRENCY, () => FALLBACK_CURRENCY))

// The team's members, loaded once for every user card while fresh (the
// list comes from lm2, like the names useMemberNames shows). Kept under the
// user type, so forgetting user cards forgets it too.
const MEMBERS_KEY = 'user:|members'
const members = (token: string): Promise<CompanyMember[]> => cached(MEMBERS_KEY, () => listMembers(token))

const loaders: Record<EntityType, Loader> = {
  async customer(token, id) {
    const c = await getCustomer(token, id)
    const city = c.billing?.city || c.shipping?.city
    return {
      title: c.display_name || joined(c.first_name, c.last_name) || c.email,
      facts: [...text('clientNumber', c.client_number), ...text('email', c.email), ...text('phone', c.billing?.phone), ...text('city', city),
        ...text('vatNumber', c.vat_number)],
    }
  },
  async 'email-change'(token, id) {
    // The new address, where the request stands, the address it replaces
    // and whose it is; the customer's name is a nicety.
    const e = await getEmailChange(token, id)
    const name = await getCustomer(token, e.customer_id).then(c => c.display_name || joined(c.first_name, c.last_name), () => '')
    return {
      title: e.new_email, status: e.status,
      facts: [...text('oldEmail', e.old_email), ...text('customer', name), ...date('date', e.created_at)],
    }
  },
  async supplier(token, id) {
    const s = await getSupplier(token, id)
    return { title: s.name, status: s.status, facts: [...text('email', s.email), ...text('phone', s.phone), ...text('country', s.country)] }
  },
  async product(token, id, opts) {
    const { product, variants } = await getProduct(token, id)
    const skus = variants.flatMap(v => v.skus ?? [])
    const prices = skus.map(s => s.price_minor_units)
    const facts: Fact[] = skus.length === 1
      ? [...text('sku', skus[0].sku_code), ...money('price', skus[0].price_minor_units, skus[0].currency_code)]
      : [...text('variants', skus.length ? String(skus.length) : ''), ...(prices.length ? money('priceFrom', Math.min(...prices), skus[0].currency_code) : [])]
    // Stock counts units across warehouses; a weight pool (kilo) is not a
    // count of things to sell, so it is left out.
    const counted = skus.filter(s => s.unit_type !== 'kilo')
    if (opts.stock && counted.length > 0) {
      const levels = await Promise.all(counted.map(s => getSKUStockLevel(token, s.id)))
      const sum = (pick: (l: { total: number; syncable: number }) => number) => String(levels.reduce((n, l) => n + pick(l), 0))
      facts.push(...text('inStock', sum(l => l.total)), ...text('available', sum(l => l.syncable)))
    }
    return { title: product.name, status: product.status, facts }
  },
  async sku(token, id, opts) {
    const s = await getSKUSummary(token, id)
    const facts: Fact[] = [...text('sku', s.sku_code), ...text('variant', s.variant_name), ...money('price', s.price_minor_units, s.currency_code),
      ...money('salePrice', s.sale_price_minor_units, s.currency_code)]
    // A weight pool's stock is grams, not a count; left out as on a product.
    if (opts.stock && s.unit_type !== 'kilo') {
      const level = await getSKUStockLevel(token, s.id)
      facts.push(...text('inStock', String(level.total)), ...text('available', String(level.syncable)))
    }
    return { title: s.product_name, facts }
  },
  async order(token, id) {
    const { sales_order: o } = await getSalesOrder(token, id)
    return {
      title: `#${o.number}`, status: o.status,
      facts: [...text('customer', customerName(o, '')), ...date('date', o.occurred_at), ...money('total', o.total_minor_units, o.currency_code)],
    }
  },
  async quote(token, id) {
    const q = await getQuote(token, id)
    return {
      title: q.reference ?? '', status: q.number == null ? 'draft' : undefined,
      facts: [...text('customer', q.customer?.name), ...text('subject', q.reference_text), ...date('date', q.quote_date),
        ...date('validUntil', q.valid_until), ...money('total', q.total_minor_units, q.currency_code)],
    }
  },
  async invoice(token, id) {
    const i = await getInvoice(token, id)
    return {
      title: i.number, status: i.status === 'draft' ? 'draft' : i.settlement?.state ?? i.status,
      facts: [...text('customer', i.bill_to?.name), ...date('date', i.issue_date), ...date('due', i.due_date),
        ...money('total', i.totals?.gross_minor, i.currency)],
    }
  },
  async 'purchase-order'(token, id) {
    const { purchase_order: p } = await getPurchaseOrder(token, id)
    const supplier = p.supplier_id ? await getSupplier(token, p.supplier_id).then(s => s.name, () => '') : p.suggested_supplier_name
    return {
      title: '', status: p.status,
      facts: [...text('supplier', supplier), ...date('date', p.created_at), ...date('expected', p.expected_date), ...money('total', p.total_minor_units, p.currency_code)],
    }
  },
  async courier(token, id) {
    const c = await getCourier(token, id)
    return {
      title: c.name, status: c.active ? 'active' : 'inactive',
      facts: [{ label: 'kind', kind: 'term', value: c.kind }, ...text('email', c.email), ...text('phone', c.phone),
        ...text('rate', rateText(c.default_rate, m => formatMoney(m, c.currency_code), 'km'))],
    }
  },
  async payout(token, id) {
    const p = await getPayout(token, id)
    return {
      // A payment's status "open" reads as still to pay.
      title: '', status: p.status === 'open' ? 'to_pay' : p.status,
      facts: [...text('courier', p.courier_name), { label: 'period', kind: 'period', from: p.period_from, to: p.period_to },
        ...text('shipments', String(p.deliveries)), ...money('total', p.totals.total_minor, p.currency_code),
        ...text('invoice', p.invoice_reference), ...date('paidOn', p.paid_on)],
    }
  },
  async incoming(token, id) {
    const d = await getIncoming(token, id)
    const state = d.settlement?.state
    // A credit note is paid back by the supplier: partly paid reads as
    // partly received.
    const status = d.status === 'draft' ? 'draft' : d.kind === 'credit_note' && state === 'partly_paid' ? 'partially_received' : state
    return {
      title: d.reference ?? '', status,
      facts: [...text('supplier', d.supplier_name), { label: 'kind', kind: 'term', value: d.kind }, ...date('date', d.document_date),
        ...date('due', d.due_date), ...money('total', d.totals?.gross_minor, d.currency)],
    }
  },
  async promotion(token, id) {
    const p = await getPromotion(token, id)
    const skus = p.lines?.length ?? 0
    return {
      title: p.name, status: p.status,
      facts: [{ label: 'kind', kind: 'term', value: p.type }, ...date('starts', p.starts_at), ...date('ends', p.ends_at),
        ...text('skus', skus ? String(skus) : '')],
    }
  },
  async collection(token, id) {
    const c = await getCollection(token, id)
    // A smart collection picks its products by conditions; a manual one
    // holds the ones picked.
    const count = c.type === 'smart' ? text('conditions', String(c.rules?.length ?? 0)) : text('products', String(c.product_ids?.length ?? 0))
    return {
      title: c.name, status: c.published ? 'visible' : 'hidden',
      facts: [{ label: 'kind', kind: 'term', value: c.type }, ...text('slug', c.slug), ...count],
    }
  },
  async 'recurring-invoice'(token, id) {
    const r = await getRecurring(token, id)
    return {
      title: r.reference, status: r.ended ? 'ended' : r.active ? 'active' : 'paused',
      facts: [...text('customer', r.customer_name), { label: 'every', kind: 'every', count: r.every, unit: r.unit },
        ...(r.ended ? [] : date('next', r.next_date)), ...date('ends', r.end_date)],
    }
  },
  async partner(token, id) {
    const p = await getPartner(token, id)
    return {
      title: p.name, status: p.archived_at ? 'archived' : 'active',
      facts: [...date('starts', p.joined_on), ...date('ends', p.left_on)],
    }
  },
  async 'fixed-asset'(token, id) {
    const [a, currency] = await Promise.all([getAsset(token, id), shopCurrency(token)])
    return {
      title: a.name, status: a.disposed_on ? 'disposed' : 'active',
      facts: [...date('purchased', a.purchase_date), ...money('cost', a.cost_minor, currency), ...money('bookValue', a.book_value_minor, currency),
        ...date('disposedOn', a.disposed_on)],
    }
  },
  async 'journal-entry'(token, id) {
    const [e, currency] = await Promise.all([getEntry(token, id), shopCurrency(token)])
    return {
      title: e.description, status: e.reversed_by_entry_id ? 'reversed' : undefined,
      facts: [{ label: 'kind', kind: 'term', value: e.kind }, ...date('date', e.entry_date), ...money('total', e.total_minor, currency)],
    }
  },
  async 'bank-transaction'(token, id) {
    const x = await getTransaction(token, id)
    // The account's name is a nicety: the card goes without it.
    const account = await getAccount(token, x.account_id).then(a => a.name, () => '')
    return {
      title: x.counterparty_name, status: x.state,
      facts: [...date('date', x.booking_date), ...money('amount', x.amount_minor, x.currency), ...text('account', account),
        ...text('subject', x.description)],
    }
  },
  async warehouse(token, id) {
    const w = await getWarehouse(token, id)
    const street = [w.address1, w.address2].map(p => p.trim()).filter(Boolean).join(', ')
    return {
      title: w.name, status: w.active ? 'active' : 'inactive',
      facts: [...text('address', street), ...text('city', joined(w.zip, w.city)), ...text('country', w.country), ...text('phone', w.phone)],
    }
  },
  async lot(token, id) {
    const b = await getBatch(token, id)
    // The product and warehouse names are niceties: the card goes without.
    const [sku, warehouse] = await Promise.all([
      getSKUSummary(token, b.sku_id).then(s => s, () => null),
      getWarehouse(token, b.warehouse_id).then(w => w.name, () => ''),
    ])
    return {
      title: b.lot_number,
      facts: [...text('product', sku?.product_name), ...text('sku', sku?.sku_code), ...text('warehouse', warehouse),
        ...date('expires', b.expiry_date), ...text('onHand', String(b.quantity))],
    }
  },
  async shipment(token, id) {
    const s = await getShipment(token, id)
    // The order's number is a nicety: the card goes without.
    const order = await getSalesOrder(token, s.sales_order_id).then(o => `#${o.sales_order.number}`, () => '')
    // Only an outside carrier tracks a shipment; the shop's own label has
    // no tracking status.
    const tracked = shipmentCarrierCapabilities(s.carrier).tracking
    const tracking = tracked && s.status ? myParcelStatusText(i18next.getFixedT(null, 'shipping'), s.status, s.status_main) : ''
    return {
      title: s.barcode, status: s.cancelled_at ? 'cancelled' : undefined,
      facts: [...text('carrier', shipmentCarrierLabel(s.carrier)), ...text('tracking', tracking), ...text('order', order),
        ...date('date', s.created_at)],
    }
  },
  async refund(token, id) {
    // The refunded item, open or paid back, what the customer is owed,
    // and its order; the order's number is a nicety.
    const r = await getSalesOrderRefund(token, id)
    const order = await getSalesOrder(token, r.sales_order_id).then(o => `#${o.sales_order.number}`, () => '')
    return {
      title: r.quantity > 1 ? `${r.quantity} × ${r.item_name}` : r.item_name, status: r.state,
      facts: [...money('amount', r.amount_minor_units, r.currency_code), ...text('order', order), ...date('paidOn', r.paid_on)],
    }
  },
  async 'bank-account'(token, id) {
    // The name, kind, IBAN and currency; the balance as the books have it
    // (the Accounts page's), the bank statement's only when it differs;
    // and how many of its transactions are not fully matched -- a count of
    // one row, a nicety the card goes without.
    const [a, open] = await Promise.all([
      getAccount(token, id),
      listTransactions(token, { account_id: id, state: 'open', per_page: 1 }).then(p => String(p.meta.total), () => ''),
    ])
    const provider: Fact[] = a.provider ? [{ label: 'provider', kind: 'term', value: a.provider }] : []
    const statement = a.statement_balance_minor !== a.balance_minor ? money('statementBalance', a.statement_balance_minor, a.currency) : []
    return {
      title: a.name, status: a.active ? 'active' : 'inactive',
      facts: [{ label: 'kind', kind: 'term', value: a.kind }, ...provider, ...text('iban', a.iban), ...text('currency', a.currency),
        ...money('balance', a.balance_minor, a.currency), ...statement, ...text('toMatch', open)],
    }
  },
  async 'provider-payout'(token, id) {
    // The provider's payout id, when it was paid out, from which account,
    // and the net it paid; the account's name is a nicety.
    const p = await getProviderPayout(token, id)
    const a = await getAccount(token, p.account_id).then(x => x, () => null)
    return {
      title: p.external_id,
      facts: [...date('paidOn', p.paid_on), ...text('account', a?.name), ...money('amount', p.totals.net_minor, a?.currency)],
    }
  },
  async user(token, id) {
    // Best effort, as useMemberNames: lm2 may refuse the list (a scanner or
    // a token that is not an owner's); the card then shows the short id.
    const m = await members(token).then(list => list.find(x => x.user_id === id), () => undefined)
    if (!m) return { title: shortUserId(id), facts: [] }
    return {
      title: joined(m.first_name, m.last_name) || m.email, status: m.status,
      facts: [...text('email', m.email), { label: 'role', kind: 'term', value: m.role }, ...date('lastLogin', m.last_login_at)],
    }
  },
  async company(token) {
    const c = await getCompanyProfile(token)
    return {
      title: c.trading_name || c.legal_name,
      facts: [...text('legalName', c.legal_name), ...text('vatNumber', c.vat_number), ...text('chamberOfCommerce', c.chamber_of_commerce),
        ...text('city', c.address?.city), ...text('email', c.email)],
    }
  },
}

// loadSummary loads a record's card once while fresh (see entityCache);
// a save elsewhere forgets it, so the next card shows the change.
export function loadSummary(token: string, type: EntityType, id: string, opts: SummaryOptions = {}): Promise<EntitySummary> {
  const key = `${type}:${id}${opts.stock ? '|stock' : ''}`
  return cached(key, () => loaders[type](token, id, opts))
}

// A small picture of a record, for the records that have one; null when
// this one has none.
const previews: Partial<Record<EntityType, (token: string, id: string) => Promise<Blob | null>>> = {
  incoming: (token, id) => fetchIncomingThumbnail(token, id),
}

// hasPreview tells whether a type's card may show a picture.
export function hasPreview(type: EntityType): boolean {
  return type in previews
}

// loadPreview loads a record's picture once while fresh, cached like its
// summary (and forgotten with it); null when there is none.
export function loadPreview(token: string, type: EntityType, id: string): Promise<Blob | null> {
  const load = previews[type]
  if (!load) return Promise.resolve(null)
  return cached(`${type}:${id}|preview`, () => load(token, id))
}

// forgetSummaries empties the cache (tests).
export function forgetSummaries(): void {
  forgetAll()
}
