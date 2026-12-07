import { codedRequest, CodedApiError } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { Administration, ContactReview, Decision, MoneybirdImport, PartyKind } from './types'

const url = (path = '') => `${appEnv().VITE_API_BASE_URL}/moneybird-import${path}`

/** The shop's latest import from Moneybird; null before the first. */
export async function getImport(token: string): Promise<MoneybirdImport | null> {
  try {
    return await codedRequest<MoneybirdImport>('GET', url(), token)
  } catch (err) {
    if (err instanceof CodedApiError && (err.code === 'NOT_FOUND' || err.code === 'MONEYBIRD_IMPORT_NOT_FOUND')) return null
    throw err
  }
}

/** The administrations an API token can read. The token is not kept. */
export function listAdministrations(token: string, apiToken: string): Promise<Administration[]> {
  return codedRequest<Administration[]>('POST', url('/administrations'), token, { token: apiToken })
}

export function startImport(token: string, apiToken: string, administrationId: string): Promise<MoneybirdImport> {
  return codedRequest<MoneybirdImport>('POST', url(), token, { token: apiToken, administration_id: administrationId })
}

export function cancelImport(token: string): Promise<MoneybirdImport> {
  return codedRequest<MoneybirdImport>('POST', url('/cancel'), token)
}

export function resumeImport(token: string, apiToken: string): Promise<MoneybirdImport> {
  return codedRequest<MoneybirdImport>('POST', url('/resume'), token, { token: apiToken })
}

/** Merges a held contact into the record it was held against, or adds it new. */
export function decideContact(token: string, kind: PartyKind, sourceId: string, decision: Decision): Promise<ContactReview> {
  return codedRequest<ContactReview>('POST', url(`/reviews/${kind}/${encodeURIComponent(sourceId)}/decision`), token, { decision })
}
