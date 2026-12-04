export interface SearchProductResult {
  id: string
  name: string
  slug: string
}

export interface SearchSupplierResult {
  id: string
  name: string
  email?: string
}

export interface SearchCustomerResult {
  id: string
  first_name: string
  last_name: string
  email?: string
  // The company name for a company; else the person, billing company or email.
  // Optional: older responses and fixtures omit them.
  display_name?: string
  customer_type?: 'private' | 'company'
  company_name?: string
  client_number?: string
}

export interface SearchSalesOrderResult {
  id: string
  number: string
  billing_first_name?: string
  billing_last_name?: string
  status: string
}

export interface SearchJournalEntryResult {
  id: string
  date: string
  description: string
  kind: string
}

export interface SearchIncomingDocumentResult {
  id: string
  kind: string
  status: string
  reference: string
  supplier_name: string
  document_date?: string | null
}

export interface SearchBankTransactionResult {
  id: string
  // The financial account the transaction is on.
  account_id: string
  booking_date: string
  amount_minor: number
  counterparty_name: string
  description: string
}

export interface GlobalSearchResult {
  products: SearchProductResult[]
  suppliers: SearchSupplierResult[]
  customers: SearchCustomerResult[]
  sales_orders: SearchSalesOrderResult[]
  // The Financial module's kinds: empty while it is off. Optional, as
  // older responses and fixtures omit them.
  journal_entries?: SearchJournalEntryResult[]
  incoming_documents?: SearchIncomingDocumentResult[]
  bank_transactions?: SearchBankTransactionResult[]
}

export interface APIResponse<T> {
  data: T | null
  error: { code: string; message: string } | null
}
