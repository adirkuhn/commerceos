import i18next from 'i18next'
import type { LedgerAccount } from '../bookkeeping/types'

// What a cost category is called in the reader's language. The chart keeps
// the names it was set up with (often Dutch); the official RGS code an
// account carries gives a translation to show beside it. Nothing when the
// account has no code, the code has no translation, or it says the same.
export function categoryHint(account: Pick<LedgerAccount, 'name' | 'taxonomy'> | undefined): string | undefined {
  if (!account?.taxonomy) return undefined
  // RGS codes are data, not keys typed in code: looked up as plain strings.
  const t = i18next.t as unknown as (key: string, options: { ns: string; defaultValue: string }) => string
  const hint = t(account.taxonomy, { ns: 'rgs', defaultValue: '' })
  if (!hint || hint.trim().toLowerCase() === account.name.trim().toLowerCase()) return undefined
  return hint
}

/** How a category reads in a picker or a list: its number and name. */
export const categoryLabel = (a: Pick<LedgerAccount, 'code' | 'name'>) => `${a.code} ${a.name}`
