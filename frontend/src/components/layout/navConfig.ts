import type { ElementType } from 'react'
import i18next from 'i18next'
import {
  LayoutDashboard, Package, Settings, Plug, Radio, Warehouse, History, Boxes, Truck, ShoppingBag,
  ShoppingCart, Users, AlertTriangle, PackageSearch, Clock, ScanBarcode, Tag, BarChart3, Ticket, Star,
  Webhook, MessageSquare, PackageCheck, UserCog, Layers, Mail, CalendarClock, Calculator, FileText, Inbox, Bot, Receipt, Landmark, BookOpenCheck, Armchair, Route, Bike, Forklift, Undo2,
} from 'lucide-react'
import { canUseAssistant } from '../../assistant/format'
import type { NavItem } from '../../types'
import { isOnFor, pageAllowed, type IsModuleOn } from '../../modules/modules'

export interface NavLink {
  id: NavItem
  label: string
  icon: ElementType
}

export interface NavGroup {
  id: string
  label: string
  items: NavLink[]
  // Long groups start closed unless one of their pages is open.
  collapsedByDefault?: boolean
  // Page titles for this group's items read "<group>: <item>" (e.g.
  // "Reports: Overview"), for items whose label alone is ambiguous.
  qualifyTitles?: boolean
  // Rendered as plain top-level links, without a group heading.
  flat?: boolean
  // Kept below the scrolling list (always on screen), above the account.
  pinned?: boolean
}

// Single source for navigation: the Sidebar renders it, the Topbar takes
// page titles from it and the command palette lists it -- so a page's name
// is the same everywhere.
// Home ("/") is Today: the work queue first.
export const HOME_LINK: NavLink = { id: 'dashboard', get label() { return i18next.t('layout:nav.today') }, icon: LayoutDashboard }

// Labels are getters so they follow a language switch.
function link(id: NavItem, label: () => string, icon: ElementType): NavLink {
  return { id, get label() { return label() }, icon }
}

function group(id: string, label: () => string, items: NavLink[], extra: Partial<NavGroup> = {}): NavGroup {
  return { id, get label() { return label() }, items, ...extra }
}

// Every sidebar page, once.
const L = {
  salesOrders: link('sales-orders', () => i18next.t('layout:nav.salesOrders'), ShoppingCart),
  refundsToPay: link('refunds-to-pay', () => i18next.t('layout:nav.refundsToPay'), Undo2),
  quotes: link('quotes', () => i18next.t('layout:nav.quotes'), FileText),
  invoices: link('invoices', () => i18next.t('layout:nav.invoices'), Receipt),
  incoming: link('incoming', () => i18next.t('layout:nav.incoming'), Inbox),
  bank: link('bank', () => i18next.t('layout:nav.bank'), Landmark),
  bookkeeping: link('bookkeeping', () => i18next.t('layout:nav.bookkeeping'), BookOpenCheck),
  assets: link('assets', () => i18next.t('layout:nav.assets'), Armchair),
  customers: link('customers', () => i18next.t('layout:nav.customers'), Users),
  salesChannels: link('sales-channels', () => i18next.t('layout:nav.salesChannels'), Radio),
  picking: link('picking', () => i18next.t('layout:nav.picking'), ScanBarcode),
  packing: link('packing', () => i18next.t('layout:nav.packing'), PackageCheck),
  handover: link('handover', () => i18next.t('layout:nav.handover'), Forklift),
  shipping: link('shipping', () => i18next.t('layout:nav.shipping'), Truck),
  deliveries: link('deliveries', () => i18next.t('layout:nav.deliveries'), Route),
  couriers: link('couriers', () => i18next.t('layout:nav.couriers'), Bike),
  stockIssues: link('stock-issues', () => i18next.t('layout:nav.stockIssues'), AlertTriangle),
  products: link('products', () => i18next.t('layout:nav.products'), Package),
  priceList: link('price-list', () => i18next.t('layout:nav.priceList'), Calculator),
  collections: link('collections', () => i18next.t('layout:nav.collections'), Layers),
  inventory: link('inventory', () => i18next.t('layout:nav.inventory'), Boxes),
  warehouses: link('warehouses', () => i18next.t('layout:nav.warehouses'), Warehouse),
  unmatchedSkus: link('unmatched-skus', () => i18next.t('layout:nav.unmatchedSkus'), PackageSearch),
  suppliers: link('suppliers', () => i18next.t('layout:nav.suppliers'), Truck),
  procurement: link('procurement', () => i18next.t('layout:nav.procurement'), ShoppingBag),
  purchasePlanner: link('purchase-planner', () => i18next.t('layout:nav.purchasePlanner'), CalendarClock),
  promotions: link('promotions', () => i18next.t('layout:nav.promotions'), Tag),
  coupons: link('coupons', () => i18next.t('layout:nav.coupons'), Ticket),
  reviews: link('reviews', () => i18next.t('layout:nav.reviews'), Star),
  messageCenter: link('message-center', () => i18next.t('layout:nav.messageCenter'), MessageSquare),
  newsletter: link('newsletter', () => i18next.t('layout:nav.newsletter'), Mail),
  integrations: link('integrations', () => i18next.t('layout:nav.integrations'), Plug),
  webhooks: link('webhooks', () => i18next.t('layout:nav.webhooks'), Webhook),
  syncLog: link('sync-log', () => i18next.t('layout:nav.syncLog'), History),
}

