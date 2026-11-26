import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { Chart, LedgerAccount, VatCode } from './types'

const base = () => appEnv().VITE_API_BASE_URL

// GET /vat-codes (needs Invoices): the shop's VAT codes in order.
export function listVatCodes(token: string): Promise<VatCode[]> {
  return codedRequest<VatCode[]>('GET', `${base()}/vat-codes`, token)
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

// GET /ledger-accounts (needs Financial).
export function listLedgerAccounts(token: string): Promise<LedgerAccount[]> {
  return codedRequest<LedgerAccount[]>('GET', `${base()}/ledger-accounts`, token)
}
