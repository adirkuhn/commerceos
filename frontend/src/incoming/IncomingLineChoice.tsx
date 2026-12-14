import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { formatQuantity } from '../invoices/numbers'
import type { LineChoice } from './types'

interface ChoiceLine {
  description: string
  quantity_milli: number
  amount_minor: number
}

// A new reading of a draft's file found other lines than the draft has:
// the two side by side (stacked on small widths), and the user keeps one.
export function IncomingLineChoice({ mine, mineGross, choice, currency, busy, onKeep, onUse }: {
  mine: ChoiceLine[]
  mineGross: number
  choice: LineChoice
  currency: string
  busy: boolean
  onKeep: () => void
  onUse: () => void
}) {
  const { t } = useTranslation('incoming')
  const titleId = useId()
  return (
    <section aria-labelledby={titleId} data-testid="incoming-line-choice" className="space-y-3 rounded-lg border border-warning/50 bg-warning/5 p-3">
      <div>
        <h2 id={titleId} className="text-xs font-semibold text-ink">{t('reading.choice.title')}</h2>
        <p className="text-2xs text-ink-3">{t('reading.choice.hint')}</p>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Column title={t('reading.choice.mine')} lines={mine} gross={mineGross} currency={currency} />
        <Column title={t('reading.choice.read')} lines={choice.lines} gross={choice.totals.gross_minor} currency={currency} />
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" onClick={onKeep} disabled={busy}
          className="px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50">{t('reading.choice.keep')}</button>
        <button type="button" onClick={onUse} disabled={busy}
          className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50">{t('reading.choice.use')}</button>
      </div>
    </section>
  )
}

function Column({ title, lines, gross, currency }: { title: string; lines: ChoiceLine[]; gross: number; currency: string }) {
  const { t, i18n } = useTranslation('incoming')
  const titleId = useId()
  return (
    <section aria-labelledby={titleId} className="min-w-0 rounded-md border border-line bg-raised p-2">
      <h3 id={titleId} className="mb-1 text-2xs font-semibold text-ink-2 caps-label">{title}</h3>
      <table className="w-full table-fixed text-xs">
        <colgroup>
          <col />
          <col className="w-12" />
          <col className="w-24" />
        </colgroup>
        <thead>
          <tr className="text-ink-4">
            <th className="text-left font-medium py-1 pr-2">{t('lines.description')}</th>
            <th className="text-right font-medium py-1 pr-2">{t('reading.choice.quantity')}</th>
            <th className="text-right font-medium py-1">{t('lines.amount')}</th>
          </tr>
        </thead>
        <tbody>
          {lines.length === 0 && <tr><td colSpan={3} className="py-1.5 text-ink-4">{t('lines.none')}</td></tr>}
          {lines.map((l, i) => (
            <tr key={i} className="align-top border-t border-line/60">
              <td className="py-1.5 pr-2 min-w-0">
                <span className="block min-w-0 break-words line-clamp-2 text-ink" title={l.description || undefined}>{l.description || '—'}</span>
              </td>
              <td className="py-1.5 pr-2 text-right tabular-nums text-ink-3">{formatQuantity(l.quantity_milli, i18n.language)}</td>
              <td className="py-1.5 text-right tabular-nums whitespace-nowrap text-ink-2"><Money minor={l.amount_minor} currency={currency} /></td>
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr className="border-t border-line font-semibold">
            <td colSpan={2} className="py-1.5 pr-2">{t('reading.choice.total')}</td>
            <td className="py-1.5 text-right tabular-nums whitespace-nowrap" data-testid="incoming-line-choice-total"><Money minor={gross} currency={currency} /></td>
          </tr>
        </tfoot>
      </table>
    </section>
  )
}
