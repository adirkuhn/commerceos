import type { PromotionLineInput } from './types'

export type LineDiscount = Pick<PromotionLineInput, 'discount_type' | 'discount_value'>

/** The sale price a line gives a SKU -- same rule as the backend's apply
 *  step: a fixed_price never raises the price, and nothing goes below one
 *  cent. */
export function previewSalePrice(regularMinorUnits: number, line: LineDiscount): number {
  let price = regularMinorUnits
  switch (line.discount_type) {
    case 'fixed_price': price = Math.min(line.discount_value, regularMinorUnits); break
    case 'percentage': price = regularMinorUnits - Math.floor(regularMinorUnits * line.discount_value / 10000); break
    case 'fixed_amount': price = regularMinorUnits - line.discount_value; break
  }
  return Math.max(price, 1)
}

/** Why a sale price deserves a second look (none blocks saving, except
 *  nothingLeft, which the backend refuses):
 *  belowCost -- sells at a loss; deepCut -- under half the regular price;
 *  nothingLeft -- an amount off of the whole price or more. */
export type SalePriceWarning = 'belowCost' | 'deepCut' | 'nothingLeft'

export function salePriceWarnings({ regular, sale, cost, amountOff }: {
  regular: number
  sale: number
  cost: number | null
  // The amount off, for a fixed_amount line.
  amountOff?: number
}): SalePriceWarning[] {
  const warnings: SalePriceWarning[] = []
  if (amountOff !== undefined && amountOff >= regular) warnings.push('nothingLeft')
  if (cost !== null && sale < cost) warnings.push('belowCost')
  if (sale * 2 < regular) warnings.push('deepCut')
  return warnings
}