const R = {
  overview: link('reports-overview', () => i18next.t('layout:nav.reportsOverview'), BarChart3),
  salesTrends: link('reports-sales-trends', () => i18next.t('layout:nav.reportsSalesTrends'), BarChart3),
  productPerformance: link('reports-product-performance', () => i18next.t('layout:nav.reportsProductPerformance'), BarChart3),
  performanceMatrix: link('reports-product-performance-matrix', () => i18next.t('layout:nav.reportsPerformanceMatrix'), BarChart3),
  productLifecycle: link('reports-product-lifecycle', () => i18next.t('layout:nav.reportsProductLifecycle'), BarChart3),
  categoryPerformance: link('reports-category-performance', () => i18next.t('layout:nav.reportsCategoryPerformance'), BarChart3),
  slowMoving: link('reports-slow-moving-products', () => i18next.t('layout:nav.reportsSlowMoving'), BarChart3),
  stockoutRisk: link('reports-stockout-risk', () => i18next.t('layout:nav.reportsStockoutRisk'), BarChart3),
  inventorySales: link('reports-inventory-sales', () => i18next.t('layout:nav.reportsInventorySales'), BarChart3),
  customerPerformance: link('reports-customer-performance', () => i18next.t('layout:nav.reportsCustomerPerformance'), BarChart3),
  customerCohorts: link('reports-customer-cohorts', () => i18next.t('layout:nav.reportsCustomerCohorts'), BarChart3),
  customerRfm: link('reports-customer-rfm', () => i18next.t('layout:nav.reportsCustomerRfm'), BarChart3),
  frequentlyBoughtTogether: link('reports-frequently-bought-together', () => i18next.t('layout:nav.reportsFrequentlyBoughtTogether'), BarChart3),
  shipments: link('reports-shipments', () => i18next.t('layout:nav.reportsShipments'), BarChart3),
  cashFlow: link('reports-cash-flow', () => i18next.t('layout:nav.reportsCashFlow'), BarChart3),
  revenueCosts: link('reports-revenue-costs', () => i18next.t('layout:nav.reportsRevenueCosts'), BarChart3),
  partyTotals: link('reports-party-totals', () => i18next.t('layout:nav.reportsPartyTotals'), BarChart3),
  vatByCode: link('reports-vat-by-code', () => i18next.t('layout:nav.reportsVatByCode'), BarChart3),
  assetRegister: link('reports-asset-register', () => i18next.t('layout:nav.reportsAssetRegister'), BarChart3),
}

