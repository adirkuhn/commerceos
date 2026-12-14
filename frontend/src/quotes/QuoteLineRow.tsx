import clsx from 'clsx'
import { useEffect, useState } from 'react'
import { AlertTriangle, RotateCcw, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { fromMinorUnits, toMinorUnits } from '../collections/form'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { unitEconomics } from '../pricelist/pricing'
import { CostEditor } from '../pricelist/CostCell'
import { lineGrid, paperCell, vatCell } from '../documents/DocumentSheet'
import type { LedgerAccount, VatCode } from '../bookkeeping/types'
import { LineCategoryPicker } from '../documents/lines/LineCategoryPicker'
import { LineVatPicker } from '../documents/lines/LineVatPicker'
import { belowTargetText, formatQuantity } from '../pricelist/format'
import type { PriceListRow } from '../pricelist/types'
import type { QuoteLine } from './types'
import { EntityHoverCard } from '../entities/EntityHoverCard'

const INPUT = clsx(paperCell, 'tabular-nums text-right')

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
  // The shop's sales VAT codes, to tax the line at another rate than its
  // product's; accounts (bookkeeping on) to pick its category.
  vatCodes?: VatCode[]
  accounts?: LedgerAccount[]
  onVatCode?: (vatCodeId: string | null) => void
  onCategory?: (ledgerAccountId: string | null) => void
}

// One line of the quote on its sheet, laid out as an invoice line: what the
// customer sees (product, quantity, price, VAT, amount) and, in grey under
// the product, what only the
// shop sees -- expiry, stock, cost (settable here) and margin. A price
// under the margin target tints the line.
export function QuoteLineRow({ token, line, row, discountedPrice, pricesIncludeTax, onQuantity, onUnitPrice, onRemove, onCostSaved,
  vatCodes = [], accounts = [], onVatCode = () => {}, onCategory = () => {} }: QuoteLineRowProps) {
  const { t } = useTranslation(['quotes', 'priceList', 'documents'])
  const { formatDate } = useDateFormat()
  const currency = row.currency_code
  const unitPrice = line.unitPrice ?? discountedPrice
  const economics = unitEconomics(row, unitPrice, pricesIncludeTax)
  const overStock = line.quantity > row.available_quantity
  const dot = <span aria-hidden className="text-ink-4/60">·</span>

  return (
    <div data-testid={`quote-line-${row.sku_id}`} className={clsx(lineGrid, 'py-1.5 border-b border-line/60', economics.belowTarget && 'bg-danger/10 -mx-2 px-2 rounded')}>
      <div className="col-span-4 sm:col-span-1 min-w-0 px-2 py-1.5">
        <p className="text-sm text-ink"><EntityHoverCard type="product" id={row.product_id}>{row.product_name}</EntityHoverCard>{row.variant_name && <span className="text-ink-3"> — {row.variant_name}</span>}</p>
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
        {accounts.length > 0 && (
          <LineCategoryPicker accounts={accounts} value={line.ledgerAccountId ?? null}
            label={t('documents:linePicker.categoryOfProduct', { name: row.sku_code })} onChange={onCategory} />
        )}
      </div>
      <div>
        <input
          type="number" min={0} step={1} inputMode="numeric"
          value={line.quantity}
          onChange={e => onQuantity(Math.max(0, Math.floor(Number(e.target.value) || 0)))}
          aria-label={`${t('priceList:col.quantity')} ${row.sku_code}`}
          className={clsx(INPUT, overStock && 'border-warning')}
        />
      </div>
      <div className="text-right">
        <PriceInput value={unitPrice} edited={line.unitPrice !== undefined} onCommit={onUnitPrice}
          label={`${t('priceList:col.unitPrice')} ${row.sku_code}`} />
        {line.unitPrice !== undefined && line.unitPrice !== discountedPrice && (
          <p className="mt-0.5 text-2xs text-ink-4">{t('quote.currentPrice')} <Money minor={discountedPrice} currency={currency} /></p>
        )}
      </div>
      <div data-testid={`quote-line-vat-${row.sku_id}`} className={vatCell}>
        <LineVatPicker codes={vatCodes} value={line.vatCodeId ?? null} productRate={row.tax_rate_basis_points}
          label={t('documents:linePicker.vatOfProduct', { name: row.sku_code })} onChange={onVatCode} className={clsx(paperCell, 'text-ink-3')} />
      </div>
      <p className="py-2 px-2 text-right tabular-nums text-sm text-ink"><Money minor={unitPrice * line.quantity} currency={currency} /></p>
      <div className="text-right">
        <button onClick={onRemove} aria-label={t('quote.remove', { name: row.sku_code })}
          className="w-7 h-7 inline-flex items-center justify-center rounded hover:bg-hover text-ink-4 hover:text-danger">
          <X size={13} />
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
    <span className="flex items-center gap-1">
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
        className={clsx(INPUT, edited && 'border-accent')}
      />
    </span>
  )
}
