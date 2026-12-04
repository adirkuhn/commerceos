import type { APIResponse } from '../types'
import type { FinancialOverview } from './types'
import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'

export async function getFinancialOverview(token: string): Promise<FinancialOverview> {
  const res = await fetch(`${appEnv().VITE_API_BASE_URL}/financial-overview`, {
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
  })
  const body: APIResponse<FinancialOverview> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body.data as FinancialOverview
}
