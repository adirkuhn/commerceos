// Mirrors backend/api/settings/openapi.yaml (CompanyProfile / CompanyProfileInput).
export interface CompanyAddress {
  street: string
  house_number: string
  postal_code: string
  city: string
  country: string // ISO 3166-1 alpha-2
}

export interface CompanyProfileInput {
  legal_name: string
  trading_name: string
  vat_number: string
  chamber_of_commerce: string
  email: string
  phone: string
  address: CompanyAddress
  iban: string
  bank_account_name: string
  bic: string
  website: string
  legal_form: string
  // KVK establishment number (vestigingsnummer): 12 digits, or ''.
  establishment_number: string
  // Dutch small business scheme (KOR): invoices carry no VAT.
  small_business_scheme: boolean
}

export interface CompanyProfile extends CompanyProfileInput {
  updated_at: string
}

export type CompanyProfileField = 'legal_name' | 'email' | 'vat_number' | 'iban' | 'address.country' | 'bic' | 'website' | 'establishment_number'
