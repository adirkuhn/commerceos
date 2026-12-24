import { Fragment, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Armchair, Plus, Trash2 } from 'lucide-react'
import type { LedgerAccount, VatCode } from '../bookkeeping/types'
import { SearchSelect } from '../components/common/SearchSelect'
import { LineVatPicker } from '../documents/lines/LineVatPicker'
import { Money } from '../format/amountVisibility'
import { categoryHint, categoryLabel } from './categories'
import { LineMemoryRemark, LineRemark } from './Remarks'
import type { LineOrigin } from './types'
import { formatQuantity, parseQuantity } from '../invoices/numbers'
import { formatUnitPrice, lineAmountE4, parseUnitPrice, unitPriceE4Of } from './unitPrice'

// A line as typed: numbers stay text until they read as one.
export interface LineDraft {
  key: string
  description: string
  quantity: string
  price: string
  vat_code_id: string | null
  ledger_account_id: string | null
}

let next = 0
export function newLineDraft(vatCodeId: string | null): LineDraft {
  next += 1
  return { key: `new-${next}`, description: '', quantity: '1', price: '', vat_code_id: vatCodeId, ledger_account_id: null }
}

export function lineDraftFrom(l: { id: string; description: string; quantity_milli: number; unit_price_minor: number; unit_price?: string; vat_code_id?: string | null; ledger_account_id?: string | null }, language: string): LineDraft {
  return {
    key: l.id, description: l.description, quantity: formatQuantity(l.quantity_milli, language),
    price: formatUnitPrice(unitPriceE4Of(l)), vat_code_id: l.vat_code_id ?? null, ledger_account_id: l.ledger_account_id ?? null,
  }
}

// What a line can hand on to the lines under it.
export type ApplyField = 'vat_code_id' | 'ledger_account_id'

// The lines with field of the line at index given to every line below it.
export function applyBelow(lines: LineDraft[], index: number, field: ApplyField): LineDraft[] {
  const value = lines[index]?.[field] ?? null
  return lines.map((l, i) => i > index ? { ...l, [field]: value } : l)
}

