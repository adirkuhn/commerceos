import type { ExternalTaxClassLink, UpsertExternalTaxClassLinkInput, APIResponse } from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/tax`
}

async function request<T>(
  path: string,
  options: RequestInit,
  token: string,
): Promise<T> {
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

export function listExternalTaxClassLinks(token: string): Promise<ExternalTaxClassLink[]> {
  return request<ExternalTaxClassLink[]>(`${base()}/external-links`, { method: 'GET' }, token)
}

export function upsertExternalTaxClassLink(token: string, input: UpsertExternalTaxClassLinkInput): Promise<ExternalTaxClassLink> {
  return request<ExternalTaxClassLink>(`${base()}/external-links`, { method: 'PUT', body: JSON.stringify(input) }, token)
}

export function deleteExternalTaxClassLink(token: string, id: string): Promise<null> {
  return request<null>(`${base()}/external-links/${id}`, { method: 'DELETE' }, token)
}
