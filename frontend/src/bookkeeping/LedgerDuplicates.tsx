import { useEffect, useState } from 'react'
import { Copy } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { listLedgerAccountDuplicates, type LedgerAccountDuplicatePair } from './api'
import type { LedgerAccount } from './types'

// LedgerDuplicates lists, read-only, the chart's accounts that look like
// one account twice (an import that added an account the chart scheme had
// already). They are never merged: the journal is append-only and has no
// reclassification, so each keeps the entries booked on it; the shop
// books on one from now on and archives the other. accounts: the chart as
// shown, to look again after it changed.
export function LedgerDuplicates({ accounts }: { accounts: LedgerAccount[] }) {
  const { t } = useTranslation('settings')
  const { token } = useAuth()
  const [pairs, setPairs] = useState<LedgerAccountDuplicatePair[]>([])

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
          <li key={`${p.a.id}:${p.b.id}`} className="flex flex-wrap gap-2" data-testid="ledger-duplicate">
            <span className="text-ink-2">{label(p.a)}</span>
            <span className="text-ink-4">·</span>
            <span className="text-ink-2">{label(p.b)}</span>
            <span className="text-ink-4">{p.reasons.map(r => t(`chart.duplicates.reason.${r}`)).join(', ')}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
