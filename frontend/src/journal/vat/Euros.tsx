import { Money } from '../../format/amountVisibility'

// Whole euros of a box, shown like any amount.
export function Euros({ n }: { n: number }) {
  return <Money minor={n * 100} currency="EUR" />
}
