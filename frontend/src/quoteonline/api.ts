// The public page where a customer answers a quote
// (backend/api/quoteonline/openapi.yaml): no login, the link's token is
// all it takes.
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

export interface PublicQuoteLine {
  description: string
  quantity_milli: number
  unit_price_minor: number
  vat_rate_basis_points: number
  amount_minor: number
}

export interface PublicQuote {
  number: string
  language: string
  quote_date: string
  valid_until: string | null
  reference: string
  shop_name: string
  shop_email: string
  customer_name: string
  currency: string
  prices_include_tax: boolean
  lines: PublicQuoteLine[]
  net_minor: number
  vat_minor: number
  gross_minor: number
  notes: string
  status: 'draft' | 'final' | 'sent' | 'accepted' | 'rejected' | 'expired'
  answerable: boolean
  answer: 'accepted' | 'rejected' | null
  answered_at: string | null
  signer_name: string
}

const base = () => `${appEnv().VITE_API_BASE_URL}/public/quotes`

async function call(path: string, init: RequestInit = {}): Promise<PublicQuote> {
  const res = await fetch(`${base()}/${path}`, { ...init, headers: { 'Content-Type': 'application/json' } })
  const body = await res.json().catch(() => ({ data: null, error: null }))
  if (!res.ok || body.error) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body.data as PublicQuote
}

export const openQuote = (token: string) => call(encodeURIComponent(token))

export const acceptQuote = (token: string, input: { name: string; email: string; signature: string }) =>
  call(`${encodeURIComponent(token)}/accept`, { method: 'POST', body: JSON.stringify(input) })

export const rejectQuote = (token: string, reason: string) =>
  call(`${encodeURIComponent(token)}/reject`, { method: 'POST', body: JSON.stringify({ reason }) })

/** Where the quote's PDF opens. */
export const quotePdfUrl = (token: string) => `${base()}/${encodeURIComponent(token)}/pdf`
