import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

// A phone signed in with the CommerceOS app (GET /iam/devices).
export interface Device {
  id: string
  user_id: string
  name: string
  created_at: string
  last_seen_at: string | null
  revoked_at: string | null
}

export interface DeviceAuthorization {
  code: string
  expires_at: string
}

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/iam`
}

async function request<T>(path: string, token: string, options: RequestInit = {}): Promise<T> {
  const res = await fetch(`${base()}${path}`, {
    ...options,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, ...options.headers },
  })
  const body = await res.json() as { data: T; error: { code?: string; message?: string } | null }
  if (!res.ok || body.error) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body.data
}

export function createDeviceAuthorization(token: string, codeChallenge: string, deviceName: string): Promise<DeviceAuthorization> {
  return request<DeviceAuthorization>('/devices/authorizations', token, {
    method: 'POST', body: JSON.stringify({ code_challenge: codeChallenge, device_name: deviceName }),
  })
}

export async function listDevices(token: string, all: boolean): Promise<Device[]> {
  const data = await request<{ items: Device[] }>(`/devices${all ? '?all=true' : ''}`, token)
  return data.items
}

export function revokeDevice(token: string, id: string): Promise<null> {
  return request<null>(`/devices/${encodeURIComponent(id)}`, token, { method: 'DELETE' })
}

// Signs out every phone of a user -- after lm2 confirmed their role
// changed or they were removed.
export function revokeUserDevices(token: string, userId: string): Promise<{ revoked: number }> {
  return request<{ revoked: number }>(`/users/${encodeURIComponent(userId)}/devices`, token, { method: 'DELETE' })
}
