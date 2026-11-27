import clsx from 'clsx'
import { useEffect, useState } from 'react'
import { AlertTriangle, RotateCcw, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { fromMinorUnits, toMinorUnits } from '../collections/form'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { unitEconomics } from '../pricelist/pricing'
import { CostEditor } from '../pricelist/CostCell'
import { lineGrid } from '../documents/DocumentSheet'
import { belowTargetText, formatQuantity } from '../pricelist/format'
import type { PriceListRow } from '../pricelist/types'
import type { QuoteLine } from './types'

const INPUT = 'py-1 px-2 text-xs rounded-md bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus tabular-nums text-right'

export interface QuoteLineRowProps {
  token: string
  line: QuoteLine
  row: PriceListRow
  discountedPrice: number
  pricesIncludeTax: boolean
  onQuantity: (quantity: number) => void
  onUnitPrice: (unitPrice: number | undefined) => void
  onRemove: () => void
  onCostSaved: () => void
}

// One line of the quote on its sheet: what the customer sees (product,
// quantity, price, amount) and, in grey under the product, what only the
// shop sees -- expiry, stock, cost (settable here) and margin. A price
// under the margin target tints the line.
export function QuoteLineRow({ token, line, row, discountedPrice, pricesIncludeTax, onQuantity, onUnitPrice, onRemove, onCostSaved }: QuoteLineRowProps) {
  const { t } = useTranslation(['quotes', 'priceList'])
  const { formatDate } = useDateFormat()
  const currency = row.currency_code
  const unitPrice = line.unitPrice ?? discountedPrice
  const economics = unitEconomics(row, unitPrice, pricesIncludeTax)
  const overStock = line.quantity > row.available_quantity
  const dot = <span aria-hidden className="text-ink-4/60">·</span>

  return (
    <div data-testid={`quote-line-${row.sku_id}`} className={clsx(lineGrid, 'py-3 border-b border-line/60', economics.belowTarget && 'bg-danger/10 -mx-2 px-2 rounded')}>
      <div className="col-span-2 sm:col-span-1 min-w-0">
        <p className="font-medium text-sm text-ink">{row.product_name}{row.variant_name && <span className="text-ink-3"> — {row.variant_name}</span>}</p>
        <p className="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-2xs text-ink-4">
          <span className="font-mono">{row.sku_code}</span>
          {row.earliest_expiry && <>{dot}<span>{t('sheet.expires', { date: formatDate(row.earliest_expiry) })}</span></>}
          {dot}
          <span className={clsx(overStock && 'text-warning font-medium')}
            title={overStock ? t('priceList:overStock', { available: formatQuantity(row, row.available_quantity) }) : undefined}>
            {t('sheet.available', { quantity: formatQuantity(row, row.available_quantity) })}
          </span>
          {dot}
          <span className="inline-flex items-center gap-1">{t('sheet.cost')} <CostEditor token={token} row={row} onSaved={onCostSaved} /></span>
          {dot}
          <span data-testid={`quote-line-margin-${row.sku_id}`} className={clsx('inline-flex items-center gap-1', economics.belowTarget && 'text-danger font-medium')}
            title={economics.belowTarget ? belowTargetText(row, economics.profit) : undefined}>
            {economics.belowTarget && <AlertTriangle size={11} aria-label={belowTargetText(row, economics.profit)} />}
            {t('sheet.margin')}{' '}
            {economics.profit != null
              ? <><Money minor={economics.profit} currency={currency} />{line.quantity > 1 && <> ({t('sheet.marginLine')} <Money minor={economics.profit * line.quantity} currency={currency} />)</>}</>
              : <span title={t('priceList:noCost')}>—</span>}
          </span>
        </p>
      </div>
      <div className="flex items-center gap-2 sm:block sm:text-right">
        <input
          type="number" min={0} step={1} inputMode="numeric"
          value={line.quantity}
          onChange={e => onQuantity(Math.max(0, Math.floor(Number(e.target.value) || 0)))}
          aria-label={`${t('priceList:col.quantity')} ${row.sku_code}`}
          className={clsx(INPUT, 'w-20', overStock && 'border-warning')}
        />
        <span className="sm:hidden text-2xs text-ink-4">×</span>
      </div>
      <div className="sm:text-right">
        <PriceInput value={unitPrice} edited={line.unitPrice !== undefined} onCommit={onUnitPrice}
          label={`${t('priceList:col.unitPrice')} ${row.sku_code}`} />
        {line.unitPrice !== undefined && line.unitPrice !== discountedPrice && (
          <p className="mt-0.5 text-2xs text-ink-4">{t('quote.currentPrice')} <Money minor={discountedPrice} currency={currency} /></p>
        )}
      </div>
      <p className="py-1 text-right tabular-nums font-medium text-sm text-ink"><Money minor={unitPrice * line.quantity} currency={currency} /></p>
      <div className="text-right">
        <button onClick={onRemove} aria-label={t('quote.remove', { name: row.sku_code })}
          className="w-6 h-6 inline-flex items-center justify-center rounded hover:bg-hover text-ink-4 hover:text-danger">
          <X size={12} />
        </button>
      </div>
    </div>
  )
}

// Typed in major units, committed on blur/Enter; empty goes back to the
// discounted price.
function PriceInput({ value, edited, onCommit, label }: {
  value: number
  edited: boolean
  onCommit: (minor: number | undefined) => void
  label: string
}) {
  const { t } = useTranslation(['quotes', 'priceList'])
  const [text, setText] = useState(fromMinorUnits(value))
  useEffect(() => { setText(fromMinorUnits(value)) }, [value])

  function commit() {
    const minor = toMinorUnits(text)
    if (minor === null) {
      if (text.trim() === '') onCommit(undefined)
      else setText(fromMinorUnits(value))
      return
    }
    if (minor !== value) onCommit(minor)
  }

  return (
    <span className="inline-flex items-center gap-1">
      {edited && (
        <button onClick={() => onCommit(undefined)} aria-label={t('quote.resetPrice')} title={t('quote.resetPrice')}
          className="w-5 h-5 flex items-center justify-center rounded hover:bg-hover text-accent">
          <RotateCcw size={11} />
        </button>
      )}
      <input
        value={text}
        inputMode="decimal"
        onChange={e => setText(e.target.value)}
        onBlur={commit}
        onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur() }}
        aria-label={label}
        title={edited ? t('quote.priceEdited') : undefined}
        className={clsx(INPUT, 'w-24', edited && 'border-accent')}
      />
    </span>
  )
}
