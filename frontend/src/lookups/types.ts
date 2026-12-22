// Mirrors backend/api/lookups/openapi.yaml.

// Where KVK searches go: the official API, the experimental website
// search, or '' when KVK can't be searched.
export type KvkSource = '' | 'api' | 'website'

export interface LookupAvailability {
  vies: boolean
  kvk: boolean
  kvk_source: KvkSource
}

export type KvkEnvironment = 'production' | 'test'

export interface LookupSettingsInput {
  vies_enabled: boolean
  kvk_enabled: boolean
  kvk_environment: KvkEnvironment
}

export interface LookupSettings extends LookupSettingsInput {
  // KVK is on and has a key.
  kvk_ready: boolean
  kvk_key_set_at: string | null
  // Identifies the key without showing it; '' without one.
  kvk_key_fingerprint: string
  // The experimental KVK website search is on; used only without the API.
  kvk_website_enabled: boolean
  kvk_source: KvkSource
}

export interface VatCheck {
  vat_number: string
  valid: boolean
  // As VIES registers them; empty when invalid or not shared.
  name: string
  address: string
  checked_at: string
}

export interface KvkResult {
  kvk_number: string
  establishment_number: string
  name: string
  street: string
  city: string
  main: boolean
}

export interface KvkAddress {
  street: string
  // With its letter and addition, e.g. 12a-2.
  house_number: string
  postal_code: string
  city: string
  // ISO 3166-1 alpha-2; '' for a country abroad KVK only names.
  country: string
}

export interface KvkProfile {
  kvk_number: string
  establishment_number: string
  name: string
  trade_names: string[]
  legal_form: string
  address: KvkAddress
}
