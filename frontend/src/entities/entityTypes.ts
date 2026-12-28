import type { ModuleId } from '../modules/modules'
import { PROCUREMENT_PATH } from '../procurement/procurementHelpers'
import { BANK_PATH, bankAccountPath, providerPayoutPath } from '../bank/bankPaths'
import { WAREHOUSES_PATH } from '../inventory/warehousePaths'
import { USERS_PATH } from '../team/usersPaths'
import { isTenantOwner } from '../auth/roles'
import { partnerPath } from '../owners/ownersPaths'

// The kinds of record a hover card can describe.
export type EntityType = 'customer' | 'supplier' | 'product' | 'order' | 'quote' | 'invoice' | 'purchase-order' | 'company' | 'courier' | 'payout' | 'incoming' | 'sku'
  | 'promotion' | 'collection' | 'recurring-invoice' | 'fixed-asset' | 'journal-entry' | 'bank-transaction' | 'warehouse' | 'lot' | 'shipment' | 'bank-account' | 'user'
  | 'provider-payout' | 'refund' | 'partner' | 'email-change'

// A SKU's short link (see pages/SkuRedirect.tsx).
export const SKU_PATH = '/skus'
// A bank transaction's short link (see pages/BankTransactionRedirect.tsx).
export const BANK_TRANSACTION_PATH = `${BANK_PATH}/transactions`
// A lot's (stock batch's) short link (see pages/LotRedirect.tsx).
export const LOT_PATH = '/lots'
// A shipment's short link (see pages/ShipmentRedirect.tsx).
export const SHIPMENT_PATH = '/shipments'
// An order refund's short link (see pages/RefundRedirect.tsx).
export const REFUND_PATH = '/refunds'
// A request to change a customer's email address (#344).
export const EMAIL_CHANGE_PATH = '/email-changes'

// Where a record's own page is.
export function entityPath(type: EntityType, id: string): string {
  const e = encodeURIComponent(id)
  switch (type) {
    case 'customer': return `/customers/${e}`
    case 'supplier': return `/suppliers/${e}`
    case 'product': return `/products/${e}`
    case 'order': return `/sales-orders/${e}`
    case 'quote': return `/quotes/${e}`
    case 'invoice': return `/invoices/${e}`
    case 'purchase-order': return `${PROCUREMENT_PATH}/${e}`
    case 'company': return '/settings/company'
    case 'courier': return `/couriers/${e}`
    // A courier payment's page sits under its courier; this short link
    // looks the courier up and goes on there (pages/Couriers.tsx).
    case 'payout': return `/couriers/payouts/${e}`
    // A supplier's bill, receipt or credit note.
    case 'incoming': return `/incoming/${e}`
    // A SKU has no page of its own; its short link goes on to its product.
    case 'sku': return `${SKU_PATH}/${e}`
    case 'promotion': return `/promotions/${e}`
    case 'collection': return `/collections/${e}`
    case 'recurring-invoice': return `/invoices/recurring/${e}`
    case 'fixed-asset': return `/assets/${e}`
    case 'journal-entry': return `/bookkeeping/entries/${e}`
    // A bank transaction is shown on its account's page; its short link
    // looks the account up and opens the transaction there.
    case 'bank-transaction': return `${BANK_TRANSACTION_PATH}/${e}`
    case 'warehouse': return `${WAREHOUSES_PATH}/${e}`
    // A lot's movement history sits under its product and SKU; its short
    // link looks them up and goes on there.
    case 'lot': return `${LOT_PATH}/${e}`
    // A shipment is shown on its order's page; its short link looks the
    // order up and goes on there.
    case 'shipment': return `${SHIPMENT_PATH}/${e}`
    // A refund is shown on its order's page, like a shipment.
    case 'refund': return `${REFUND_PATH}/${e}`
    case 'bank-account': return bankAccountPath(id)
    // A payment provider's payout (see bank/ProviderPayoutPage.tsx).
    case 'provider-payout': return providerPayoutPath(id)
    // A team member, open on the users page.
    case 'user': return `${USERS_PATH}/${e}`
    // An owner of the business (VOF partner, sole trader), under the books.
    case 'partner': return partnerPath(id)
    case 'email-change': return `${EMAIL_CHANGE_PATH}/${e}`
  }
}

// A record with no page of its own opens another record's page: a SKU
// opens its product. The card's open link names that record.
export const OPENS_AS: Partial<Record<EntityType, EntityType>> = {
  sku: 'product',
  shipment: 'order',
  refund: 'order',
}

// The roles that may open a record's page, for pages kept to some roles;
// anyone else gets no card. Team members are the owner's (the users page,
// and lm2's member list behind the card).
export const ENTITY_ROLE: Partial<Record<EntityType, (role: string | undefined) => boolean>> = {
  user: isTenantOwner,
}

// The module a record belongs to; while it is off there is no card.
export const ENTITY_MODULE: Partial<Record<EntityType, ModuleId>> = {
  customer: 'contacts',
  supplier: 'contacts',
  product: 'catalog',
  order: 'sales',
  quote: 'sales',
  invoice: 'invoices',
  'purchase-order': 'buying',
  courier: 'deliveries',
  payout: 'deliveries',
  incoming: 'financial',
  sku: 'catalog',
  promotion: 'marketing',
  collection: 'catalog',
  'recurring-invoice': 'invoices',
  'fixed-asset': 'financial',
  'journal-entry': 'financial',
  'bank-transaction': 'financial',
  warehouse: 'warehouse',
  lot: 'warehouse',
  shipment: 'sales',
  refund: 'sales',
  'bank-account': 'financial',
  'provider-payout': 'financial',
  partner: 'financial',
  'email-change': 'contacts',
}

// The records whose cards add stock levels while the warehouse is on.
export const STOCKED_TYPES: ReadonlySet<EntityType> = new Set<EntityType>(['product', 'sku'])
