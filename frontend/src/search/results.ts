import type { TFunction } from 'i18next'
import { navItemToPath } from '../routes'
import type { NavItem } from '../types'
import type { GlobalSearchResult } from './types'
import type { EntityType } from '../entities/entityTypes'

// The kinds of record search finds, in the order they are shown: daily
// work first.
export const SEARCH_KINDS = ['sales_orders', 'customers', 'products', 'suppliers'] as const
export type SearchKind = typeof SEARCH_KINDS[number]

export const KIND_PAGE: Record<SearchKind, NavItem> = {
  sales_orders: 'sales-orders',
  customers: 'customers',
  products: 'products',
  suppliers: 'suppliers',
}

// The hover card each kind of result shows.
export const KIND_ENTITY: Record<SearchKind, EntityType> = {
  sales_orders: 'order',
  customers: 'customer',
  products: 'product',
  suppliers: 'supplier',
}

export interface SearchRow {
  kind: SearchKind
  id: string
  label: string
  sublabel?: string
  to: string
}

function path(kind: SearchKind, id: string): string {
  return `${navItemToPath(KIND_PAGE[kind])}/${encodeURIComponent(id)}`
}

function joined(...parts: (string | undefined)[]): string {
  return parts.filter(Boolean).join(' ')
}

// One kind's results as rows.
export function rowsOf(kind: SearchKind, result: GlobalSearchResult, t: TFunction<'layout'>): SearchRow[] {
  switch (kind) {
    case 'sales_orders':
      return result.sales_orders.map(o => ({
        kind, id: o.id, label: `#${o.number}`, sublabel: joined(o.billing_first_name, o.billing_last_name) || undefined, to: path(kind, o.id),
      }))
    case 'customers':
      return result.customers.map(c => ({
        kind, id: c.id,
        label: c.display_name || joined(c.first_name, c.last_name) || c.email || t('ui.customerFallback'),
        sublabel: c.email, to: path(kind, c.id),
      }))
    case 'products':
      return result.products.map(p => ({ kind, id: p.id, label: p.name, to: path(kind, p.id) }))
    case 'suppliers':
      return result.suppliers.map(s => ({ kind, id: s.id, label: s.name, sublabel: s.email, to: path(kind, s.id) }))
  }
}
