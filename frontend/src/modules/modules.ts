import type { NavItem } from '../types'

// The parts of CommerceOS a shop can turn on or off (Settings > Modules).
// Mirrors backend domain/settings.Modules: the core is always on.
export type ModuleId =
  | 'contacts' | 'sales' | 'catalog' | 'channels' | 'warehouse'
  | 'buying' | 'marketing' | 'reports' | 'assistant' | 'invoices' | 'financial' | 'deliveries' | 'shipping'

export interface ModuleState {
  id: ModuleId
  enabled: boolean
  // Modules this one builds on; it is off while any of them is.
  requires: ModuleId[]
  // Modules that build on this one; turn them off first.
  needed_by: ModuleId[]
}

// The state of a shop that never chose, used until the real list loads:
// everything on except the AI assistant, invoices, financial, shipping and deliveries.
export const DEFAULT_OFF: ReadonlySet<ModuleId> = new Set<ModuleId>(['assistant', 'invoices', 'financial', 'shipping', 'deliveries'])

// The module each page belongs to; pages not listed are always there
// (Today, settings, integrations, admin pages).
const PAGE_MODULE: Partial<Record<NavItem, ModuleId>> = {
  customers: 'contacts',
  suppliers: 'contacts',
  quotes: 'sales',
  'sales-orders': 'sales',
  'refunds-to-pay': 'sales',
  invoices: 'invoices',
  incoming: 'financial',
  bank: 'financial',
  bookkeeping: 'financial',
  assets: 'financial',
  products: 'catalog',
  'price-list': 'catalog',
  collections: 'catalog',
  'unmatched-skus': 'catalog',
  'sales-channels': 'channels',
  'sync-log': 'channels',
  picking: 'warehouse',
  packing: 'warehouse',
  handover: 'shipping',
  shipping: 'shipping',
  deliveries: 'deliveries',
  couriers: 'deliveries',
  'stock-issues': 'warehouse',
  inventory: 'warehouse',
  warehouses: 'warehouse',
  procurement: 'buying',
  'purchase-planner': 'buying',
  promotions: 'marketing',
  coupons: 'marketing',
  reviews: 'marketing',
  'message-center': 'marketing',
  newsletter: 'marketing',
  assistant: 'assistant',
  // The financial reports read the books: with Financial, not only Reports.
  'reports-cash-flow': 'financial',
  'reports-revenue-costs': 'financial',
  'reports-party-totals': 'financial',
  'reports-vat-by-code': 'financial',
  'reports-asset-register': 'financial',
}

export function moduleOfPage(nav: NavItem): ModuleId | undefined {
  return PAGE_MODULE[nav] ?? (nav.startsWith('reports-') ? 'reports' : undefined)
}

// Whether the page belongs to a module (every module can be turned off).
export function belongsToModule(nav: NavItem): boolean {
  return moduleOfPage(nav) !== undefined
}

export type IsModuleOn = (id: ModuleId) => boolean

// Whether a page can be opened with the shop's modules.
export function pageAllowed(nav: NavItem, isOn: IsModuleOn): boolean {
  const id = moduleOfPage(nav)
  return id === undefined || isOn(id)
}

// isOn for a list from the API; before it loads, the defaults.
export function isOnFor(list: ModuleState[] | null): IsModuleOn {
  if (list === null) return id => !DEFAULT_OFF.has(id)
  const on = new Set(list.filter(m => m.enabled).map(m => m.id))
  return id => on.has(id)
}
