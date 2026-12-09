import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'
import type { APIResponse, CreateSalesOrderInput } from '../types'

// Draft orders (backend/api/oms/openapi.yaml, /sales-order-drafts): the
// new-order form saved as it is typed. Content is the form in the shape
// POST /sales-orders takes, possibly incomplete.

export interface OrderDraftSummary {
  id: string
  customer_name: string
  currency_code: string
  total_minor_units: number
  line_count: number
  created_at: string
  updated_at: string
}

export interface OrderDraftRecord extends OrderDraftSummary {
  content: Partial<CreateSalesOrderInput>
}

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/sales-order-drafts`
}

async function request<T>(path: string, token: string, options: RequestInit = {}): Promise<T> {
  const res = await fetch(path, {
    ...options,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, ...options.headers },
  })
  if (res.status === 204) return null as T
  const body: APIResponse<T> = await res.json()
  if (!res.ok || body.error) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body.data as T
}

export async function listOrderDrafts(token: string): Promise<OrderDraftSummary[]> {
  return (await request<OrderDraftSummary[] | null>(base(), token)) ?? []
}

export function getOrderDraft(token: string, id: string): Promise<OrderDraftRecord> {
  return request(`${base()}/${encodeURIComponent(id)}`, token)
}

export function createOrderDraft(token: string, content: Partial<CreateSalesOrderInput>): Promise<OrderDraftRecord> {
  return request(base(), token, { method: 'POST', body: JSON.stringify({ content }) })
}

export function updateOrderDraft(token: string, id: string, content: Partial<CreateSalesOrderInput>): Promise<OrderDraftRecord> {
  return request(`${base()}/${encodeURIComponent(id)}`, token, { method: 'PUT', body: JSON.stringify({ content }) })
}

export async function deleteOrderDraft(token: string, id: string): Promise<void> {
  await request<null>(`${base()}/${encodeURIComponent(id)}`, token, { method: 'DELETE' })
}
