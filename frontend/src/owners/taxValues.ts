import type { FinancialYear } from '../journal/types'

/** An amount as the return takes it: whole euros, rounded half away from zero. */
export function wholeEuros(minor: number): string {
  return String(Math.sign(minor) * Math.round(Math.abs(minor) / 100) || 0)
}

/**
 * The year the page opens on: the one asked for, else the latest closed
 * year (the one a return is filled in for), else the latest.
 */
export function defaultYear(years: FinancialYear[], asked: string | null): FinancialYear | undefined {
  const byId = asked ? years.find(y => y.id === asked) : undefined
  if (byId) return byId
  const sorted = [...years].sort((a, b) => b.start_date.localeCompare(a.start_date))
  return sorted.find(y => y.status === 'closed') ?? sorted[0]
}
