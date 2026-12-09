import type { DeliveryDay, DeliverySettings } from './types'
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
  const res = await fetch(path, {
    ...options,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, ...options.headers },
  })
  const body: Envelope<T> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body.data as T
}

export function getDeliverySettings(token: string): Promise<DeliverySettings> {
  return request<DeliverySettings>(`${base()}/settings`, token)
}

export function updateDeliverySettings(token: string, settings: DeliverySettings): Promise<DeliverySettings> {
  return request<DeliverySettings>(`${base()}/settings`, token, { method: 'PUT', body: JSON.stringify(settings) })
}

// One day's own deliveries; date is "YYYY-MM-DD".
export function getDeliveryDay(token: string, date: string): Promise<DeliveryDay> {
  return request<DeliveryDay>(`${base()}/days/${encodeURIComponent(date)}`, token)
}
