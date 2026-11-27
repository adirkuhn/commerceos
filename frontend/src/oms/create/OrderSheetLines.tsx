import clsx from 'clsx'
import { Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { LinesHeader, lineGrid } from '../../documents/DocumentSheet'
import { Money } from '../../format/amountVisibility'
import { ProductPriceSearch } from '../../pricelist/ProductPriceSearch'
import { MoneyField } from './MoneyField'
import { addLine, type DraftLine } from './orderDraft'
import type { PriceListRow } from '../../pricelist/types'

const INPUT = 'px-2 py-1 text-xs text-right tabular-nums rounded-md bg-raised border text-ink outline-none focus:ring-1 focus:ring-focus'

// The order's lines on its sheet: product (with its stock in grey, which
// only the shop sees), quantity, unit price and amount; products are added
// from the search under the last line.
export function OrderSheetLines({ token, lines, lineTotals, currency, onChange, priceOf }: {
  token: string
  lines: DraftLine[]
  lineTotals: number[]
  currency: string
  onChange: (lines: DraftLine[]) => void
  // A product's price in the order's VAT mode.
  priceOf?: (row: PriceListRow) => number
}) {
  const { t } = useTranslation(['orders', 'common'])
  const edit = (key: string, patch: Partial<DraftLine>) => onChange(lines.map(l => (l.key === key ? { ...l, ...patch } : l)))

  return (
    <div>
      <LinesHeader product={t('common:fields.product')} quantity={t('form.qty')} unitPrice={t('form.unitPrice')} amount={t('form.lineTotal')} />
      {lines.length === 0 && <p className="py-6 text-center text-xs text-ink-4">{t('form.noItems')}</p>}
      {lines.map((l, i) => {
        const over = l.quantity > l.available
        return (
          <div key={l.key} data-testid={`order-line-${l.skuId}`} className={clsx(lineGrid, 'py-3 border-b border-line/60')}>
            <div className="col-span-2 sm:col-span-1 min-w-0">
              <p className="text-sm font-medium text-ink">{l.label}</p>
              <p className="mt-0.5 text-2xs text-ink-4">
                <span className="font-mono">{l.skuCode}</span>
                <span aria-hidden className="mx-1.5 text-ink-4/60">·</span>
                <span className={clsx(over && 'text-warning font-medium')} title={over ? t('form.overStock', { available: l.available }) : undefined}>
                  {t('form.inStock', { count: l.available })}
                </span>
              </p>
            </div>
            <div className="sm:text-right">
              <input type="number" min={1} step={1} value={l.quantity} aria-label={`${t('form.qty')} ${l.skuCode}`}
                onChange={e => edit(l.key, { quantity: Math.max(1, Math.floor(Number(e.target.value) || 1)) })}
                className={clsx(INPUT, 'w-16', over ? 'border-warning' : 'border-line')} />
            </div>
            <div className="sm:text-right">
              <MoneyField value={l.unitPrice} onChange={p => edit(l.key, { unitPrice: p })} label={`${t('form.unitPrice')} ${l.skuCode}`}
                className={clsx(INPUT, 'w-24 border-line')} />
            </div>
            <p className="py-1 text-right tabular-nums text-sm font-medium text-ink"><Money minor={lineTotals[i] ?? 0} currency={currency} /></p>
            <div className="text-right">
              <button type="button" onClick={() => onChange(lines.filter(x => x.key !== l.key))} aria-label={t('form.remove', { name: l.label })}
                className="p-1 rounded hover:bg-hover text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
            </div>
          </div>
        )
      })}
      <div className="pt-3">
        <ProductPriceSearch token={token} onAdd={row => onChange(addLine(lines, row, priceOf?.(row)))} />
      </div>
    </div>
  )
}
