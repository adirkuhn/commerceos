// Mirrors WooCommerce's customer/address object shape -- see the backend's
// domain/customers.Customer doc comment.
export interface Address {
  first_name?: string
  last_name?: string
  company?: string
  address_1?: string
  address_2?: string
  city?: string
  state?: string
  postcode?: string
  country?: string
  // Only meaningful on billing.
  email?: string
  phone?: string
}

// A company is named by its company name and has contact persons; a private
// customer by the person.
export type CustomerType = 'private' | 'company'

// TrackingChannel is how a customer is told about their shipments (#344).
export type TrackingChannel = 'email' | 'whatsapp' | 'both'

// ContactChange is one change in a customer's contact history.
export interface ContactChange {
  id: string
  field: 'tracking_channel' | 'phone_e164' | 'email' | 'whatsapp'
  old_value: string
  new_value: string
  actor: string
  created_at: string
}

export interface Customer {
  id: string
  tenant_id: string
  woo_customer_id?: number | null
  // #344. Optional: older fixtures omit them.
  tracking_channel?: TrackingChannel
  whatsapp_number?: string
  whatsapp_confirmed?: boolean
  // Optional: older responses and fixtures omit them.
  customer_type?: CustomerType
  // The company name for a company; else the person, billing company or email.
  display_name?: string
  company_name?: string
  // The shop's own number for the customer, unique per shop.
  client_number?: string
  kvk_number?: string
  vat_number?: string
  email: string
  first_name: string
  last_name: string
  username?: string
  role?: string
  billing?: Address
  // Where goods go: the default shipping address, or billing when
  // ship_to_billing. The addresses themselves: listShippingAddresses.
  shipping?: Address
  // Goods go to the billing address. Optional: older fixtures omit it.
  ship_to_billing?: boolean
  /** Read-only: worked out from the orders (a paid, not cancelled or refunded one). */
  is_paying_customer: boolean
  avatar_url?: string
  customer_note?: string
  // Optional: older fixtures omit it.
  invoicing?: CustomerInvoicing
  date_created: string
  date_modified: string
}

// A customer without a company name whose billing address has a company:
// what the company-name repair would fill (backend: CompanyNameCandidate).
// After a fill, billing_company is the company name it took.
export interface CompanyNameCandidate {
  id: string
  customer_type: CustomerType
  client_number: string
  // How the customer is named now.
  display_name: string
  email: string
  billing_company: string
}

export type DocumentLanguage = '' | 'en' | 'nl' | 'pt-BR'

// How a customer is invoiced. Invoices go to billing.email; empty fields
// use the shop's defaults (backend: domain/customers.Invoicing).
export interface CustomerInvoicing {
  attention: string
  // Empty: reminders go to billing.email.
  reminder_email: string
  // The customer's own account, to recognise their payments.
  iban: string
  // null: the shop's payment term.
  payment_term_days: number | null
  // '': the shop's language.
  language: DocumentLanguage
  // The invoice workflow their invoices follow; null: the shop's default.
  workflow_id?: string | null
}

export interface CustomerInput {
  woo_customer_id?: number | null
  customer_type?: CustomerType
  // Required for a company.
  company_name?: string
  // Generated when empty on create.
  client_number?: string
  kvk_number?: string
  vat_number?: string
  // Added with a new customer; the first is the main one.
  contact_persons?: ContactPersonInput[]
  // Optional: a customer needs a name, company, email or phone.
  email?: string
  first_name?: string
  last_name?: string
  username?: string
  role?: string
  billing?: Address
  // Sent: saved as the default shipping address. Left out: the
  // addresses stay as they are.
  shipping?: Address
  // Left out: unchanged (create: false).
  ship_to_billing?: boolean
  avatar_url?: string
  customer_note?: string
  // Update: left out keeps it; sent, it replaces it whole.
  invoicing?: CustomerInvoicing
}

// One of a customer's shipping addresses; exactly one is the default.
export interface ShippingAddress {
  id: string
  customer_id: string
  // Tells the addresses apart, e.g. "Warehouse".
  label: string
  first_name: string
  last_name: string
  company: string
  address_1: string
  address_2: string
  city: string
  state: string
  postcode: string
  country: string
  phone: string
  is_default: boolean
}

// address_1 is required; label at most 60 characters. is_default only
// applies when adding.
export interface ShippingAddressInput {
  label?: string
  first_name?: string
  last_name?: string
  company?: string
  address_1: string
  address_2?: string
  city?: string
  state?: string
  postcode?: string
  country?: string
  phone?: string
  is_default?: boolean
}

// Someone to deal with at a company customer.
export interface ContactPerson {
  id: string
  customer_id: string
  first_name: string
  last_name: string
  // Free text, e.g. "Purchasing".
  role: string
  email: string
  phone: string
  created_at: string
}

// A first or last name is required; the rest is optional.
export interface ContactPersonInput {
  first_name?: string
  last_name?: string
  role?: string
  email?: string
  phone?: string
}

export type WhatsAppMessageDirection = 'inbound' | 'outbound'

// One entry in a customer's WhatsApp conversation log (both inbound
// messages and outbound replies) -- see backend/domain/whatsapp.Message.
export interface WhatsAppMessage {
  id: string
  phone_e164: string
  direction: WhatsAppMessageDirection
  body: string
  created_at: string
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}

// A request to change a customer's email address (#344): the customer
// confirms the new address by a link, then staff approve or refuse it.
export type EmailChangeStatus = 'pending' | 'confirmed' | 'approved' | 'refused' | 'cancelled'

export interface EmailChange {
  id: string
  customer_id: string
  old_email: string
  new_email: string
  status: EmailChangeStatus
  expires_at: string
  requested_by: string
  confirmed_at?: string | null
  decided_at?: string | null
  decided_by: string
  reason: string
  created_at: string
}
