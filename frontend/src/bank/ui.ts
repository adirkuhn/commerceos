import i18next from 'i18next'

// Shared classes of the bank screens.
export const label = 'block text-2xs font-medium text-ink-4 mb-0.5'
export const input = 'w-full rounded-md border border-line bg-raised px-2 py-1.5 text-xs text-ink disabled:opacity-60'
export const primary = 'flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50'
export const secondary = 'flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50'
export const overlay = 'fixed inset-0 z-50 flex items-center justify-center p-4'
export const backdrop = 'absolute inset-0 dark:bg-black/60 bg-black/30'
export const panel = 'relative w-full bg-raised rounded-xl shadow-2xl border border-line p-5 max-h-[90vh] overflow-auto'

/** Minor units as an editable amount ("1250.00"), without sign. */
export function amountText(minor: number): string {
  return (Math.abs(minor) / 100).toFixed(2)
}

/** An API error code's text in the admin's language, else the code. */
export function errorCodeText(code: string): string {
  return i18next.exists(`errors:${code}`) ? i18next.t(`errors:${code}` as 'errors:INTERNAL') : code
}
