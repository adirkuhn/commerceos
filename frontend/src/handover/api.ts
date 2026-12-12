import type { Handover, HandoverPackage, HandoverPackages } from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

interface Envelope<T> {
  data: T | null
  error: { code: string; message: string } | null
  meta?: HandoverPackages['meta']
}

async function send<T>(path: string, token: string, options: RequestInit = {}): Promise<Envelope<T>> {
  const res = await fetch(`${appEnv().VITE_API_BASE_URL}/handovers${path}`, {
    ...options,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, ...options.headers },
  })
  const body: Envelope<T> = await res.json()
  if (!res.ok || body.error) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body
}

const json = (method: string, body: unknown): RequestInit => ({ method, body: JSON.stringify(body) })

export interface ReadyQuery {
  handler: string
  q?: string
  page: number
  perPage: number
}

export async function listReady(token: string, query: ReadyQuery): Promise<HandoverPackages> {
  const params = new URLSearchParams({ handler: query.handler, page: String(query.page), per_page: String(query.perPage) })
  if (query.q) params.set('q', query.q)
  const body = await send<HandoverPackage[]>(`/ready?${params}`, token)
  return { data: body.data ?? [], meta: body.meta ?? { total: 0, page: query.page, per_page: query.perPage } }
}

export async function scanPackage(token: string, handler: string, code: string): Promise<HandoverPackage> {
  return (await send<HandoverPackage>('/scan', token, json('POST', { handler, code }))).data as HandoverPackage
}

export async function confirmHandover(token: string, handler: string, shipmentIds: string[]): Promise<Handover> {
  return (await send<Handover>('', token, json('POST', { handler, shipment_ids: shipmentIds }))).data as Handover
}

export async function listHandovers(token: string, since: string, handler?: string): Promise<Handover[]> {
  const params = new URLSearchParams({ since })
  if (handler) params.set('handler', handler)
  return (await send<Handover[]>(`?${params}`, token)).data ?? []
}
