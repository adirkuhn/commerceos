import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import type { KvkProfile, KvkResult, LookupAvailability, LookupSettings, LookupSettingsInput, VatCheck } from './types'

const api = () => appEnv().VITE_API_BASE_URL

/** Which lookups the shop's people can use now. */
export const getLookupAvailability = (token: string) =>
  codedRequest<LookupAvailability>('GET', `${api()}/lookups`, token)

/** The shop's lookup set-up (owners and admins). */
export const getLookupSettings = (token: string) =>
  codedRequest<LookupSettings>('GET', `${api()}/lookup-settings`, token)
export const saveLookupSettings = (token: string, input: LookupSettingsInput) =>
  codedRequest<LookupSettings>('PUT', `${api()}/lookup-settings`, token, input)
/** Keeps the KVK API key, sealed; it is never shown again. */
export const setKvkKey = (token: string, apiKey: string) =>
  codedRequest<LookupSettings>('PUT', `${api()}/lookup-settings/kvk-key`, token, { api_key: apiKey })
export const removeKvkKey = (token: string) =>
  codedRequest<LookupSettings>('DELETE', `${api()}/lookup-settings/kvk-key`, token)
/** Tries the key with KVK; resolves when KVK accepts it. */
export const testKvkKey = (token: string) =>
  codedRequest<null>('POST', `${api()}/lookup-settings/kvk-key/test`, token)
/** Switches the experimental KVK website search on or off. */
export const setKvkWebsiteSearch = (token: string, enabled: boolean) =>
  codedRequest<LookupSettings>('PUT', `${api()}/lookup-settings/kvk-website`, token, { enabled })
/** Tries the KVK website search from the server; resolves when it answers with results. */
export const checkKvkWebsiteSearch = (token: string) =>
  codedRequest<null>('POST', `${api()}/lookup-settings/kvk-website/check`, token)

/** Asks VIES about a VAT number; the answer is kept for the number. */
export const checkVatNumber = (token: string, vatNumber: string) =>
  codedRequest<VatCheck>('POST', `${api()}/vat-checks`, token, { vat_number: vatNumber })
/** The latest answer kept for a number; rejects with VAT_CHECK_NOT_FOUND when never checked. */
export const getVatCheck = (token: string, vatNumber: string) =>
  codedRequest<VatCheck>('GET', `${api()}/vat-checks/${encodeURIComponent(vatNumber)}`, token)

/** Searches the KVK register by KVK number or name. */
export const searchKvk = (token: string, q: string) =>
  codedRequest<KvkResult[] | null>('GET', `${api()}/kvk/search?q=${encodeURIComponent(q)}`, token).then(r => r ?? [])
/** A business's details to fill a form with. */
export const getKvkProfile = (token: string, kvkNumber: string, establishmentNumber?: string) => {
  const q = establishmentNumber ? `?establishment_number=${encodeURIComponent(establishmentNumber)}` : ''
  return codedRequest<KvkProfile>('GET', `${api()}/kvk/profiles/${encodeURIComponent(kvkNumber)}${q}`, token)
}

/** A VAT number as the shop keeps it: capitals, only letters and digits. */
export function normalizeVatNumber(s: string): string {
  return s.toUpperCase().replace(/[^A-Z0-9]/g, '')
}
