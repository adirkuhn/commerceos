import type {
  Courier, CourierInput, CourierStatement, CreatePayoutInput, DeliveryAssignment, MarkPayoutPaidInput, Payout, PayoutFile, PayoutList,
  SkippedOrder,
} from './courierTypes'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

interface Envelope<T> {
  data: T | null
  meta?: { total: number }
  error: { code: string; message: string } | null
}

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/deliveries`
}

// The whole envelope; a form body goes without the JSON content type so
// the browser sets the multipart boundary.
async function envelope<T>(path: string, token: string, options: RequestInit = {}): Promise<Envelope<T>> {
  const contentType: Record<string, string> = options.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }
  const res = await fetch(`${base()}${path}`, {
    ...options,
    headers: { ...contentType, Authorization: `Bearer ${token}`, ...options.headers },
  })
  if (res.status === 204) return { data: null, error: null }
  const body: Envelope<T> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body
}

async function request<T>(path: string, token: string, options: RequestInit = {}): Promise<T> {
  const body = await envelope<T>(path, token, options)
  return (body.data ?? undefined) as T
}

const json = (method: string, body: unknown): RequestInit => ({ method, body: JSON.stringify(body) })
const id = encodeURIComponent

export const listCouriers = (token: string) => request<Courier[]>('/couriers', token)
export const getCourier = (token: string, courierId: string) => request<Courier>(`/couriers/${id(courierId)}`, token)
export const createCourier = (token: string, input: CourierInput) => request<Courier>('/couriers', token, json('POST', input))
export const updateCourier = (token: string, courierId: string, input: CourierInput) =>
  request<Courier>(`/couriers/${id(courierId)}`, token, json('PUT', input))
export const deleteCourier = (token: string, courierId: string) =>
  request<void>(`/couriers/${id(courierId)}`, token, { method: 'DELETE' })

// The courier's deliveries with a delivery day in [from, to] ("YYYY-MM-DD").
export const getCourierStatement = (token: string, courierId: string, from: string, to: string) =>
  request<CourierStatement>(`/couriers/${id(courierId)}/statement?from=${id(from)}&to=${id(to)}`, token)
// A courier's payments, newest first, a page (1-based) at a time.
export async function listCourierPayouts(token: string, courierId: string, page: number, perPage: number): Promise<PayoutList> {
  const body = await envelope<Payout[]>(`/couriers/${id(courierId)}/payouts?page=${page}&per_page=${perPage}`, token)
  return { items: body.data ?? [], total: body.meta?.total ?? 0 }
}
// A payment still to pay for the chosen deliveries.
export const createPayout = (token: string, input: CreatePayoutInput) => request<Payout>('/payouts', token, json('POST', input))
export const getPayout = (token: string, payoutId: string) => request<Payout>(`/payouts/${id(payoutId)}`, token)
export const markPayoutPaid = (token: string, payoutId: string, input: MarkPayoutPaidInput) =>
  request<Payout>(`/payouts/${id(payoutId)}/paid`, token, json('POST', input))
export const voidPayout = (token: string, payoutId: string) => request<Payout>(`/payouts/${id(payoutId)}/void`, token, { method: 'POST' })

// A proof of payment (PDF or picture).
export function uploadPayoutFile(token: string, payoutId: string, file: File): Promise<PayoutFile> {
  const form = new FormData()
  form.append('file', file)
  return request<PayoutFile>(`/payouts/${id(payoutId)}/files`, token, { method: 'POST', body: form })
}
export const removePayoutFile = (token: string, payoutId: string, fileId: string) =>
  request<void>(`/payouts/${id(payoutId)}/files/${id(fileId)}`, token, { method: 'DELETE' })

export function listAssignments(token: string, salesOrderIds: string[]): Promise<DeliveryAssignment[]> {
  if (salesOrderIds.length === 0) return Promise.resolve([])
  const qs = new URLSearchParams()
  salesOrderIds.forEach(o => qs.append('sales_order_id', o))
  return request<DeliveryAssignment[]>(`/assignments?${qs}`, token)
}

// Gives the orders to the courier; deliveryDate ("YYYY-MM-DD") applies to
// all, otherwise each keeps its booked day.
export const assignDeliveries = (token: string, salesOrderIds: string[], courierId: string, deliveryDate?: string) =>
  request<{ assigned: DeliveryAssignment[]; skipped: SkippedOrder[] }>('/assignments', token,
    json('POST', { sales_order_ids: salesOrderIds, courier_id: courierId, ...(deliveryDate ? { delivery_date: deliveryDate } : {}) }))

export const unassignDeliveries = (token: string, salesOrderIds: string[]) =>
  request<{ skipped: SkippedOrder[] }>('/assignments/remove', token, json('POST', { sales_order_ids: salesOrderIds }))

// distanceKm null clears the km.
export const setDeliveryDistance = (token: string, salesOrderId: string, distanceKm: number | null) =>
  request<DeliveryAssignment>(`/assignments/${id(salesOrderId)}`, token,
    json('PATCH', distanceKm === null ? { clear_distance: true } : { distance_km: distanceKm }))

export const setDeliveryDate = (token: string, salesOrderId: string, deliveryDate: string) =>
  request<DeliveryAssignment>(`/assignments/${id(salesOrderId)}`, token, json('PATCH', { delivery_date: deliveryDate }))
