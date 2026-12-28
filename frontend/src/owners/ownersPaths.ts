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

// The owners' income-tax page; year and partner in the query.
export const INCOME_TAX_PATH = '/bookkeeping/income-tax'

// A year's tax figures for the deductions, to check or set.
export function taxFiguresPath(yearId: string): string {
  return `${INCOME_TAX_PATH}/figures?${new URLSearchParams({ year: yearId })}`
}

export function incomeTaxPath(yearId: string, partnerId?: string): string {
  const q = new URLSearchParams({ year: yearId })
  if (partnerId) q.set('partner', partnerId)
  return `${INCOME_TAX_PATH}?${q}`
}
