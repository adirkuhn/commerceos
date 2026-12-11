import { useTranslation } from 'react-i18next'
import { Armchair, Plus, Trash2 } from 'lucide-react'
import type { LedgerAccount, VatCode } from '../bookkeeping/types'
import { SearchSelect } from '../components/common/SearchSelect'
import { LineVatPicker } from '../documents/lines/LineVatPicker'
import { Money } from '../format/amountVisibility'
import { LineMemoryRemark, LineRemark } from './Remarks'
import type { LineOrigin } from './types'
import { formatQuantity, lineAmount, parseMinor, parseQuantity } from '../invoices/numbers'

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

export function lineDraftFrom(l: { id: string; description: string; quantity_milli: number; unit_price_minor: number; vat_code_id?: string | null; ledger_account_id?: string | null }, language: string): LineDraft {
  return {
    key: l.id, description: l.description, quantity: formatQuantity(l.quantity_milli, language),
    price: (l.unit_price_minor / 100).toFixed(2), vat_code_id: l.vat_code_id ?? null, ledger_account_id: l.ledger_account_id ?? null,
  }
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
  const categories: { id: string; label: string; archived?: boolean }[] = [
    { id: '', label: t('lines.noCategory') },
    ...accounts.map(a => ({ id: a.id, label: `${a.code} ${a.name}`, archived: a.archived })),
  ]
  // An archived account is offered only to the line that has it already.
  const categoriesFor = (current: string | null) => categories.filter(c => !c.archived || c.id === current)
  const field = 'w-full rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink disabled:bg-transparent disabled:border-transparent'

  return (
    <section aria-label={t('lines.title')} className="space-y-2">
      <h2 className="text-xs font-semibold text-ink-2 caps-label">{t('lines.title')}</h2>
      <table className="w-full text-xs">
        <thead>
          <tr className="text-ink-4">
            <th className="text-left font-medium py-1">{t('lines.description')}</th>
            <th className="text-right font-medium py-1 w-16">{t('lines.quantity')}</th>
            <th className="text-right font-medium py-1 w-24">{t('lines.price')}</th>
            <th className="text-left font-medium py-1 w-36">{t('lines.vat')}</th>
            <th className="text-right font-medium py-1 w-24">{t('lines.amount')}</th>
            <th className="w-6" />
          </tr>
        </thead>
        <tbody>
          {lines.map((l, i) => {
            const qty = parseQuantity(l.quantity)
            const price = parseMinor(l.price)
            const origin = origins[i]
            return (
              <tr key={l.key} className="align-top border-t border-line/60">
                <td className="py-1 pr-2">
                  <div className="flex items-center gap-1">
                    {origin && <LineRemark origin={origin} unsure={unsure} />}
                    <input aria-label={`${t('lines.description')} ${i + 1}`} value={l.description} disabled={readOnly}
                      onChange={e => set(i, { description: e.target.value })} className={field} />
                  </div>
                  {accounts.length > 0 && (
                    <div className="mt-1 flex items-center gap-1 text-2xs text-ink-4">
                      <span aria-hidden>{t('lines.category')}</span>
                      {readOnly
                        ? <span className="text-ink-3">{categories.find(c => c.id === (l.ledger_account_id ?? ''))?.label}</span>
                        : <SearchSelect value={l.ledger_account_id ?? ''} options={categoriesFor(l.ledger_account_id)} onChange={id => set(i, { ledger_account_id: id || null })}
                            label={`${t('lines.category')} ${i + 1}`} searchLabel={t('lines.findCategory')} noMatches={t('doc.noMatches')}
                            className="rounded px-1 py-0.5 text-2xs text-ink-3 hover:bg-hover" />}
                      {origin && <LineMemoryRemark from={origin.category} documentId={origin.document_id} />}
                    </div>
                  )}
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
                  <div className="flex items-center gap-1">
                    {readOnly
                      ? <span className="px-2 text-ink-3">{codes.find(c => c.id === l.vat_code_id)?.name ?? '—'}</span>
                      : <LineVatPicker codes={codes} value={l.vat_code_id} onChange={id => set(i, { vat_code_id: id })} label={`${t('lines.vat')} ${i + 1}`}
                          className="w-full rounded-md border border-line bg-raised px-2 py-1 text-xs" />}
                    {origin && <LineMemoryRemark from={origin.vat} documentId={origin.document_id} />}
                  </div>
                </td>
                <td className="py-1 text-right tabular-nums text-ink-2">
                  {qty !== null && price !== null ? <Money minor={lineAmount(qty, price)} currency={currency} /> : '—'}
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
