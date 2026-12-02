import clsx from 'clsx'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { LinesHeader, lineGrid, paperCell, vatCell } from '../../documents/DocumentSheet'
import { Money } from '../../format/amountVisibility'
import { ProductPriceSearch } from '../../pricelist/ProductPriceSearch'
import { MoneyField } from './MoneyField'
import { addFreeLine, addLine, type DraftLine } from './orderDraft'
import { useLineDefaults } from '../../documents/lines/LineChoices'
import { FreeLineRow } from '../../documents/FreeLineRow'
import type { LedgerAccount, VatCode } from '../../bookkeeping/types'
import { LineCategoryPicker } from '../../documents/lines/LineCategoryPicker'
import { LineVatPicker } from '../../documents/lines/LineVatPicker'
import type { PriceListRow } from '../../pricelist/types'

// A product line's own rate, to go back to when its code is cleared.
const productRate = (l: DraftLine) => l.productRateBasisPoints ?? l.taxRateBasisPoints

// The order's lines on its sheet: product (with its stock in grey, which
// only the shop sees), quantity, unit price, VAT and amount, as on an
// invoice; products are added
// from the search under the last line.
export function OrderSheetLines({ token, lines, lineTotals, currency, onChange, priceOf, vatCodes = [], defaultCode = null, accounts = [] }: {
  token: string
  // The shop's sales VAT codes, for each line's VAT.
  vatCodes?: VatCode[]
  // Revenue accounts to book a line to; none (bookkeeping off): no category.
  accounts?: LedgerAccount[]
  defaultCode?: VatCode | null
  lines: DraftLine[]
  lineTotals: number[]
  currency: string
  onChange: (lines: DraftLine[]) => void
  // A product's price in the order's VAT mode.
  priceOf?: (row: PriceListRow) => number
}) {
  const { t } = useTranslation(['orders', 'common', 'documents'])
  const lineDefaults = useLineDefaults(vatCodes)
  const edit = (key: string, patch: Partial<DraftLine>) => onChange(lines.map(l => (l.key === key ? { ...l, ...patch } : l)))

  return (
    <div>
      <LinesHeader product={t('common:fields.product')} quantity={t('form.qty')} unitPrice={t('form.unitPrice')} vat={t('documents:summary.vatColumn')} amount={t('form.lineTotal')} />
      {lines.length === 0 && <p className="py-6 text-center text-xs text-ink-4">{t('form.noItems')}</p>}
      {lines.map((l, i) => {
        if (l.free) {
          return (
            <FreeLineRow key={l.key} n={lines.slice(0, i + 1).filter(x => x.free).length} currency={currency} amount={lineTotals[i] ?? 0}
              line={{ description: l.label, quantity: l.quantity, unitPrice: l.unitPrice, vatCodeId: l.vatCodeId ?? null, ledgerAccountId: l.ledgerAccountId ?? null }}
              codes={vatCodes} accounts={accounts} hint={t('documents:freeLine.notStocked')}
              onChange={p => edit(l.key, {
                ...(p.description !== undefined && { label: p.description }),
                ...(p.quantity !== undefined && { quantity: p.quantity }),
                ...(p.unitPrice !== undefined && { unitPrice: p.unitPrice }),
                ...(p.vatCodeId !== undefined && { vatCodeId: p.vatCodeId, taxRateBasisPoints: vatCodes.find(c => c.id === p.vatCodeId)?.rate_basis_points ?? 0 }),
                ...(p.ledgerAccountId !== undefined && { ledgerAccountId: p.ledgerAccountId }),
              })}
              onRemove={() => onChange(lines.filter(x => x.key !== l.key))} />
          )
        }
        const over = l.quantity > l.available
        return (
          <div key={l.key} data-testid={`order-line-${l.skuId}`} className={clsx(lineGrid, 'py-1.5 border-b border-line/60')}>
            <div className="col-span-4 sm:col-span-1 min-w-0 px-2 py-1.5">
              <p className="text-sm text-ink">{l.label}</p>
              <p className="mt-0.5 text-2xs text-ink-4">
                <span className="font-mono">{l.skuCode}</span>
                <span aria-hidden className="mx-1.5 text-ink-4/60">·</span>
                <span className={clsx(over && 'text-warning font-medium')} title={over ? t('form.overStock', { available: l.available }) : undefined}>
                  {t('form.inStock', { count: l.available })}
                </span>
              </p>
              {accounts.length > 0 && (
                <LineCategoryPicker accounts={accounts} value={l.ledgerAccountId ?? null}
                  label={t('documents:linePicker.categoryOfProduct', { name: l.skuCode })} onChange={id => edit(l.key, { ledgerAccountId: id })} />
              )}
            </div>
            <input type="number" min={1} step={1} value={l.quantity} aria-label={`${t('form.qty')} ${l.skuCode}`}
              onChange={e => edit(l.key, { quantity: Math.max(1, Math.floor(Number(e.target.value) || 1)) })}
              className={clsx(paperCell, 'text-right tabular-nums', over && 'border-warning')} />
            <MoneyField value={l.unitPrice} onChange={p => edit(l.key, { unitPrice: p })} label={`${t('form.unitPrice')} ${l.skuCode}`}
              className={clsx(paperCell, 'text-right tabular-nums')} />
            <div data-testid={`order-line-vat-${l.skuId}`} className={vatCell}>
              <LineVatPicker codes={vatCodes} value={l.vatCodeId ?? null} productRate={productRate(l)}
                label={t('documents:linePicker.vatOfProduct', { name: l.skuCode })} className={clsx(paperCell, 'text-ink-3')}
                onChange={id => edit(l.key, {
                  vatCodeId: id, productRateBasisPoints: productRate(l),
                  taxRateBasisPoints: vatCodes.find(c => c.id === id)?.rate_basis_points ?? productRate(l),
                })} />
            </div>
            <p className="py-2 px-2 text-right tabular-nums text-sm text-ink"><Money minor={lineTotals[i] ?? 0} currency={currency} /></p>
            <div className="text-right">
              <button type="button" onClick={() => onChange(lines.filter(x => x.key !== l.key))} aria-label={t('form.remove', { name: l.label })}
                className="w-7 h-7 inline-flex items-center justify-center rounded text-ink-4 hover:text-danger hover:bg-hover"><Trash2 size={13} /></button>
            </div>
          </div>
        )
      })}
      <div className="pt-3 flex flex-wrap items-center gap-3">
        <div className="flex-1 min-w-56">
          <ProductPriceSearch token={token} onAdd={row => onChange(addLine(lines, row, priceOf?.(row)))} />
        </div>
        <button type="button" onClick={() => onChange(addFreeLine(lines, lineDefaults.vatCode ?? defaultCode,
          accounts.some(a => a.id === lineDefaults.ledgerAccountId) ? lineDefaults.ledgerAccountId : null))}
          className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium text-accent hover:bg-accent/10">
          <Plus size={13} /> {t('documents:freeLine.add')}
        </button>
      </div>
    </div>
  )
}
