import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'

const api = () => appEnv().VITE_API_BASE_URL

export const STOCK_ROLES = ['stock', 'goods_received', 'cost_of_sales', 'stock_differences', 'price_differences'] as const
export type StockRole = typeof STOCK_ROLES[number]

export interface StockBooksAccount {
  role: StockRole
  account_id?: string | null
  code?: string
  name?: string
}

export interface StockBooks {
  ledger: boolean
  enabled: boolean
  from?: string | null
  accounts: StockBooksAccount[]
}

export interface StockOpening {
  date: string
  total: number
  skus: number
  unvalued: number
}

export function getStockBooks(token: string): Promise<StockBooks> {
  return codedRequest<StockBooks>('GET', `${api()}/stock-books`, token)
}

/** Start (from a date, with picked accounts per role) or stop keeping stock in the books. */
export function updateStockBooks(token: string, body: { enabled: boolean; from?: string; accounts?: Partial<Record<StockRole, string>> }): Promise<StockBooks> {
  const picks = body.accounts
  return codedRequest<StockBooks>('PUT', `${api()}/stock-books`, token, {
    enabled: body.enabled,
    from: body.from ?? null,
    accounts: picks ? Object.fromEntries(STOCK_ROLES.map(role => [role, picks[role] ?? null])) : null,
  })
}

export function getStockOpening(token: string): Promise<StockOpening> {
  return codedRequest<StockOpening>('GET', `${api()}/stock-books/opening`, token)
}

export function postStockOpening(token: string, counterAccountId: string): Promise<{ entry_id: string }> {
  return codedRequest<{ entry_id: string }>('POST', `${api()}/stock-books/opening`, token, { counter_account_id: counterAccountId })
}
