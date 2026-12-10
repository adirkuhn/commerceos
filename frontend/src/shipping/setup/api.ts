import type { Carrier, MethodMapping, MethodMappingInput, ShippingProvider, ShippingSuggestion } from './types'
import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'

interface Envelope<T> {
  data: T | null
  error: { code: string; message: string } | null
}

async function request<T>(path: string, token: string, options: RequestInit = {}): Promise<T> {
  const res = await fetch(`${appEnv().VITE_API_BASE_URL}/shipping${path}`, {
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

export const listCarriers = (token: string) => request<Carrier[]>('/carriers', token)
export const createCarrier = (token: string, name: string) => request<Carrier>('/carriers', token, json('POST', { name }))
export const renameCarrier = (token: string, key: string, name: string) => request<Carrier>(`/carriers/${id(key)}`, token, json('PUT', { name }))
export const deleteCarrier = (token: string, key: string) => request<void>(`/carriers/${id(key)}`, token, { method: 'DELETE' })

export const listShippingProviders = (token: string) => request<ShippingProvider[]>('/providers', token)
export const setShippingProviderEnabled = (token: string, providerId: string, enabled: boolean) =>
  request<ShippingProvider[]>(`/providers/${id(providerId)}`, token, json('PUT', { enabled }))

export const listMethodMappings = (token: string) => request<MethodMapping[]>('/method-mappings', token)
export const createMethodMapping = (token: string, input: MethodMappingInput) => request<MethodMapping>('/method-mappings', token, json('POST', input))
export const updateMethodMapping = (token: string, mappingId: string, input: MethodMappingInput) =>
  request<MethodMapping>(`/method-mappings/${id(mappingId)}`, token, json('PUT', input))
export const deleteMethodMapping = (token: string, mappingId: string) =>
  request<void>(`/method-mappings/${id(mappingId)}`, token, { method: 'DELETE' })

export const suggestShipping = (token: string, shippingMethod: string) =>
  request<ShippingSuggestion>(`/method-mappings/suggestion?shipping_method=${id(shippingMethod)}`, token)
