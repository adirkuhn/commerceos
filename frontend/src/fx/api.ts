import type { APIResponse, CurrentExchangeRates, EcbFetch, ExchangeRate, ExchangeRateSettings, ExchangeRateSettingsInput } from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/fx`
}

async function request<T>(path: string, options: RequestInit, token: string): Promise<T> {
  const res = await fetch(path, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
      ...options.headers,
    },
  })
  const body: APIResponse<T> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body.data as T
}

// The rate per currency that applies on the shop's today.
export function listCurrentExchangeRates(token: string): Promise<CurrentExchangeRates> {
  return request<CurrentExchangeRates>(`${base()}/rates/current`, { method: 'GET' }, token)
}

// One currency's rates, newest first.
export function listExchangeRateHistory(token: string, currencyCode: string): Promise<ExchangeRate[]> {
  return request<ExchangeRate[]>(`${base()}/rates?currency_code=${encodeURIComponent(currencyCode)}`, { method: 'GET' }, token)
}

export function setExchangeRate(token: string, currencyCode: string, date: string, rateMicros: number): Promise<ExchangeRate> {
  return request<ExchangeRate>(`${base()}/rates/${encodeURIComponent(currencyCode)}/${date}`,
    { method: 'PUT', body: JSON.stringify({ rate_micros: rateMicros }) }, token)
}

export function deleteExchangeRate(token: string, currencyCode: string, date: string): Promise<null> {
  return request<null>(`${base()}/rates/${encodeURIComponent(currencyCode)}/${date}`, { method: 'DELETE' }, token)
}

export function getExchangeRateSettings(token: string): Promise<ExchangeRateSettings> {
  return request<ExchangeRateSettings>(`${base()}/settings`, { method: 'GET' }, token)
}

export function saveExchangeRateSettings(token: string, input: ExchangeRateSettingsInput): Promise<ExchangeRateSettings> {
  return request<ExchangeRateSettings>(`${base()}/settings`, { method: 'PUT', body: JSON.stringify(input) }, token)
}

export function fetchEcbRates(token: string): Promise<EcbFetch> {
  return request<EcbFetch>(`${base()}/ecb-fetch`, { method: 'POST' }, token)
}
