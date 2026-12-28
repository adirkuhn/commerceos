// Where the owners pages are, under the books.
export const PARTNERS_PATH = '/bookkeeping/partners'

export function partnerPath(id: string): string {
  return `${PARTNERS_PATH}/${encodeURIComponent(id)}`
}

export function partnerEditPath(id: string): string {
  return `${partnerPath(id)}/edit`
}

// A financial year's profit split.
export function profitSplitPath(yearId: string): string {
  return `/bookkeeping/profit-split/${encodeURIComponent(yearId)}`
}
