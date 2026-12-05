import type { APIResponse } from '../dashboard/types'
import type { SetupChecklist } from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

async function call(token: string, path: string, method: string): Promise<SetupChecklist> {
  const res = await fetch(`${appEnv().VITE_API_BASE_URL}${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
  })
  const body: APIResponse<SetupChecklist> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body.data as SetupChecklist
}

export const getSetupChecklist = (token: string) => call(token, '/setup-checklist', 'GET')
export const dismissSetupChecklist = (token: string) => call(token, '/setup-checklist/dismissal', 'PUT')
export const restoreSetupChecklist = (token: string) => call(token, '/setup-checklist/dismissal', 'DELETE')
export const keepSetupModules = (token: string) => call(token, '/setup-checklist/modules-kept', 'POST')
