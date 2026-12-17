// formatMoney renders an integer minor-units amount (cents) as a localized
// currency string -- the one formatter every screen uses, so an amount
// looks the same everywhere. fallbackCurrency covers a record with no
// currency code yet; a code Intl doesn't know falls back to "12.50 XYZ"
// rather than throwing. locale, when given, formats in that language
// instead of the browser's. maxDecimals lets a price that is not whole
// cents (1.826) show up to that many decimals.
export function formatMoney(minorUnits: number, currencyCode: string, fallbackCurrency = 'USD', locale?: string, maxDecimals?: number): string {
  try {
    const digits = maxDecimals ? { maximumFractionDigits: maxDecimals } : {}
    return new Intl.NumberFormat(locale, { style: 'currency', currency: currencyCode || fallbackCurrency, ...digits }).format(minorUnits / 100)
  } catch {
    return `${(minorUnits / 100).toFixed(2)} ${currencyCode}`
  }
}
