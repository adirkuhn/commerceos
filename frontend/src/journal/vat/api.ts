import { codedRequest } from '../../settings/codedRequest'
import { CodedApiError } from '../../api/codedApiError'
import { appEnv } from '../../config/appEnv'
import { downloadBlob } from '../../newsletter/download'
import type { IcpListing, Oss, OssQuarter, OssRate, VatBoxLinesPage, VatBoxLinesQuery, VatBoxName, VatReturn, VatReturnSummary } from './types'

const api = () => appEnv().VITE_API_BASE_URL
const period = (id: string) => `${api()}/vat-returns/${encodeURIComponent(id)}`

export function listVatReturns(token: string): Promise<VatReturnSummary[]> {
  return codedRequest<VatReturnSummary[]>('GET', `${api()}/vat-returns`, token)
}

/**
 * Marks period throughPeriodId and every earlier unfiled period as filed
 * outside CommerceOS (owner only); they are locked. Returns the list.
 */
export function fileVatReturnsElsewhere(token: string, throughPeriodId: string): Promise<VatReturnSummary[]> {
  return codedRequest<VatReturnSummary[]>('POST', `${api()}/vat-returns/filed-elsewhere`, token, { through_period_id: throughPeriodId })
}

export function getVatReturn(token: string, id: string): Promise<VatReturn> {
  return codedRequest<VatReturn>('GET', period(id), token)
}

/** Marks the return filed; its period is locked from then on. */
export function fileVatReturn(token: string, id: string): Promise<VatReturn> {
  return codedRequest<VatReturn>('POST', `${period(id)}/file`, token)
}

/** Files the pending correction of a filed period. */
export function fileVatCorrection(token: string, id: string): Promise<VatReturn> {
  return codedRequest<VatReturn>('POST', `${period(id)}/correction`, token)
}

/** A page of the records counted in a box, oldest first. */
export async function listBoxLines(token: string, id: string, box: VatBoxName, q: VatBoxLinesQuery): Promise<VatBoxLinesPage> {
  const query = new URLSearchParams(Object.entries(q).map(([k, v]) => [k, String(v)]))
  const res = await fetch(`${period(id)}/boxes/${box}/lines?${query}`, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || !envelope || envelope.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

export function getIcp(token: string, id: string): Promise<IcpListing> {
  return codedRequest<IcpListing>('GET', `${period(id)}/icp`, token)
}

export function getOss(token: string): Promise<Oss> {
  return codedRequest<Oss>('GET', `${api()}/oss`, token)
}

export function setOssRegistration(token: string, registered: boolean): Promise<Oss> {
  return codedRequest<Oss>('PUT', `${api()}/oss/registration`, token, { registered })
}

export function setOssRate(token: string, id: string, rateBasisPoints: number): Promise<OssRate> {
  return codedRequest<OssRate>('PUT', `${api()}/oss/rates/${encodeURIComponent(id)}`, token, { rate_basis_points: rateBasisPoints })
}

export function fileOssReturn(token: string, start: string): Promise<OssQuarter> {
  return codedRequest<OssQuarter>('POST', `${api()}/oss/returns/${start}/file`, token)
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

/** The return as PDF or CSV, its box labels in lang. */
export function exportVatReturn(token: string, id: string, format: 'pdf' | 'csv', lang: string): Promise<void> {
  return download(token, `${period(id)}/export?format=${format}&lang=${encodeURIComponent(lang)}`, `vat-return.${format}`)
}

export function exportIcp(token: string, id: string): Promise<void> {
  return download(token, `${period(id)}/icp/export`, 'icp.csv')
}

export function exportOss(token: string, start: string): Promise<void> {
  return download(token, `${api()}/oss/returns/${start}/export`, 'oss.csv')
}
