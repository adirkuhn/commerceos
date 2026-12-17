import clsx from 'clsx'
import { Plus, X } from 'lucide-react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import type { LedgerAccount, VatCode } from '../bookkeeping/types'
import { LineCategoryPicker } from '../documents/lines/LineCategoryPicker'
import { LineVatPicker } from '../documents/lines/LineVatPicker'
import { lineAmount, parseMinor, parseQuantity } from './numbers'
import { useLineDefaults } from '../documents/lines/LineChoices'
import { copiedAmount, isBlank, isCopied, newLine, type DraftErrors, type DraftLine } from './draft'

const cell = 'w-full px-2 py-1.5 text-sm rounded-md bg-transparent border border-transparent hover:border-line focus:border-line focus:bg-raised outline-none focus:ring-1 focus:ring-focus'

// An invoice's lines on its sheet: description, quantity, price and VAT
// typed in place, the amount worked out as you type. On a phone a line
// stacks: description; quantity, price and amount; then VAT.
export const invoiceLineGrid = 'grid grid-cols-[5rem_minmax(0,1fr)_minmax(0,1fr)_2rem] sm:grid-cols-[minmax(0,1fr)_5rem_7rem_9rem_7rem_2rem] gap-x-2 gap-y-1 items-start'

export function InvoiceLinesEditor({ lines, onChange, vatCodes, accounts = [], currency, errors, pricesIncludeTax = false }: {
  lines: DraftLine[]
  onChange: (lines: DraftLine[]) => void
  vatCodes: VatCode[]
  // Revenue accounts to book a line to; none (bookkeeping off): no category.
  accounts?: LedgerAccount[]
  currency: string
  errors: DraftErrors['lines']
  // How the amounts are shown; a copied line's follows it.
  pricesIncludeTax?: boolean
}) {
  const { t } = useTranslation(['invoices', 'documents'])
  const set = (key: string, patch: Partial<DraftLine>) => onChange(lines.map(l => (l.key === key ? { ...l, ...patch } : l)))
  // A new line starts at the most used VAT code and category.
  const defaults = useLineDefaults(vatCodes)
  const start = {
    vatCodeId: defaults.vatCode?.id ?? null,
    ledgerAccountId: accounts.some(a => a.id === defaults.ledgerAccountId) ? defaults.ledgerAccountId : null,
  }
  // Empty lines shown before the codes and the most used were in get them
  // now; an empty line is not saved, so this changes nothing stored.
  const unset = lines.some(l => isBlank(l) && !l.vatCodeId)
  useEffect(() => {
    if (unset && defaults.ready && start.vatCodeId) onChange(lines.map(l => (isBlank(l) && !l.vatCodeId ? { ...l, ...start } : l)))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [unset, defaults.ready, start.vatCodeId, start.ledgerAccountId])

  return (
    <div>
      <div aria-hidden className={clsx(invoiceLineGrid, 'hidden sm:grid pb-2 border-b-2 border-ink text-2xs font-semibold text-ink')}>
        <span>{t('editor.description')}</span>
        <span className="text-right">{t('editor.quantity')}</span>
        <span className="text-right">{t('editor.unitPrice')}</span>
        <span>{t('editor.vat')}</span>
        <span className="text-right">{t('editor.amount')}</span>
        <span />
      </div>
      {lines.length === 0 && <p className="py-4 text-center text-sm text-ink-4">{t('editor.noLines')}</p>}
      {lines.map((l, i) => {
        const n = i + 1
        const bad = errors[l.key] ?? []
        const qty = parseQuantity(l.quantity)
        const price = l.unitPrice.trim() === '' ? 0 : parseMinor(l.unitPrice)
        return (
          <div key={l.key} data-testid={`invoice-line-${n}`} className={clsx(invoiceLineGrid, 'py-1.5 border-b border-line/60')}>
            <div className="col-span-4 sm:col-span-1">
              <textarea rows={1} aria-label={`${t('editor.description')} ${n}`} value={l.description} placeholder={t('editor.description')}
                onChange={e => set(l.key, { description: e.target.value })} className={clsx(cell, 'resize-y min-h-[2.1rem]')} />
              {accounts.length > 0 && (
                <div className="px-1">
                  <LineCategoryPicker accounts={accounts} value={l.ledgerAccountId} label={t('documents:linePicker.categoryOf', { n })}
                    onChange={id => set(l.key, { ledgerAccountId: id })} />
                </div>
              )}
            </div>
            <input inputMode="decimal" aria-label={`${t('editor.quantity')} ${n}`} value={l.quantity}
              aria-invalid={bad.includes('quantity') || undefined}
              onChange={e => set(l.key, { quantity: e.target.value })}
              className={clsx(cell, 'text-right tabular-nums', bad.includes('quantity') && 'border-danger')} />
            <input inputMode="decimal" aria-label={`${t('editor.unitPrice')} ${n}`} value={l.unitPrice} placeholder="0.00"
              aria-invalid={bad.includes('unitPrice') || undefined}
              onChange={e => set(l.key, { unitPrice: e.target.value })}
              className={clsx(cell, 'text-right tabular-nums', bad.includes('unitPrice') && 'border-danger')} />
            <div className="col-span-4 order-last sm:col-span-1 sm:order-none">
              <LineVatPicker codes={vatCodes} value={l.vatCodeId} label={`${t('editor.vat')} ${n}`}
                onChange={id => set(l.key, { vatCodeId: id })} className={cell} />
            </div>
            <p className="py-2 px-2 text-right tabular-nums text-sm text-ink">
              {isCopied(l)
                ? <Money minor={copiedAmount(l.copied, pricesIncludeTax)} currency={currency} />
                : qty !== null && price !== null ? <Money minor={lineAmount(qty, price)} currency={currency} /> : <span className="text-danger text-xs">{t('editor.badNumber')}</span>}
            </p>
            <div className="text-right">
              <button type="button" aria-label={t('editor.removeLine', { n })} title={t('editor.removeLine', { n })}
                onClick={() => onChange(lines.filter(x => x.key !== l.key))}
                className="w-7 h-7 inline-flex items-center justify-center rounded text-ink-4 hover:text-danger hover:bg-hover">
                <X size={13} />
              </button>
            </div>
          </div>
        )
      })}
      <button type="button" onClick={() => onChange([...lines, newLine(start)])}
        className="mt-2 flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium text-accent hover:bg-accent/10">
        <Plus size={13} /> {t('editor.addLine')}
      </button>
    </div>
  )
}
