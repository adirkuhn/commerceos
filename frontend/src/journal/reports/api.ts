import { codedRequest } from '../../settings/codedRequest'
import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'
import { downloadBlob } from '../../newsletter/download'
import type {
  Ageing, AgeingSide, AssetRegister, BalanceSheet, CashFlow, DateRange, DocLang, FileFormat, Grain, PartySide, PartyTotals, ProfitAndLoss, RevenueAndCosts,
  StockValuation, VatByCode,
} from './types'

const api = () => appEnv().VITE_API_BASE_URL

function query(params: Record<string, string | undefined>): string {
  const out = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v) out.set(k, v)
  return `?${out}`
}

// bsQuery asks for a balance sheet column per date, plQuery for a profit
// and loss column per period, in the order given.
function bsQuery(dates: string[]): string {
  const out = new URLSearchParams()
  for (const d of dates) out.append('date', d)
  return `?${out}`
}

function plQuery(ranges: DateRange[]): string {
  const out = new URLSearchParams()
  for (const r of ranges) {
    out.append('from', r.from)
    out.append('to', r.to)
  }
  return `?${out}`
}
const ageQuery = (side: AgeingSide, date: string) => query({ side, date })

export function getBalanceSheet(token: string, dates: string[]): Promise<BalanceSheet> {
  return codedRequest<BalanceSheet>('GET', `${api()}/balance-sheet${bsQuery(dates)}`, token)
}

export function getProfitAndLoss(token: string, ranges: DateRange[]): Promise<ProfitAndLoss> {
  return codedRequest<ProfitAndLoss>('GET', `${api()}/profit-and-loss${plQuery(ranges)}`, token)
}

export function getAgeing(token: string, side: AgeingSide, date: string): Promise<Ageing> {
  return codedRequest<Ageing>('GET', `${api()}/ageing${ageQuery(side, date)}`, token)
}

// download fetches a file with the token and hands it to the browser.
async function download(token: string, url: string, fallback: string): Promise<void> {
  const res = await fetch(url, { headers: { Authorization: `Bearer ${token}` } })
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  const name = /filename="?([^";]+)"?/.exec(res.headers.get('Content-Disposition') ?? '')?.[1] ?? fallback
  downloadBlob(await res.blob(), name)
}

const file = (format: FileFormat, lang: DocLang) => `&format=${format}&lang=${encodeURIComponent(lang)}`

export function exportBalanceSheet(token: string, dates: string[], format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/balance-sheet/export${bsQuery(dates)}${file(format, lang)}`, `balance-sheet.${format}`)
}

export function exportProfitAndLoss(token: string, ranges: DateRange[], format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/profit-and-loss/export${plQuery(ranges)}${file(format, lang)}`, `profit-and-loss.${format}`)
}

export function exportAgeing(token: string, side: AgeingSide, date: string, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/ageing/export${ageQuery(side, date)}${file(format, lang)}`, `ageing.${format}`)
}

/** The financial year as an XAF 3.2 audit file. */
export function exportAuditFile(token: string, yearId: string, lang: DocLang): Promise<void> {
  return download(token, `${api()}/financial-years/${encodeURIComponent(yearId)}/auditfile?lang=${encodeURIComponent(lang)}`, 'auditfile.xaf')
}

export function getStockValuation(token: string, date: string): Promise<StockValuation> {
  return codedRequest<StockValuation>('GET', `${api()}/stock-valuation${query({ date })}`, token)
}

export function exportStockValuation(token: string, date: string, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/stock-valuation/export${query({ date })}${file(format, lang)}`, `stock-valuation.${format}`)
}

const rangeQuery = (r: DateRange) => query({ from: r.from, to: r.to })
const trendQuery = (r: DateRange, grain: Grain, compare: boolean) =>
  query({ from: r.from, to: r.to, grain, compare: compare ? 'true' : undefined })
const partyQuery = (side: PartySide, r: DateRange) => query({ side, from: r.from, to: r.to })

export function getCashFlow(token: string, r: DateRange): Promise<CashFlow> {
  return codedRequest<CashFlow>('GET', `${api()}/cash-flow${rangeQuery(r)}`, token)
}

export function exportCashFlow(token: string, r: DateRange, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/cash-flow/export${rangeQuery(r)}${file(format, lang)}`, `cash-flow.${format}`)
}

export function getRevenueAndCosts(token: string, r: DateRange, grain: Grain, compare: boolean): Promise<RevenueAndCosts> {
  return codedRequest<RevenueAndCosts>('GET', `${api()}/revenue-and-costs${trendQuery(r, grain, compare)}`, token)
}

export function exportRevenueAndCosts(token: string, r: DateRange, grain: Grain, compare: boolean, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/revenue-and-costs/export${trendQuery(r, grain, compare)}${file(format, lang)}`, `revenue-and-costs.${format}`)
}

export function getPartyTotals(token: string, side: PartySide, r: DateRange): Promise<PartyTotals> {
  return codedRequest<PartyTotals>('GET', `${api()}/party-totals${partyQuery(side, r)}`, token)
}

export function exportPartyTotals(token: string, side: PartySide, r: DateRange, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/party-totals/export${partyQuery(side, r)}${file(format, lang)}`, `${side}.${format}`)
}

export function getVatByCode(token: string, r: DateRange): Promise<VatByCode> {
  return codedRequest<VatByCode>('GET', `${api()}/vat-by-code${rangeQuery(r)}`, token)
}

export function exportVatByCode(token: string, r: DateRange, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/vat-by-code/export${rangeQuery(r)}${file(format, lang)}`, `vat-by-code.${format}`)
}

export function getAssetRegister(token: string, r: DateRange): Promise<AssetRegister> {
  return codedRequest<AssetRegister>('GET', `${api()}/fixed-asset-register${rangeQuery(r)}`, token)
}

export function exportAssetRegister(token: string, r: DateRange, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/fixed-asset-register/export${rangeQuery(r)}${file(format, lang)}`, `fixed-asset-register.${format}`)
}
