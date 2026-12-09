import type { VatCode } from '../bookkeeping/types'

// The VAT code a SKU is sold at: its own, else the shop's default sales
// code (the same fallback the backend uses).
export function resolveSkuVatCode(codes: VatCode[], vatCodeId: string | null | undefined): VatCode | undefined {
  return vatCodeId ? codes.find(c => c.id === vatCodeId) : codes.find(c => c.is_default)
}

export interface TaxPreview {
  exclusive: number
  inclusive: number
  ratePercent: string
  name: string
}

// The "Excl. tax / Incl. tax" hint under a price input -- the entered price
// is taken as tax-inclusive or -exclusive per the tenant's prices_include_tax.
export function computeTaxPreview(priceMinorUnits: number | null, code: VatCode | undefined, pricesIncludeTax: boolean | undefined): TaxPreview | null {
  if (!code || priceMinorUnits == null) return null
  const r = code.rate_basis_points / 10000
  const inclusiveMinor = pricesIncludeTax ? priceMinorUnits : Math.round(priceMinorUnits * (1 + r))
  const exclusiveMinor = pricesIncludeTax ? Math.round(priceMinorUnits / (1 + r)) : priceMinorUnits
  return {
    exclusive: exclusiveMinor / 100,
    inclusive: inclusiveMinor / 100,
    ratePercent: (code.rate_basis_points / 100).toFixed(2),
    name: code.name,
  }
}
