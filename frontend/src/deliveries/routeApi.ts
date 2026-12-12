import type { DeliveryRoute, DeliveryRouteDistances, DeliveryRouting } from './routeTypes'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

interface Envelope<T> {
  data: T | null
  error: { code: string; message: string } | null
}

async function request<T>(path: string, token: string, options: RequestInit = {}): Promise<T> {
  const res = await fetch(`${appEnv().VITE_API_BASE_URL}/deliveries${path}`, {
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

export const getDeliveryRouting = (token: string) => request<DeliveryRouting>('/routing', token)
export const setDeliveryRoutingKey = (token: string, apiKey: string) => request<void>('/routing/key', token, json('PUT', { api_key: apiKey }))
export const removeDeliveryRoutingKey = (token: string) => request<void>('/routing/key', token, { method: 'DELETE' })

// Plans the courier's route on date ("YYYY-MM-DD"); courierId null: the
// stops no courier has.
export const planDeliveryRoute = (token: string, date: string, courierId: string | null) =>
  request<DeliveryRoute>(`/routes/${id(date)}/plan`, token, json('POST', { courier_id: courierId }))

// Gives the courier's deliveries without km the planned route's km.
export const fillDeliveryRouteKm = (token: string, date: string, courierId: string) =>
  request<DeliveryRouteDistances>(`/routes/${id(date)}/distances`, token, json('POST', { courier_id: courierId }))
