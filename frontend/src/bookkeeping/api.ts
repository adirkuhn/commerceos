import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { Chart, LedgerAccount, LedgerAccountType, LineUsage, TaxCountry, VatCode } from './types'

const base = () => appEnv().VITE_API_BASE_URL

// GET /vat-codes: the shop's VAT codes in order.
export function listVatCodes(token: string): Promise<VatCode[]> {
  return codedRequest<VatCode[]>('GET', `${base()}/vat-codes`, token)
}

// POST /vat-codes (owner/admin): a sales code of the shop's own. 422
// VAT_CODE_NAME_REQUIRED / VAT_CODE_INVALID_RATE.
export function createVatCode(token: string, name: string, rateBasisPoints: number): Promise<VatCode> {
  return codedRequest<VatCode>('POST', `${base()}/vat-codes`, token, { name, rate_basis_points: rateBasisPoints })
}

// GET /line-usage: the VAT codes and categories the shop's lines use most
// (last year, most used first; category '' is the sales account).
export function getLineUsage(token: string): Promise<LineUsage> {
  return codedRequest<LineUsage>('GET', `${base()}/line-usage`, token)
}

// GET /tax-countries: the countries a shop can set its tax up for.
export function listTaxCountries(token: string): Promise<TaxCountry[]> {
  return codedRequest<TaxCountry[]>('GET', `${base()}/tax-countries`, token)
}

// PUT /vat-codes/{id}/revenue-account (owner/admin): the revenue account a
// sales code books its turnover on; null books it on the sales account.
// The code's invoices are posted again in the background.
export function setVatCodeRevenueAccount(token: string, id: string, revenueAccountId: string | null): Promise<VatCode> {
  return codedRequest<VatCode>('PUT', `${base()}/vat-codes/${encodeURIComponent(id)}/revenue-account`, token,
    { revenue_account_id: revenueAccountId })
}

// POST /vat-codes/import: adds the country's VAT codes the shop lacks and
// makes it the shop's tax country; returns all codes. 422
// VAT_CODE_UNSUPPORTED_COUNTRY.
export function importVatCodes(token: string, country: string): Promise<VatCode[]> {
  return codedRequest<VatCode[]>('POST', `${base()}/vat-codes/import`, token, { country })
}

// GET /chart (needs Financial): set up or not, and what to start from.
export function getChart(token: string): Promise<Chart> {
  return codedRequest<Chart>('GET', `${base()}/chart`, token)
}

// POST /chart (owner/admin, once): scheme '' starts empty. 409
// CHART_ALREADY_SET_UP; 422 CHART_UNKNOWN_SCHEME / CHART_UNKNOWN_SECTION.
export function setUpChart(token: string, scheme: string, sections: string[]): Promise<LedgerAccount[]> {
  return codedRequest<LedgerAccount[]>('POST', `${base()}/chart`, token, { scheme, sections })
}

// GET /ledger-accounts (needs Financial): archived accounts included;
// with usage, what refers to each account too.
export function listLedgerAccounts(token: string, opts: { usage?: boolean } = {}): Promise<LedgerAccount[]> {
  return codedRequest<LedgerAccount[]>('GET', `${base()}/ledger-accounts${opts.usage ? '?usage=true' : ''}`, token)
}

// Two accounts of the chart that look like one account twice (the same
// name, or an RGS code only the two share). One nothing booked or issued
// names can be merged into the other (mergeLedgerAccount).
export interface LedgerAccountDuplicatePair {
  a: LedgerAccount
  b: LedgerAccount
  reasons: ('same_name' | 'same_taxonomy')[]
}

// GET /ledger-accounts/duplicates.
export function listLedgerAccountDuplicates(token: string): Promise<LedgerAccountDuplicatePair[]> {
  return codedRequest<LedgerAccountDuplicatePair[]>('GET', `${base()}/ledger-accounts/duplicates`, token)
}

// A kind of reference to a ledger account, as a merge counts them.
export type LedgerAccountMergeRef =
  | 'journal_lines' | 'order_lines' | 'quote_lines' | 'invoice_lines' | 'invoice_payments'
  | 'recurring_invoice_lines' | 'incoming_lines' | 'incoming_payments' | 'supplier_memories'
  | 'bank_accounts' | 'bank_rules' | 'bank_allocations' | 'supplier_defaults' | 'asset_accounts'
  | 'asset_depreciation_accounts' | 'asset_expense_accounts' | 'asset_proceeds_accounts'
  | 'vat_codes' | 'partner_capital_accounts' | 'partner_deposits_accounts' | 'partner_withdrawals_accounts' | 'import_links'

