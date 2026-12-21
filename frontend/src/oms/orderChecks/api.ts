import { appEnv } from '../../config/appEnv'
import { codedRequest } from '../../settings/codedRequest'
import type { OffTotalCheck, OrdersOffTotalPage, POSDiscountBatch } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/sales-order-backfills`

/**
 * One batch of older till sales whose discount was never taken off their
 * lines. Without apply it is a dry run: it says what would change and
 * changes nothing.
 */
export function spreadPOSDiscounts(token: string, cursor: string | null, apply = false): Promise<POSDiscountBatch> {
  return codedRequest<POSDiscountBatch>('POST', `${base()}/pos-discounts`, token, { cursor, apply })
}

/** One page of the orders whose lines do not add up to their total (or VAT). */
export function listOrdersOffTotal(token: string, check: OffTotalCheck, cursor: string | null, limit = 50): Promise<OrdersOffTotalPage> {
  const params = new URLSearchParams({ check, limit: String(limit) })
  if (cursor) params.set('cursor', cursor)
  return codedRequest<OrdersOffTotalPage>('GET', `${base()}/off-total?${params}`, token)
}
