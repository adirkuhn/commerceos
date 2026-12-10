import type {
  Courier, CourierInput, CourierStatement, DeliveryAssignment, PayCourierInput, Payout, SkippedOrder,
} from './courierTypes'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

interface Envelope<T> {
  data: T | null
  error: { code: string; message: string } | null
}

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/deliveries`
}

async function request<T>(path: string, token: string, options: RequestInit = {}): Promise<T> {
  const res = await fetch(`${base()}${path}`, {
    ...options,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, ...options.headers },
  })
  if (res.status === 204) return undefined as T
  const body: Envelope<T> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body.data as T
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
export const listCourierPayouts = (token: string, courierId: string) => request<Payout[]>(`/couriers/${id(courierId)}/payouts`, token)
export const payCourier = (token: string, input: PayCourierInput) => request<Payout>('/payouts', token, json('POST', input))
export const getPayout = (token: string, payoutId: string) => request<Payout>(`/payouts/${id(payoutId)}`, token)
export const voidPayout = (token: string, payoutId: string) => request<Payout>(`/payouts/${id(payoutId)}/void`, token, { method: 'POST' })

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
