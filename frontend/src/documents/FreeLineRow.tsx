import clsx from 'clsx'
import { Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { VatCode } from '../bookkeeping/types'
import { Money } from '../format/amountVisibility'
import { MoneyField } from '../oms/create/MoneyField'
import { lineGrid, paperInput } from './DocumentSheet'

export interface FreeLineValue {
  description: string
  quantity: number
  // Minor units, in the document's VAT mode.
  unitPrice: number
  vatCodeId: string | null
}

const INPUT = 'px-2 py-1 text-xs text-right tabular-nums rounded-md bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'

// A line with no product, typed on the sheet: what it is, how many, the
// price and its VAT code. hint says what the shop should know (an order's
// free line is not stocked or picked).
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
    <div data-testid={`free-line-${n}`} className={clsx(lineGrid, 'py-3 border-b border-line/60')}>
      <div className="col-span-2 sm:col-span-1 min-w-0 space-y-1">
        <textarea rows={1} value={line.description} onChange={e => onChange({ description: e.target.value })}
          aria-label={t('freeLine.description', { n })} placeholder={t('freeLine.descriptionPlaceholder')}
          className={clsx(paperInput, 'text-sm font-medium resize-y min-h-[2rem]')} />
        <div className="flex flex-wrap items-center gap-2 text-2xs text-ink-4">
          <select value={line.vatCodeId ?? ''} onChange={e => onChange({ vatCodeId: e.target.value || null })}
            aria-label={t('freeLine.vat', { n })} aria-invalid={!line.vatCodeId || undefined}
            className={clsx('py-0.5 px-1 rounded-md bg-transparent border border-line text-2xs', !line.vatCodeId && 'text-danger border-danger/40')}>
            <option value="">{t('freeLine.pickVat')}</option>
            {codes.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
          {hint && <span>{hint}</span>}
        </div>
      </div>
      <div className="sm:text-right">
        <input type="number" min={0} step={1} value={line.quantity} aria-label={t('freeLine.quantity', { n })}
          onChange={e => onChange({ quantity: Math.max(0, Math.floor(Number(e.target.value) || 0)) })}
          className={clsx(INPUT, 'w-16')} />
      </div>
      <div className="sm:text-right">
        <MoneyField value={line.unitPrice} onChange={p => onChange({ unitPrice: p })} label={t('freeLine.price', { n })} className={clsx(INPUT, 'w-24')} />
      </div>
      <p className="py-1 text-right tabular-nums text-sm font-medium text-ink"><Money minor={amount} currency={currency} /></p>
      <div className="text-right">
        <button type="button" onClick={onRemove} aria-label={t('freeLine.remove', { n })}
          className="p-1 rounded hover:bg-hover text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
      </div>
    </div>
  )
}
