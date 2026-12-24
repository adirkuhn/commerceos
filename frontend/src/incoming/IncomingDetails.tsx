import { Armchair, Pencil, Tag } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { LedgerAccount, VatCode } from '../bookkeeping/types'
import { Money } from '../format/amountVisibility'
import { parseQuantity } from '../invoices/numbers'
import { lineAmountE4, parseUnitPrice } from './unitPrice'
import { categoryHint, categoryLabel } from './categories'
import type { LineDraft } from './IncomingLines'
import { LineMemoryRemark, LineRemark } from './Remarks'
import { TotalsList } from './TotalsList'
import type { IncomingTotals } from './totals'
import type { LineOrigin } from './types'

// The lines of a purchase invoice or receipt as they read: the categories
// they are booked to, a short table and the totals. On a draft the whole
// block is one target: a click anywhere on it, or its button from the
// keyboard, opens the lines to change them.
export function IncomingDetails({ lines, origins = [], unsure = false, codes, accounts, currency, totals, creditNote = false, prices, onOpen, onMakeAsset }: {
  lines: LineDraft[]
  origins?: (LineOrigin | null)[]
  unsure?: boolean
  codes: VatCode[]
  accounts: LedgerAccount[]
  currency: string
  totals: IncomingTotals | null
  /** The lines are a credit note's: what the supplier pays back. */
  creditNote?: boolean
  /** The currency and whether prices include VAT, with their remarks. */
  prices?: ReactNode
  /** Opens the lines editor; left out when the lines cannot change. */
  onOpen?: () => void
  /** Set on a booked document: makes the line at index a fixed asset. */
  onMakeAsset?: (index: number) => void
}) {
  const { t } = useTranslation('incoming')
  const account = (id: string | null) => accounts.find(a => a.id === id)
  const categories = [...new Set(lines.map(l => l.ledger_account_id ?? ''))]
  const vatName = (id: string | null) => codes.find(c => c.id === id)?.name ?? '—'

  return (
    <section aria-label={t('lines.title')} data-testid="incoming-details" onClick={onOpen}
      className={`relative space-y-3 rounded-lg border border-line p-3 ${onOpen ? 'cursor-pointer hover:border-accent/60 hover:bg-hover/40' : ''}`}>
      <div className="flex items-center gap-2">
        <h2 className="text-xs font-semibold text-ink-2 caps-label">{t('lines.title')}</h2>
        {prices && <div className="flex min-w-0 flex-wrap items-center gap-1 text-2xs text-ink-4">{prices}</div>}
        {onOpen && (
          <button type="button" onClick={e => { e.stopPropagation(); onOpen() }}
            className="ml-auto flex items-center gap-1 text-xs text-accent hover:underline">
            <Pencil size={12} aria-hidden /> {t('lines.edit')}
          </button>
        )}
      </div>
      {lines.length > 0 && categories.length > 0 && (
        <ul className="flex flex-wrap gap-1.5" aria-label={t('lines.categories')}>
          {categories.map(id => {
            const a = account(id || null)
            const hint = categoryHint(a)
            return (
              <li key={id || 'none'} title={hint} className="inline-flex max-w-full items-center gap-1 rounded-full bg-accent/10 px-2 py-0.5 text-2xs text-accent">
                <Tag size={11} aria-hidden className="shrink-0" />
                <span className="truncate">{a ? a.name : t('lines.noCategory')}</span>
                {hint && <span className="truncate text-ink-4">· {hint}</span>}
              </li>
            )
          })}
        </ul>
      )}
      <table className="w-full table-fixed text-xs">
        <colgroup>
          <col />
          <col className="w-[30%]" />
          <col className="w-24" />
          <col className="w-24" />
          {onMakeAsset && <col className="w-7" />}
        </colgroup>
        <thead>
          <tr className="text-ink-4">
            <th className="text-left font-medium py-1 pr-2">{t('lines.description')}</th>
            <th className="text-left font-medium py-1 pr-2">{t('lines.category')}</th>
            <th className="text-left font-medium py-1 pr-2">{t('lines.vat')}</th>
            <th className="text-right font-medium py-1">{t('lines.amount')}</th>
            {onMakeAsset && <th />}
          </tr>
        </thead>
        <tbody>
          {lines.length === 0 && (
            <tr><td colSpan={onMakeAsset ? 5 : 4} className="py-2 text-ink-4">{t('lines.none')}</td></tr>
          )}
          {lines.map((l, i) => {
            const qty = parseQuantity(l.quantity)
            const price = parseUnitPrice(l.price)
            const a = account(l.ledger_account_id)
            const hint = categoryHint(a)
            const origin = origins[i]
            return (
              <tr key={l.key} className="align-top border-t border-line/60">
                <td className="py-1.5 pr-2">
                  <div className="flex items-start gap-1">
                    {origin && <LineRemark origin={origin} unsure={unsure} />}
                    <span className="min-w-0 break-words line-clamp-3 text-ink" title={l.description || undefined}>
                      {l.quantity && l.quantity !== '1' && <span className="text-ink-3 tabular-nums">{l.quantity} × </span>}
                      {l.description || '—'}
                    </span>
                  </div>
                </td>
                <td className="py-1.5 pr-2 min-w-0">
                  <span className="flex min-w-0 items-center gap-1">
                    <span className="truncate text-ink-3" title={a ? categoryLabel(a) : undefined}>{a ? a.name : t('lines.noCategory')}</span>
                    {origin && <LineMemoryRemark from={origin.category} documentId={origin.document_id} />}
                  </span>
                  {hint && <span className="block truncate text-2xs text-ink-4" title={hint}>{hint}</span>}
                </td>
                <td className="py-1.5 pr-2">
                  <span className="flex min-w-0 items-center gap-1">
                    <span className="truncate text-ink-3" title={vatName(l.vat_code_id)}>{vatName(l.vat_code_id)}</span>
                    {origin && <LineMemoryRemark from={origin.vat} documentId={origin.document_id} />}
                  </span>
                </td>
                <td className="py-1.5 text-right tabular-nums whitespace-nowrap text-ink-2">
                  {qty !== null && price !== null ? <Money minor={lineAmountE4(qty, price)} currency={currency} /> : '—'}
                </td>
                {onMakeAsset && (
                  <td className="py-1 pl-1">
                    <button type="button" aria-label={t('lines.makeAsset', { n: i + 1 })} title={t('lines.makeAssetHint')} onClick={() => onMakeAsset(i)}
                      className="p-1 text-ink-4 hover:text-accent"><Armchair size={12} /></button>
                  </td>
                )}
              </tr>
            )
          })}
        </tbody>
      </table>
      {totals && lines.length > 0 && <TotalsList totals={totals} currency={currency} creditNote={creditNote} />}
    </section>
  )
}