// The lines of a purchase invoice or receipt: what was bought, at what
// price, with its purchase VAT rate and the cost category it is booked to.
export function IncomingLines({ lines, origins = [], unsure = false, onChange, codes, accounts, currency, readOnly, onMakeAsset }: {
  lines: LineDraft[]
  /** Where each line came from, by position; null for one typed in. */
  origins?: (LineOrigin | null)[]
  /** The lines read are to be checked. */
  unsure?: boolean
  onChange: (lines: LineDraft[]) => void
  codes: VatCode[]
  accounts: LedgerAccount[]
  currency: string
  readOnly: boolean
  /** Set on a booked document: makes the line at index a fixed asset. */
  onMakeAsset?: (index: number) => void
}) {
  const { t } = useTranslation('incoming')
  const set = (i: number, patch: Partial<LineDraft>) => onChange(lines.map((l, j) => j === i ? { ...l, ...patch } : l))
  // A VAT rate or category just picked on a line, by line key: offered
  // to the lines below until handed on.
  const [picked, setPicked] = useState<Record<string, ApplyField>>({})
  const pick = (i: number, field: ApplyField, value: string | null) => {
    setPicked(p => ({ ...p, [lines[i].key]: field }))
    set(i, { [field]: value })
  }
  const apply = (i: number, field: ApplyField) => {
    setPicked(p => { const n = { ...p }; delete n[lines[i].key]; return n })
    onChange(applyBelow(lines, i, field))
  }
  const applyLink = (i: number, field: ApplyField) => !readOnly && i < lines.length - 1 && picked[lines[i].key] === field && (
    <button type="button" onClick={() => apply(i, field)}
      aria-label={t(field === 'vat_code_id' ? 'lines.applyVatBelow' : 'lines.applyCategoryBelow', { n: i + 1 })}
      className="shrink-0 text-left text-2xs text-accent hover:underline">{t('lines.applyBelow')}</button>
  )
  const categories: { id: string; label: string; hint?: string; archived?: boolean }[] = [
    { id: '', label: t('lines.noCategory') },
    ...accounts.map(a => ({ id: a.id, label: categoryLabel(a), hint: categoryHint(a), archived: a.archived })),
  ]
  // An archived account is offered only to the line that has it already.
  const categoriesFor = (current: string | null) => categories.filter(c => !c.archived || c.id === current)
  const field = 'w-full rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink disabled:bg-transparent disabled:border-transparent'

  return (
    <section aria-label={t('lines.title')} className="space-y-2">
      <h2 className="text-xs font-semibold text-ink-2 caps-label">{t('lines.title')}</h2>
      {/* Fixed column widths: a long description, price, VAT rate or
          category is cut off (in full on hover), never widens the table. */}
      <table className="w-full table-fixed text-xs">
        <colgroup>
          <col />
          <col className="w-14" />
          <col className="w-24" />
          <col className="w-28" />
          <col className="w-24" />
          <col className="w-7" />
        </colgroup>
        <thead>
          <tr className="text-ink-4">
            <th className="text-left font-medium py-1 pr-2">{t('lines.description')}</th>
            <th className="text-right font-medium py-1 pr-2">{t('lines.quantity')}</th>
            <th className="text-right font-medium py-1 pr-2">{t('lines.price')}</th>
            <th className="text-left font-medium py-1 pr-2">{t('lines.vat')}</th>
            <th className="text-right font-medium py-1">{t('lines.amount')}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {lines.map((l, i) => {
            const qty = parseQuantity(l.quantity)
            const price = parseUnitPrice(l.price)
            const origin = origins[i]
            const hint = accounts.length > 0 ? categories.find(c => c.id === (l.ledger_account_id ?? ''))?.hint : undefined
            return (
              <Fragment key={l.key}>
              <tr className="align-top border-t border-line/60">
                <td className="py-1 pr-2">
                  <div className="flex items-center gap-1">
                    {origin && <LineRemark origin={origin} unsure={unsure} />}
                    <input aria-label={`${t('lines.description')} ${i + 1}`} value={l.description} disabled={readOnly} title={l.description || undefined}
                      onChange={e => set(i, { description: e.target.value })} className={field} />
                  </div>
                </td>
                <td className="py-1 pr-2">
                  <input aria-label={`${t('lines.quantity')} ${i + 1}`} value={l.quantity} disabled={readOnly} inputMode="decimal"
                    aria-invalid={qty === null || undefined} title={qty === null ? t('lines.invalidNumber') : undefined}
                    onChange={e => set(i, { quantity: e.target.value })} className={`${field} text-right tabular-nums`} />
                </td>
                <td className="py-1 pr-2">
                  <input aria-label={`${t('lines.price')} ${i + 1}`} value={l.price} disabled={readOnly} inputMode="decimal"
                    aria-invalid={price === null || undefined} title={price === null ? t('lines.invalidNumber') : undefined}
                    onChange={e => set(i, { price: e.target.value })} className={`${field} text-right tabular-nums`} />
                </td>
                <td className="py-1 pr-2">
                  <div className="flex min-w-0 items-center gap-1">
                    {readOnly
                      ? <span className="truncate px-2 text-ink-3">{codes.find(c => c.id === l.vat_code_id)?.name ?? '—'}</span>
                      : <LineVatPicker codes={codes} value={l.vat_code_id} onChange={id => pick(i, 'vat_code_id', id)} label={`${t('lines.vat')} ${i + 1}`}
                          className="w-full rounded-md border border-line bg-raised px-2 py-1 text-xs" />}
                    {origin && <LineMemoryRemark from={origin.vat} documentId={origin.document_id} />}
                  </div>
                  {applyLink(i, 'vat_code_id')}
                </td>
                <td className="py-1 text-right tabular-nums whitespace-nowrap overflow-hidden text-ellipsis text-ink-2">
                  {qty !== null && price !== null ? <Money minor={lineAmountE4(qty, price)} currency={currency} /> : '—'}
                </td>
                <td className="py-1 pl-1">
                  {!readOnly && (
                    <button type="button" aria-label={t('lines.remove', { n: i + 1 })} onClick={() => onChange(lines.filter((_, j) => j !== i))}
                      className="p-1 text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
                  )}
                  {readOnly && onMakeAsset && (
                    <button type="button" aria-label={t('lines.makeAsset', { n: i + 1 })} title={t('lines.makeAssetHint')} onClick={() => onMakeAsset(i)}
                      className="p-1 text-ink-4 hover:text-accent"><Armchair size={12} /></button>
                  )}
                </td>
              </tr>
              {accounts.length > 0 && (
                <tr>
                  <td colSpan={6} className="pb-1.5 pl-1">
                    <div className="flex min-w-0 items-center gap-1 text-2xs text-ink-4">
                      <span aria-hidden className="shrink-0">{t('lines.category')}</span>
                      {readOnly
                        ? <span className="truncate text-ink-3">{categories.find(c => c.id === (l.ledger_account_id ?? ''))?.label}</span>
                        : <div className="min-w-0 max-w-[60%]"><SearchSelect value={l.ledger_account_id ?? ''} options={categoriesFor(l.ledger_account_id)} onChange={id => pick(i, 'ledger_account_id', id || null)}
                            label={`${t('lines.category')} ${i + 1}`} searchLabel={t('lines.findCategory')} noMatches={t('doc.noMatches')}
                            className="rounded px-1 py-0.5 text-2xs text-ink-3 hover:bg-hover" /></div>}
                      {origin && <LineMemoryRemark from={origin.category} documentId={origin.document_id} />}
                      {applyLink(i, 'ledger_account_id')}
                      {hint && <span className="min-w-0 truncate text-ink-4" title={hint} data-testid="incoming-category-hint">· {hint}</span>}
                    </div>
                  </td>
                </tr>
              )}
              </Fragment>
            )
          })}
        </tbody>
      </table>
      {!readOnly && (
        <button type="button" onClick={() => onChange([...lines, newLineDraft(lines[lines.length - 1]?.vat_code_id ?? codes[0]?.id ?? null)])}
          className="flex items-center gap-1 text-xs text-accent hover:underline">
          <Plus size={12} /> {t('lines.add')}
        </button>
      )}
    </section>
  )
}
