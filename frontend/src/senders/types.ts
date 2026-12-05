export interface SenderLogo {
  content_type: 'image/png' | 'image/jpeg'
  /** Base64. */
  data: string
}

export interface SenderAddress {
  street: string
  house_number: string
  postal_code: string
  city: string
  country: string
}

/** A sender identity as typed. Every detail but the trading name may be
 * left empty: the company profile's is printed then. */
export interface SenderIdentityInput {
  trading_name: string
  legal_name: string
  vat_number: string
  chamber_of_commerce: string
  address: SenderAddress
  email: string
  reply_to: string
  phone: string
  website: string
  iban: string
  bic: string
  bank_account_name: string
  logo: SenderLogo | null
}

/** A trading name the shop's documents can go out as. */
export interface SenderIdentity extends SenderIdentityInput {
  id: string
  archived_at: string | null
  created_at: string
  updated_at: string
}
