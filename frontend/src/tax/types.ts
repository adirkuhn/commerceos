export interface ExternalTaxClassLink {
  id: string
  provider: string
  // "" is a legitimate value -- e.g. WooCommerce's own Standard rate.
  external_slug: string
  vat_code_id: string
  created_at: string
  updated_at: string
}

export interface UpsertExternalTaxClassLinkInput {
  provider: string
  external_slug: string
  vat_code_id: string
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}