// Grouped by the work, daily work first. Reports are one link (the report
// pages carry their own grouped list, see REPORT_SECTIONS) and pages you
// set up once sit in a collapsed Setup group at the bottom.
const REPORTS_LINK: NavLink = { id: 'reports-overview', get label() { return i18next.t('layout:group.reports') }, icon: BarChart3 }

// Menu order (merge plan 2026-11): contacts, sales, warehouse, deliveries, catalog,
// buying, marketing, reports.
const WORK_GROUPS: NavGroup[] = [
  group('contacts', () => i18next.t('layout:group.contacts'), [L.customers, L.suppliers]),
  group('sales', () => i18next.t('layout:group.sales'), [L.quotes, L.salesOrders, L.refundsToPay, L.invoices, L.salesChannels]),
  group('warehouse', () => i18next.t('layout:group.warehouse'), [L.picking, L.packing, L.stockIssues, L.inventory, L.warehouses]),
  group('shipping', () => i18next.t('layout:group.shipping'), [L.shipping, L.handover, L.deliveries, L.couriers]),
  group('catalog', () => i18next.t('layout:group.catalog'), [L.products, L.priceList, L.collections, L.unmatchedSkus]),
  group('buying', () => i18next.t('layout:group.buying'), [L.procurement, L.purchasePlanner]),
  group('financial', () => i18next.t('layout:group.financial'), [L.incoming, L.bank, L.bookkeeping, L.assets]),
  group('marketing', () => i18next.t('layout:group.marketing'), [L.promotions, L.coupons, L.reviews, L.messageCenter, L.newsletter]),
  group('insight', () => i18next.t('layout:group.insight'), [REPORTS_LINK], { flat: true }),
]

// The reports' own navigation (reports/ReportsShell), grouped by what they
// are about.
export const REPORT_SECTIONS: NavGroup[] = [
  group('reportsSales', () => i18next.t('layout:group.reportsSales'), [R.overview, R.salesTrends]),
  group('reportsProducts', () => i18next.t('layout:group.reportsProducts'), [R.productPerformance, R.performanceMatrix, R.productLifecycle, R.categoryPerformance, R.slowMoving, R.frequentlyBoughtTogether]),
  group('reportsCustomers', () => i18next.t('layout:group.reportsCustomers'), [R.customerPerformance, R.customerCohorts, R.customerRfm]),
  group('reportsStock', () => i18next.t('layout:group.reportsStock'), [R.stockoutRisk, R.inventorySales]),
  group('reportsShipping', () => i18next.t('layout:group.reportsShipping'), [R.shipments]),
  group('reportsFinancial', () => i18next.t('layout:group.reportsFinancial'), [R.cashFlow, R.revenueCosts, R.partyTotals, R.vatByCode, R.assetRegister]),
]

// The bookkeeping reports live under Financial ▸ Bookkeeping; the
// financial section of the reports links to them rather than repeating
// them.
export const BOOKKEEPING_REPORT_LINKS: { id: string; to: string; label: () => string }[] = [
  { id: 'balance', to: '/bookkeeping/reports', label: () => i18next.t('layout:nav.reportsBalanceSheet') },
  { id: 'profit', to: '/bookkeeping/reports/profit', label: () => i18next.t('layout:nav.reportsProfitAndLoss') },
  { id: 'debtors', to: '/bookkeeping/reports/debtors', label: () => i18next.t('layout:nav.reportsDebtors') },
  { id: 'creditors', to: '/bookkeeping/reports/creditors', label: () => i18next.t('layout:nav.reportsCreditors') },
  { id: 'stock', to: '/bookkeeping/reports/stock', label: () => i18next.t('layout:nav.reportsStockValuation') },
  { id: 'auditfile', to: '/bookkeeping/reports/auditfile', label: () => i18next.t('layout:nav.reportsAuditFile') },
]