export interface LedgerAccountMergeCount {
  ref: LedgerAccountMergeRef
  count: number
}

// What merging from into into moves (moved, after the merge), what
// refuses it, and refusal: the error code it fails with, '' when it can
// go ahead.
export interface LedgerAccountMergePlan {
  from: LedgerAccount
  into: LedgerAccount
  moves: LedgerAccountMergeCount[]
  blocks: LedgerAccountMergeCount[]
  refusal: string
}

// GET /ledger-accounts/{id}/merge-preview?into=. 409
// LEDGER_MERGE_NOT_DUPLICATE / LEDGER_ACCOUNT_HAS_ROLE /
// LEDGER_MERGE_INTO_ARCHIVED.
export function previewLedgerAccountMerge(token: string, id: string, into: string): Promise<LedgerAccountMergePlan> {
  return codedRequest<LedgerAccountMergePlan>('GET', `${base()}/ledger-accounts/${id}/merge-preview?into=${encodeURIComponent(into)}`, token)
}

// POST /ledger-accounts/{id}/merge (owner/admin): id is merged into into
// and deleted. 409 LEDGER_MERGE_ACCOUNT_USED /
// LEDGER_MERGE_BOTH_BANK_ACCOUNTS and the preview's refusals.
export function mergeLedgerAccount(token: string, id: string, into: string): Promise<LedgerAccountMergePlan> {
  return codedRequest<LedgerAccountMergePlan>('POST', `${base()}/ledger-accounts/${id}/merge`, token, { into })
}

export interface LedgerAccountInput {
  code: string
  name: string
  type: LedgerAccountType
}

// POST /ledger-accounts (owner/admin). 409 LEDGER_ACCOUNT_CODE_TAKEN;
// 422 LEDGER_ACCOUNT_CODE_REQUIRED / _NAME_REQUIRED / _TYPE_INVALID.
export function createLedgerAccount(token: string, input: LedgerAccountInput): Promise<LedgerAccount> {
  return codedRequest<LedgerAccount>('POST', `${base()}/ledger-accounts`, token, input)
}

// PATCH /ledger-accounts/{id} (owner/admin): the type only while the
// account has no entries (409 LEDGER_ACCOUNT_TYPE_BOOKED).
export function updateLedgerAccount(token: string, id: string, patch: Partial<LedgerAccountInput>): Promise<LedgerAccount> {
  return codedRequest<LedgerAccount>('PATCH', `${base()}/ledger-accounts/${id}`, token, patch)
}

// POST /ledger-accounts/{id}/archive (owner/admin). 409
// LEDGER_ACCOUNT_HAS_ROLE.
export function archiveLedgerAccount(token: string, id: string): Promise<LedgerAccount> {
  return codedRequest<LedgerAccount>('POST', `${base()}/ledger-accounts/${id}/archive`, token)
}

// POST /ledger-accounts/{id}/restore (owner/admin).
export function restoreLedgerAccount(token: string, id: string): Promise<LedgerAccount> {
  return codedRequest<LedgerAccount>('POST', `${base()}/ledger-accounts/${id}/restore`, token)
}

// POST /chart/confirm (owner/admin): start bookkeeping on a held chart;
// everything waiting is posted. 409 CHART_ALREADY_CONFIRMED.
export function confirmChart(token: string): Promise<void> {
  return codedRequest<void>('POST', `${base()}/chart/confirm`, token)
}

// POST /chart/reset (owner/admin): remove the chart to set it up again.
// 409 CHART_RESET_BLOCKED while anything but posting used it.
export function resetChart(token: string): Promise<void> {
  return codedRequest<void>('POST', `${base()}/chart/reset`, token)
}

// DELETE /ledger-accounts/{id} (owner/admin): only an account nothing
// refers to. 409 LEDGER_ACCOUNT_IN_USE / LEDGER_ACCOUNT_HAS_ROLE.
export function deleteLedgerAccount(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${base()}/ledger-accounts/${id}`, token)
}
