import clsx from 'clsx'
import { Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { VatCode } from '../bookkeeping/types'
import { Money } from '../format/amountVisibility'
import { MoneyField } from '../oms/create/MoneyField'
import { lineGrid, paperCell, paperInput, vatCell } from './DocumentSheet'

export interface FreeLineValue {
  description: string
  quantity: number
  // Minor units, in the document's VAT mode.
  unitPrice: number
  vatCodeId: string | null
}

// A line with no product, typed on the sheet like an invoice line: what it
// is, how many, the price, its VAT code and the amount. hint says what the
// shop should know (an order's free line is not stocked or picked).
export function FreeLineRow({ n, line, codes, currency, amount, hint, onChange, onRemove }: {
  n: number
  line: FreeLineValue
  codes: VatCode[]
  currency: string
  amount: number
  hint?: string
  onChange: (patch: Partial<FreeLineValue>) => void
  onRemove: () => void
}) {
  const { t } = useTranslation('documents')
  return (
    <div data-testid={`free-line-${n}`} className={clsx(lineGrid, 'py-1.5 border-b border-line/60')}>
      <div className="col-span-4 sm:col-span-1 min-w-0">
        <textarea rows={1} value={line.description} onChange={e => onChange({ description: e.target.value })}
          aria-label={t('freeLine.description', { n })} placeholder={t('freeLine.descriptionPlaceholder')}
          className={clsx(paperInput, 'text-sm resize-y min-h-[2.1rem]')} />
        {hint && <p className="px-1.5 text-2xs text-ink-4">{hint}</p>}
      </div>
      <input type="number" min={0} step={1} value={line.quantity} aria-label={t('freeLine.quantity', { n })}
        onChange={e => onChange({ quantity: Math.max(0, Math.floor(Number(e.target.value) || 0)) })}
        className={clsx(paperCell, 'text-right tabular-nums')} />
      <MoneyField value={line.unitPrice} onChange={p => onChange({ unitPrice: p })} label={t('freeLine.price', { n })} className={clsx(paperCell, 'text-right tabular-nums')} />
      <select value={line.vatCodeId ?? ''} onChange={e => onChange({ vatCodeId: e.target.value || null })}
        aria-label={t('freeLine.vat', { n })} aria-invalid={!line.vatCodeId || undefined}
        className={clsx(paperCell, vatCell, !line.vatCodeId && 'text-danger border-danger/40')}>
        <option value="">{t('freeLine.pickVat')}</option>
        {codes.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
      </select>
      <p className="py-2 px-2 text-right tabular-nums text-sm text-ink"><Money minor={amount} currency={currency} /></p>
      <div className="text-right">
        <button type="button" onClick={onRemove} aria-label={t('freeLine.remove', { n })}
          className="w-7 h-7 inline-flex items-center justify-center rounded text-ink-4 hover:text-danger hover:bg-hover"><Trash2 size={13} /></button>
      </div>
    </div>
  )
}
