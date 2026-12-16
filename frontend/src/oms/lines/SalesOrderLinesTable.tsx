import { useTranslation } from 'react-i18next'
import { formatRate } from '../../bookkeeping/format'
import { Money } from '../../format/amountVisibility'
import { EntityLink } from '../../entities/EntityLink'
import { LineChangeNotes } from '../lineChanges/LineChangeNotes'
import { SoldExpiryNote } from '../SoldExpiryNote'
import type { SalesOrderLineChange, SalesOrderLineItem } from '../types'
import { lineMoney, linesIncludeTax } from './lineMoney'

interface SalesOrderLinesTableProps {
  lines: SalesOrderLineItem[]
  changesByLine: Map<string, SalesOrderLineChange[]>
  currency: string
  // The shop's VAT codes' rates (basis points) by id, to show each line's.
  rates?: Map<string, number>
}

// The VAT rate of a line: its VAT code's rate (rates, by code id), else --
// a line without a code, or before the codes are in -- the rate worked
// out from its money to the nearest half percent, which rounding on small
// amounts can put off (€0.18 VAT in €2.00 at 9% works out to 10%); null
// without an amount to work it out from.
export function lineRate(exclTax: number, tax: number, vatCodeId?: string | null, rates?: Map<string, number>): number | null {
  const coded = vatCodeId ? rates?.get(vatCodeId) : undefined
  if (coded !== undefined) return coded
  if (exclTax === 0) return null
  return Math.round((tax / exclTax) * 200) * 50
}

// The order's lines as on its confirmation: what was sold, quantity, unit
// price and amount, and the VAT rate -- with what picking and packing
// changed under each line. Prices show as the order was entered: with VAT
// when its prices include VAT, else without.
export function SalesOrderLinesTable({ lines, changesByLine, currency, rates }: SalesOrderLinesTableProps) {
  const { t, i18n } = useTranslation(['orders', 'common', 'documents'])
  const th = 'text-right pb-2 pl-2 text-2xs font-semibold text-ink'
  const inclusive = linesIncludeTax(lines)
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b-2 border-ink">
            <th className="text-left pb-2 text-2xs font-semibold text-ink">{t('detail.description')}</th>
            <th className={th}>{t('detail.qty')}</th>
            <th className={th}>{t(inclusive ? 'detail.unitPriceInclVat' : 'detail.unitPrice')}</th>
            <th className={th}>{t('detail.vat')}</th>
            <th className={th}>{t(inclusive ? 'detail.amountInclVat' : 'detail.amount')}</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-line/60">
          {lines.map(li => {
            const money = lineMoney(li)
            const rate = lineRate(money.exclTax, money.tax, li.vat_code_id, rates)
            const amount = inclusive ? money.inclTax : money.exclTax
            return (
              <tr key={li.id}>
                <td className="py-2">
                  <p className="text-ink"><EntityLink type="sku" id={li.sku_id} className="hover:underline">{li.name}</EntityLink></p>
                  {li.sku_code && <p className="text-2xs text-ink-4">{li.sku_code}</p>}
                  {li.barcode && <p className="text-2xs text-ink-4">{li.barcode}</p>}
                  <SoldExpiryNote date={li.sold_expiry_date} />
                  {li.free_line
                    ? <p className="text-2xs text-ink-4">{t('documents:freeLine.notStocked')}</p>
                    : !li.sku_id && <p className="text-2xs text-warning">{t('detail.notLinked')}</p>}
                  <LineChangeNotes changes={changesByLine.get(li.id) ?? []} currency={currency} />
                </td>
                <td className="py-2 pl-2 text-right tabular-nums text-ink-2 align-top">{li.quantity}</td>
                <td className="py-2 pl-2 text-right tabular-nums text-ink-2 align-top">
                  <Money minor={li.quantity > 0 ? Math.round(amount / li.quantity) : 0} currency={currency} />
                </td>
                <td className="py-2 pl-2 text-right tabular-nums text-ink-3 align-top">{rate === null ? '—' : formatRate(rate, i18n.language)}</td>
                <td className="py-2 pl-2 text-right tabular-nums text-ink align-top"><Money minor={amount} currency={currency} /></td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
