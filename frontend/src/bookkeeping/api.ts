import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { Chart, LedgerAccount, TaxCountry, VatCode } from './types'

const base = () => appEnv().VITE_API_BASE_URL

// GET /vat-codes: the shop's VAT codes in order.
export function listVatCodes(token: string): Promise<VatCode[]> {
  return codedRequest<VatCode[]>('GET', `${base()}/vat-codes`, token)
}

// GET /tax-countries: the countries a shop can set its tax up for.
export function listTaxCountries(token: string): Promise<TaxCountry[]> {
  return codedRequest<TaxCountry[]>('GET', `${base()}/tax-countries`, token)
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

// GET /ledger-accounts (needs Financial).
export function listLedgerAccounts(token: string): Promise<LedgerAccount[]> {
  return codedRequest<LedgerAccount[]>('GET', `${base()}/ledger-accounts`, token)
}
