import { VAT_BOXES, type VatBoxName } from './types'

/** The page listing a box's records; correction: of the period's pending correction. */
export function boxPath(periodId: string, box: VatBoxName, correction = false): string {
  return `/bookkeeping/vat/${encodeURIComponent(periodId)}/boxes/${box}${correction ? '?correction=true' : ''}`
}

/** What a path after /bookkeeping/vat/ opens: a period's return, or one of its boxes. */
export function parseVatPath(path: string): { periodId: string; box: VatBoxName | null } {
  const [periodId, sub, name] = path.split('/')
  return { periodId, box: (sub === 'boxes' && VAT_BOXES.find(b => b === name)) || null }
}
