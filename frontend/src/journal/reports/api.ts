import { codedRequest } from '../../settings/codedRequest'
import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'
import { downloadBlob } from '../../newsletter/download'
import type { Ageing, AgeingSide, BalanceSheet, DateRange, DocLang, FileFormat, ProfitAndLoss, StockValuation } from './types'

const api = () => appEnv().VITE_API_BASE_URL

function query(params: Record<string, string | undefined>): string {
  const out = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v) out.set(k, v)
  return `?${out}`
}

const bsQuery = (date: string, compare?: string) => query({ date, compare })
const plQuery = (r: DateRange, compare?: DateRange) => query({ from: r.from, to: r.to, compare_from: compare?.from, compare_to: compare?.to })
const ageQuery = (side: AgeingSide, date: string) => query({ side, date })

export function getBalanceSheet(token: string, date: string, compare?: string): Promise<BalanceSheet> {
  return codedRequest<BalanceSheet>('GET', `${api()}/balance-sheet${bsQuery(date, compare)}`, token)
}

export function getProfitAndLoss(token: string, r: DateRange, compare?: DateRange): Promise<ProfitAndLoss> {
  return codedRequest<ProfitAndLoss>('GET', `${api()}/profit-and-loss${plQuery(r, compare)}`, token)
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

export function exportBalanceSheet(token: string, date: string, compare: string | undefined, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/balance-sheet/export${bsQuery(date, compare)}${file(format, lang)}`, `balance-sheet.${format}`)
}

export function exportProfitAndLoss(token: string, r: DateRange, compare: DateRange | undefined, format: FileFormat, lang: DocLang): Promise<void> {
  return download(token, `${api()}/profit-and-loss/export${plQuery(r, compare)}${file(format, lang)}`, `profit-and-loss.${format}`)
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
