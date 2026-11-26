import type { NavItem } from '../types'

// The parts of CommerceOS a shop can turn on or off (Settings > Modules).
// Mirrors backend domain/settings.Modules: the core is always on.
export type ModuleId =
  | 'contacts' | 'sales' | 'catalog' | 'channels' | 'warehouse'
  | 'buying' | 'marketing' | 'reports' | 'assistant' | 'invoices' | 'financial'

export interface ModuleState {
  id: ModuleId
  enabled: boolean
  mandatory: boolean
  requires: ModuleId[]
}

// The state of a shop that never chose, used until the real list loads:
// everything on except the AI assistant, invoices and financial.
export const DEFAULT_OFF: ReadonlySet<ModuleId> = new Set<ModuleId>(['assistant', 'invoices', 'financial'])

// The module each page belongs to; pages not listed are always there
// (Today, settings, integrations, admin pages).
const PAGE_MODULE: Partial<Record<NavItem, ModuleId>> = {
  customers: 'contacts',
  suppliers: 'contacts',
  quotes: 'sales',
  'sales-orders': 'sales',
  invoices: 'invoices',
  orders: 'sales',
  products: 'catalog',
  'price-list': 'catalog',
  collections: 'catalog',
  'unmatched-skus': 'catalog',
  'sales-channels': 'channels',
  'sync-log': 'channels',
  picking: 'warehouse',
  packing: 'warehouse',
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
}

export function moduleOfPage(nav: NavItem): ModuleId | undefined {
  if (nav.startsWith('reports-')) return 'reports'
  return PAGE_MODULE[nav]
}

// The modules that are always on (backend: Mandatory).
const CORE: ReadonlySet<ModuleId> = new Set<ModuleId>(['contacts', 'sales', 'catalog'])

// Whether the page belongs to a module a shop can turn off.
export function moduleIsOptional(nav: NavItem): boolean {
  const id = moduleOfPage(nav)
  return id !== undefined && !CORE.has(id)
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
