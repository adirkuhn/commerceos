import { useEffect, useState } from 'react'
import { Copy, Merge } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { listLedgerAccountDuplicates, type LedgerAccountDuplicatePair } from './api'
import { LedgerMergeDialog } from './LedgerMergeDialog'
import type { LedgerAccount } from './types'

// LedgerDuplicates lists the chart's accounts that look like one account
// twice (an import that added an account the chart scheme had already).
// With canEdit, each pair has a Merge: one account is folded into the
// other (LedgerMergeDialog) while nothing booked or issued names it;
// otherwise the shop books on one from now on and archives the other.
// accounts: the chart as shown, to look again after it changed; onMerged:
// the chart changed by a merge.
export function LedgerDuplicates({ accounts, canEdit = false, onMerged }: {
  accounts: LedgerAccount[]
  canEdit?: boolean
  onMerged?: () => void
}) {
  const { t } = useTranslation('settings')
  const { token } = useAuth()
  const [pairs, setPairs] = useState<LedgerAccountDuplicatePair[]>([])
  const [merging, setMerging] = useState<LedgerAccountDuplicatePair | null>(null)

  useEffect(() => {
    let live = true
    listLedgerAccountDuplicates(token ?? '')
      .then(p => { if (live) setPairs(p) })
      .catch(() => { if (live) setPairs([]) })
    return () => { live = false }
  }, [token, accounts])

  if (pairs.length === 0) return null
  const label = (a: LedgerAccount) => `${a.code} ${a.name}${a.archived ? ` (${t('chart.duplicates.archived')})` : ''}`
  return (
    <section aria-label={t('chart.duplicates.title')} className="rounded-lg border border-warning/30 bg-warning/5 p-3 text-xs space-y-2">
      <p className="flex items-center gap-1.5 font-medium text-ink">
        <Copy size={13} className="text-warning" /> {t('chart.duplicates.titleCount', { count: pairs.length })}
      </p>
      <p className="text-ink-3">{t('chart.duplicates.guidance')}</p>
      <ul className="space-y-1">
        {pairs.map(p => (
          <li key={`${p.a.id}:${p.b.id}`} className="flex flex-wrap items-center gap-2" data-testid="ledger-duplicate">
            <span className="text-ink-2">{label(p.a)}</span>
            <span className="text-ink-4">·</span>
            <span className="text-ink-2">{label(p.b)}</span>
            <span className="text-ink-4">{p.reasons.map(r => t(`chart.duplicates.reason.${r}`)).join(', ')}</span>
            {canEdit && (
              <button type="button" onClick={() => setMerging(p)}
                className="ml-auto flex items-center gap-1 rounded-md border border-line bg-raised px-2 py-0.5 text-2xs font-medium text-ink-2 hover:bg-hover"
                aria-label={t('chart.merge.mergeOf', { a: `${p.a.code} ${p.a.name}`, b: `${p.b.code} ${p.b.name}` })}>
                <Merge size={11} /> {t('chart.merge.button')}
              </button>
            )}
          </li>
        ))}
      </ul>
      {merging && (
        <LedgerMergeDialog a={merging.a} b={merging.b} onClose={() => setMerging(null)} onMerged={() => onMerged?.()} />
      )}
    </section>
  )
}
