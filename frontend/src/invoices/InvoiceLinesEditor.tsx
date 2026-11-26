import clsx from 'clsx'
import { Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import type { VatCode } from '../bookkeeping/types'
import { lineAmount, parseMinor, parseQuantity } from './numbers'
import { newLine, type DraftErrors, type DraftLine } from './draft'

const cell = 'w-full px-2 py-1.5 text-sm rounded-md bg-transparent border border-transparent hover:border-line focus:border-line focus:bg-raised outline-none focus:ring-1 focus:ring-focus'

// The lines typed straight into the table: description, quantity, price
// and VAT per line, the line amount worked out as you type.
export function InvoiceLinesEditor({ lines, onChange, vatCodes, currency, errors }: {
  lines: DraftLine[]
  onChange: (lines: DraftLine[]) => void
  vatCodes: VatCode[]
  currency: string
  errors: DraftErrors['lines']
}) {
  const { t } = useTranslation('invoices')
  const set = (key: string, patch: Partial<DraftLine>) => onChange(lines.map(l => (l.key === key ? { ...l, ...patch } : l)))

  return (
    <div className="space-y-2">
      <table className="w-full text-sm">
        <thead className="text-2xs text-ink-4 caps-label border-b border-line">
          <tr>
            <th className="text-left font-medium py-2 px-2">{t('editor.description')}</th>
            <th className="text-right font-medium py-2 px-2 w-20">{t('editor.quantity')}</th>
            <th className="text-right font-medium py-2 px-2 w-28">{t('editor.unitPrice')}</th>
            <th className="text-left font-medium py-2 px-2 w-44">{t('editor.vat')}</th>
            <th className="text-right font-medium py-2 px-2 w-28">{t('editor.amount')}</th>
            <th className="w-8" />
          </tr>
        </thead>
        <tbody className="divide-y divide-line/60">
          {lines.length === 0 && <tr><td colSpan={6} className="py-4 text-center text-ink-4">{t('editor.noLines')}</td></tr>}
          {lines.map((l, i) => {
            const n = i + 1
            const bad = errors[l.key] ?? []
            const qty = parseQuantity(l.quantity)
            const price = parseMinor(l.unitPrice)
            return (
              <tr key={l.key} className="align-top">
                <td className="py-1 px-1">
                  <textarea rows={1} aria-label={`${t('editor.description')} ${n}`} value={l.description}
                    onChange={e => set(l.key, { description: e.target.value })} className={clsx(cell, 'resize-y min-h-[2.1rem]')} />
                </td>
                <td className="py-1 px-1">
                  <input inputMode="decimal" aria-label={`${t('editor.quantity')} ${n}`} value={l.quantity}
                    aria-invalid={bad.includes('quantity') || undefined}
                    onChange={e => set(l.key, { quantity: e.target.value })}
                    className={clsx(cell, 'text-right tabular-nums', bad.includes('quantity') && 'border-danger')} />
                </td>
                <td className="py-1 px-1">
                  <input inputMode="decimal" aria-label={`${t('editor.unitPrice')} ${n}`} value={l.unitPrice} placeholder="0.00"
                    aria-invalid={bad.includes('unitPrice') || undefined}
                    onChange={e => set(l.key, { unitPrice: e.target.value })}
                    className={clsx(cell, 'text-right tabular-nums', bad.includes('unitPrice') && 'border-danger')} />
                </td>
                <td className="py-1 px-1">
                  <select aria-label={`${t('editor.vat')} ${n}`} value={l.vatCodeId ?? ''} onChange={e => set(l.key, { vatCodeId: e.target.value || null })}
                    className={clsx(cell, !l.vatCodeId && 'text-ink-4')}>
                    <option value="">{t('editor.noVat')}</option>
                    {vatCodes.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
                  </select>
                </td>
                <td className="py-2.5 px-2 text-right tabular-nums text-ink">
                  {qty !== null && price !== null ? <Money minor={lineAmount(qty, price)} currency={currency} /> : <span className="text-danger text-xs">{t('editor.badNumber')}</span>}
                </td>
                <td className="py-1.5">
                  <button type="button" aria-label={t('editor.removeLine', { n })} title={t('editor.removeLine', { n })}
                    onClick={() => onChange(lines.filter(x => x.key !== l.key))}
                    className="w-7 h-7 flex items-center justify-center rounded text-ink-4 hover:text-danger hover:bg-hover">
                    <X size={13} />
                  </button>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
      <button type="button" onClick={() => onChange([...lines, newLine()])}
        className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium text-accent hover:bg-accent/10">
        <Plus size={13} /> {t('editor.addLine')}
      </button>
    </div>
  )
}
