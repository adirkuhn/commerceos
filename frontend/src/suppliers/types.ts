export type SupplierStatus = 'active' | 'inactive'

export interface Supplier {
  id: string
  tenant_id: string
  name: string
  email: string
  phone: string
  country: string
  lead_time_days?: number | null
  // Days the supplier gives to pay, for incoming documents' due dates.
  payment_term_days?: number | null
  // The cost category its incoming documents' lines get by default.
  default_ledger_account_id?: string | null
  status: SupplierStatus
  notes: string
  // Optional: older fixtures omit it.
  details?: SupplierDetails
  created_at: string
  updated_at: string
}

// What incoming invoices and payments need from a supplier (backend:
// domain/suppliers.Details). The country is Supplier.country.
export interface SupplierDetails {
  address_1: string
  address_2: string
  postcode: string
  city: string
  vat_number: string
  kvk_number: string
  iban: string
  bic: string
}

export interface SupplierInput {
  name: string
  email?: string
  phone?: string
  country?: string
  lead_time_days?: number | null
  payment_term_days?: number | null
  default_ledger_account_id?: string | null
  status: SupplierStatus
  notes?: string
  // Update: left out keeps them; sent, they replace them whole.
  details?: SupplierDetails
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}
