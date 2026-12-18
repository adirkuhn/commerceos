import { useEffect, useState } from 'react'
import { Merge } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import { backdrop, errorCodeText, overlay, panel, primary, secondary } from '../bank/ui'
import { mergeLedgerAccount, previewLedgerAccountMerge, type LedgerAccountMergeCount, type LedgerAccountMergePlan } from './api'
import type { LedgerAccount } from './types'

// LedgerMergeDialog merges one account of a pair listed as one account
// twice into the other, after the shop picked the one to keep (a first,
// unless it is archived) and saw what moves: the preview names both
// accounts and lists what would move to the kept one (rules, defaults,
// mappings, drafts...) and what refuses the merge (bookings, payments,
// issued documents: archive instead). Merge stays off while refused.
export function LedgerMergeDialog({ a, b, onClose, onMerged }: {
  a: LedgerAccount
  b: LedgerAccount
  onClose: () => void
  onMerged: () => void
}) {
  const { t } = useTranslation('settings')
  const { token } = useAuth()
  const [keepId, setKeepId] = useState(a.archived && !b.archived ? b.id : a.id)
  const [plan, setPlan] = useState<LedgerAccountMergePlan | null>(null)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const keep = keepId === a.id ? a : b
  const drop = keepId === a.id ? b : a

  useEffect(() => {
    let live = true
    setPlan(null)
    setError('')
    previewLedgerAccountMerge(token ?? '', drop.id, keep.id)
      .then(p => { if (live) setPlan(p) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('chart.merge.failed')) })
    return () => { live = false }
  }, [token, keep.id, drop.id, t])

  async function confirm() {
    setSaving(true)
    setError('')
    try {
      await mergeLedgerAccount(token ?? '', drop.id, keep.id)
      onMerged()
      onClose()
    } catch (e) {
      setError(apiErrorText(e) ?? t('chart.merge.failed'))
    } finally {
      setSaving(false)
    }
  }

  const name = (x: LedgerAccount) => `${x.code} ${x.name}`
  const title = t('chart.merge.title')
  const list = (items: LedgerAccountMergeCount[], testId: string) => (
    <ul className="space-y-0.5 text-xs text-ink-2" data-testid={testId}>
      {items.map(i => (
        <li key={i.ref} className="flex justify-between gap-3">
          <span>{t(`chart.merge.ref.${i.ref}`)}</span>
          <span className="tabular-nums text-ink-3">{i.count}</span>
        </li>
      ))}
    </ul>
  )
  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={title} role="alertdialog">
      <div className={backdrop} onClick={() => { if (!saving) onClose() }} />
      <div className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{title}</h3>
        <fieldset className="space-y-1 text-xs text-ink-2">
          <legend className="mb-1 text-2xs font-medium text-ink-4">{t('chart.merge.keepLabel')}</legend>
          {[a, b].map(x => (
            <label key={x.id} className="flex items-center gap-1.5">
              <input type="radio" name="ledger-merge-keep" checked={keepId === x.id} disabled={saving} onChange={() => setKeepId(x.id)} />
              {name(x)}{x.archived ? ` (${t('chart.duplicates.archived')})` : ''}
            </label>
          ))}
        </fieldset>
        <p className="text-xs text-ink-3">{t('chart.merge.intro', { keep: name(keep), drop: name(drop) })}</p>
        {!plan && !error && <p className="text-xs text-ink-4">{t('chart.merge.loading')}</p>}
        {plan && plan.blocks.length > 0 && (
          <div className="space-y-1">
            <p className="text-xs font-medium text-ink">{t('chart.merge.blockedBy', { drop: name(drop) })}</p>
            {list(plan.blocks, 'ledger-merge-blocks')}
          </div>
        )}
        {plan && plan.refusal === '' && (plan.moves.length > 0 ? (
          <div className="space-y-1">
            <p className="text-xs font-medium text-ink">{t('chart.merge.moves', { keep: name(keep) })}</p>
            {list(plan.moves, 'ledger-merge-moves')}
          </div>
        ) : <p className="text-xs text-ink-3">{t('chart.merge.nothingMoves', { drop: name(drop) })}</p>)}
        {plan && plan.refusal !== '' && <p role="alert" className="text-xs text-danger">{errorCodeText(plan.refusal)}</p>}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} disabled={saving} className={secondary}>{t('chart.merge.cancel')}</button>
          <button type="button" onClick={() => { void confirm() }} disabled={saving || !plan || plan.refusal !== ''} className={primary}>
            <Merge size={13} /> {t('chart.merge.confirm')}
          </button>
        </div>
      </div>
    </Dialog>
  )
}
