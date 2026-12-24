// A line's unit price is exact to 4 decimals (fuel and energy are priced
// per litre or kWh to 3 or 4): ten-thousandths of the currency, 1.879 is
// 18790. Amounts stay in cents (parseMinor); only unit prices are finer.

const UNIT_PRICE = /^-?\d+([.,]\d{1,4})?$/

// Half away from zero, as the backend rounds.
function roundDiv(n: number, d: number): number {
  // "|| 0" turns -0 into 0, which would print as -€0.00.
  return Math.sign(n) * Math.round(Math.abs(n) / d) || 0
}

/** The price typed, with a dot or a comma and up to 4 decimals; null when it does not read. */
export function parseUnitPrice(text: string): number | null {
  const s = text.trim()
  if (!UNIT_PRICE.test(s)) return null
  const negative = s.startsWith('-')
  const [whole, frac = ''] = s.replace('-', '').split(/[.,]/)
  const value = Number(whole) * 10000 + Number(frac.padEnd(4, '0'))
  return negative ? -value : value
}

/** The price as typed: 2 to 4 decimals, as many as it has ("1.879", "1.88", "10.00"). */
export function formatUnitPrice(e4: number): string {
  const sign = e4 < 0 ? '-' : ''
  const abs = Math.abs(e4)
  let frac = String(abs % 10000).padStart(4, '0').replace(/0+$/, '')
  while (frac.length < 2) frac += '0'
  return `${sign}${Math.floor(abs / 10000)}.${frac}`
}

/** The price to the cent, half away from zero. */
export function centsOf(e4: number): number {
  return roundDiv(e4, 100)
}

/** Quantity (thousandths) x the exact price, rounded once to the cent. */
export function lineAmountE4(quantityMilli: number, e4: number): number {
  return roundDiv(quantityMilli * e4, 100000)
}

/** A line's exact price from the API; one without unit_price is in whole cents. */
export function unitPriceE4Of(l: { unit_price_minor: number; unit_price?: string }): number {
  const exact = l.unit_price ? parseUnitPrice(l.unit_price) : null
  return exact ?? l.unit_price_minor * 100
}

/** The price fields a line input sends: the exact price, and its cents for older readers. */
export function unitPriceFields(e4: number): { unit_price_minor: number; unit_price: string } {
  return { unit_price_minor: centsOf(e4), unit_price: formatUnitPrice(e4) }
}
