import clsx from 'clsx'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { LinesHeader, lineGrid } from '../../documents/DocumentSheet'
import { Money } from '../../format/amountVisibility'
import { ProductPriceSearch } from '../../pricelist/ProductPriceSearch'
import { MoneyField } from './MoneyField'
import { addFreeLine, addLine, type DraftLine } from './orderDraft'
import { FreeLineRow } from '../../documents/FreeLineRow'
import type { VatCode } from '../../bookkeeping/types'
import type { PriceListRow } from '../../pricelist/types'

const INPUT = 'px-2 py-1 text-xs text-right tabular-nums rounded-md bg-raised border text-ink outline-none focus:ring-1 focus:ring-focus'

// The order's lines on its sheet: product (with its stock in grey, which
// only the shop sees), quantity, unit price and amount; products are added
// from the search under the last line.
export function OrderSheetLines({ token, lines, lineTotals, currency, onChange, priceOf, vatCodes = [], defaultCode = null }: {
  token: string
  // The shop's sales VAT codes, for free lines.
  vatCodes?: VatCode[]
  defaultCode?: VatCode | null
  lines: DraftLine[]
  lineTotals: number[]
  currency: string
  onChange: (lines: DraftLine[]) => void
  // A product's price in the order's VAT mode.
  priceOf?: (row: PriceListRow) => number
}) {
  const { t } = useTranslation(['orders', 'common', 'documents'])
  const edit = (key: string, patch: Partial<DraftLine>) => onChange(lines.map(l => (l.key === key ? { ...l, ...patch } : l)))

  return (
    <div>
      <LinesHeader product={t('common:fields.product')} quantity={t('form.qty')} unitPrice={t('form.unitPrice')} amount={t('form.lineTotal')} />
      {lines.length === 0 && <p className="py-6 text-center text-xs text-ink-4">{t('form.noItems')}</p>}
      {lines.map((l, i) => {
        if (l.free) {
          return (
            <FreeLineRow key={l.key} n={lines.slice(0, i + 1).filter(x => x.free).length} currency={currency} amount={lineTotals[i] ?? 0}
              line={{ description: l.label, quantity: l.quantity, unitPrice: l.unitPrice, vatCodeId: l.vatCodeId ?? null }}
              codes={vatCodes} hint={t('documents:freeLine.notStocked')}
              onChange={p => edit(l.key, {
                ...(p.description !== undefined && { label: p.description }),
                ...(p.quantity !== undefined && { quantity: p.quantity }),
                ...(p.unitPrice !== undefined && { unitPrice: p.unitPrice }),
                ...(p.vatCodeId !== undefined && { vatCodeId: p.vatCodeId, taxRateBasisPoints: vatCodes.find(c => c.id === p.vatCodeId)?.rate_basis_points ?? 0 }),
              })}
              onRemove={() => onChange(lines.filter(x => x.key !== l.key))} />
          )
        }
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
      <div className="pt-3 flex flex-wrap items-center gap-3">
        <div className="flex-1 min-w-56">
          <ProductPriceSearch token={token} onAdd={row => onChange(addLine(lines, row, priceOf?.(row)))} />
        </div>
        <button type="button" onClick={() => onChange(addFreeLine(lines, defaultCode))}
          className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium text-accent hover:bg-accent/10">
          <Plus size={13} /> {t('documents:freeLine.add')}
        </button>
      </div>
    </div>
  )
}