// Team management calls lm2's company-owner endpoints (team/api.ts);
// platform operations match the backend's RequireRole(RoleSuperAdmin).
const USERS_LINK: NavLink = { id: 'users', get label() { return i18next.t('layout:nav.users') }, icon: UserCog }
const SCHEDULED_JOBS_LINK: NavLink = { id: 'scheduled-jobs', get label() { return i18next.t('layout:nav.scheduledJobs') }, icon: Clock }
const DEAD_LETTERS_LINK: NavLink = { id: 'dead-letters', get label() { return i18next.t('layout:nav.deadLetters') }, icon: Inbox }
// The AI assistant matches the backend's admin-only RequireRole.
const ASSISTANT_LINK: NavLink = { id: 'assistant', get label() { return i18next.t('layout:nav.assistant') }, icon: Bot }
const SETTINGS_LINK: NavLink = { id: 'settings', get label() { return i18next.t('layout:nav.settings') }, icon: Settings }

// Pages reachable by URL but not listed in the sidebar (demo screens).
const UNLISTED_TITLES: Partial<Record<NavItem, () => string>> = {
  shipping: () => i18next.t('layout:nav.shipping'),
  search: () => i18next.t('layout:ui.searchTitle'),
}

// A copy of the group with other items; the label stays a getter so it
// follows a language switch.
function withItems(g: NavGroup, items: NavLink[]): NavGroup {
  return Object.defineProperties({ ...g, items }, { label: { get: () => g.label, enumerable: true } })
}

// The menu for a role and the shop's modules: pages of a module that is
// off are left out, and so are groups left empty.
export function navGroupsForRole(role?: string, isOn: IsModuleOn = isOnFor(null)): NavGroup[] {
  const admin: NavLink[] = [
    ...(role === 'customer_owner' || role === 'super_admin' ? [USERS_LINK] : []),
    ...(role === 'super_admin' ? [SCHEDULED_JOBS_LINK, DEAD_LETTERS_LINK] : []),
    SETTINGS_LINK,
  ]
  const assistant = canUseAssistant(role) ? [group('assistant', () => i18next.t('layout:nav.assistant'), [ASSISTANT_LINK], { flat: true })] : []
  const setup = group('setup', () => i18next.t('layout:group.setup'), [L.integrations, L.webhooks, L.syncLog, ...admin], { collapsedByDefault: true, pinned: true })
  return [...assistant, ...WORK_GROUPS, setup]
    .map(g => withItems(g, g.items.filter(i => pageAllowed(i.id, isOn))))
    .filter(g => g.items.length > 0)
}

// The sidebar link to highlight for the current page -- every report page
// lights up the one Reports link.
export function sidebarActiveId(nav: NavItem): NavItem {
  return nav.startsWith('reports-') ? REPORTS_LINK.id : nav
}

// Report titles are qualified ("Reports: Overview"); the rest use their
// sidebar label.
const TITLE_GROUPS: NavGroup[] = [
  group('reports', () => i18next.t('layout:group.reports'), REPORT_SECTIONS.flatMap(s => s.items), { qualifyTitles: true }),
  // Titles cover every page, whatever the shop's modules.
  ...navGroupsForRole('super_admin', () => true).filter(g => g.id !== 'insight'),
]

export function navTitle(nav: NavItem): string {
  if (nav === HOME_LINK.id) return HOME_LINK.label
  for (const g of TITLE_GROUPS) {
    const found = g.items.find(i => i.id === nav)
    if (found) return g.qualifyTitles ? i18next.t('layout:ui.qualifiedTitle', { group: g.label, page: found.label }) : found.label
  }
  return UNLISTED_TITLES[nav]?.() ?? nav
}

export function roleLabel(role: string | undefined): string {
  switch (role) {
    case 'customer_owner': return i18next.t('layout:role.customer_owner')
    case 'customer_admin': return i18next.t('layout:role.customer_admin')
    case 'customer_user': return i18next.t('layout:role.customer_user')
    case 'super_admin': return i18next.t('layout:role.super_admin')
    default: return i18next.t('layout:role.signedIn')
  }
}
