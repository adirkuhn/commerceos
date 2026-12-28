import { codedRequest } from '../../settings/codedRequest'
import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'
import type { SuspenseSummary, WaitingPaymentFilter, WaitingPaymentKind, WaitingPaymentPage } from './types'

const api = () => appEnv().VITE_API_BASE_URL

/** The suspense account's balance and what explains it. */
export function getSuspenseAccount(token: string): Promise<SuspenseSummary> {
  return codedRequest<SuspenseSummary>('GET', `${api()}/suspense-account`, token)
}

/** A page of the payments that wait for their bank transaction, newest first. */
export async function listWaitingPayments(token: string, filter: WaitingPaymentFilter): Promise<WaitingPaymentPage> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v !== undefined && v !== '') params.set(k, String(v))
  const res = await fetch(`${api()}/waiting-payments?${params}`, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

/** Books a waiting payment on another account: no bank transaction will come. */
export function bookElsewhere(token: string, kind: WaitingPaymentKind, paymentId: string, ledgerAccountId: string): Promise<void> {
  return codedRequest<void>('PUT', `${api()}/waiting-payments/${kind}/${encodeURIComponent(paymentId)}/account`, token,
    { ledger_account_id: ledgerAccountId })
}
