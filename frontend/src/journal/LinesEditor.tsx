import clsx from 'clsx'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { LedgerAccount } from '../bookkeeping/types'
import { useMoneyFormat } from '../format/amountVisibility'
import { input, secondary } from '../bank/ui'
import type { Supplier } from '../suppliers/types'
import { AccountSelect } from './AccountSelect'
import { PartyField } from './PartyField'
import { emptyLine, totals, type DraftLine } from './lines'

// The lines of an entry being typed in: an account, a text and a debit or
// a credit each, with what they come to and whether they balance.
// With parties, a line on the debtors account can name the customer who
// owes it, one on creditors the supplier it is owed to.
export function LinesEditor({ accounts, currency, lines, onChange, disabled, parties }: {
  accounts: LedgerAccount[]
  currency: string
  lines: DraftLine[]
  onChange: (lines: DraftLine[]) => void
  disabled?: boolean
  parties?: { token: string; suppliers: Supplier[] }
}) {
  const { t } = useTranslation('journal')
  const money = useMoneyFormat()
  const sum = totals(lines)
  const set = (key: number, patch: Partial<DraftLine>) => onChange(lines.map(l => (l.key === key ? { ...l, ...patch } : l)))

  return (
    <div className="space-y-2">
      <div className={clsx('overflow-x-auto', parties && 'md:overflow-visible')}>
        <table className="w-full text-xs">
          <thead>
            <tr className="text-left text-2xs text-ink-4 caps-label">
              <th className="pb-1 pr-2 font-medium min-w-48">{t('editor.account')}</th>
              <th className="pb-1 pr-2 font-medium min-w-32">{t('editor.text')}</th>
              <th className="pb-1 pr-2 font-medium text-right w-28">{t('editor.debit')}</th>
              <th className="pb-1 pr-2 font-medium text-right w-28">{t('editor.credit')}</th>
              <th className="w-8" />
            </tr>
          </thead>
          <tbody>
            {lines.map((l, i) => (
              <tr key={l.key} className="align-top">
                <td className="py-1 pr-2">
                  <AccountSelect id={`line-${l.key}-account`} label={t('editor.accountOf', { n: i + 1 })} accounts={accounts}
                    value={l.account} onChange={account => set(l.key, { account, party: undefined })} disabled={disabled} />
                  {parties && <PartyField {...parties} n={i + 1} role={accounts.find(a => a.id === l.account)?.role} value={l.party}
                    onChange={party => set(l.key, { party })} disabled={disabled} />}
                </td>
                <td className="py-1 pr-2">
                  <input aria-label={t('editor.textOf', { n: i + 1 })} maxLength={500} value={l.description} disabled={disabled}
                    onChange={e => set(l.key, { description: e.target.value })} className={input} />
                </td>
                <td className="py-1 pr-2">
                  <input aria-label={t('editor.debitOf', { n: i + 1 })} inputMode="decimal" placeholder="0.00" value={l.debit} disabled={disabled}
                    onChange={e => set(l.key, { debit: e.target.value, ...(e.target.value.trim() ? { credit: '' } : {}) })}
                    className={`${input} text-right tabular-nums`} />
                </td>
                <td className="py-1 pr-2">
                  <input aria-label={t('editor.creditOf', { n: i + 1 })} inputMode="decimal" placeholder="0.00" value={l.credit} disabled={disabled}
                    onChange={e => set(l.key, { credit: e.target.value, ...(e.target.value.trim() ? { debit: '' } : {}) })}
                    className={`${input} text-right tabular-nums`} />
                </td>
                <td className="py-1 text-right">
                  <button type="button" aria-label={t('editor.removeLine', { n: i + 1 })} disabled={disabled || lines.length <= 2}
                    onClick={() => onChange(lines.filter(x => x.key !== l.key))} className="p-1 text-ink-4 hover:text-danger disabled:opacity-30">
                    <Trash2 size={12} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr className="border-t border-line text-ink">
              <td className="pt-2 pr-2" colSpan={2}>
                <button type="button" onClick={() => onChange([...lines, emptyLine()])} disabled={disabled} className={secondary}>
                  <Plus size={13} /> {t('editor.addLine')}
                </button>
              </td>
              <td className="pt-2 pr-2 text-right tabular-nums font-medium" aria-label={`${t('editor.total')} ${t('editor.debit')}`}>{money(sum.debit, currency)}</td>
              <td className="pt-2 pr-2 text-right tabular-nums font-medium" aria-label={`${t('editor.total')} ${t('editor.credit')}`}>{money(sum.credit, currency)}</td>
              <td />
            </tr>
          </tfoot>
        </table>
      </div>
      <p role="status" className={clsx('text-xs font-medium min-h-4', sum.difference !== 0 ? 'text-danger' : 'text-success')}>
        {sum.difference === 0 ? (sum.debit > 0 ? t('editor.balanced') : '') : t('editor.off', { amount: money(Math.abs(sum.difference), currency) })}
      </p>
    </div>
  )
}
