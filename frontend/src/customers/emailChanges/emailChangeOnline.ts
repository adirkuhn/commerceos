// The public page where a customer confirms a new email address
// (backend/api/emailchangeonline/openapi.yaml, #344): no login, the
// link's token is all it takes.
import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'

/** The token in a /e/{token} address; '' for any other. */
export function emailChangeToken(pathname: string): string {
  const m = /^\/e\/([A-Za-z0-9_-]+)\/?$/.exec(pathname)
  return m ? m[1] : ''
}

export async function confirmEmailChange(token: string): Promise<void> {
  const res = await fetch(`${appEnv().VITE_API_BASE_URL}/public/email-changes/${encodeURIComponent(token)}/confirm`,
    { method: 'POST', headers: { 'Content-Type': 'application/json' } })
  const body = await res.json().catch(() => ({ data: null, error: null }))
  if (!res.ok || body.error) throw CodedApiError.fromEnvelope(body.error, res.status)
}
