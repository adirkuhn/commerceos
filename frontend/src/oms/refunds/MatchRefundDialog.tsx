import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Money, useMoneyFormat } from '../../format/amountVisibility'
import { Dialog } from '../../components/common/Dialog'
import { backdrop, overlay, panel, primary, secondary } from '../../bank/ui'
import { apiErrorText } from '../../api/apiErrorText'
import { refundRouteLabel } from './refundRoutes'
import type { SalesOrderRefund, SalesOrderRefundCandidate, SalesOrderRefundCheck } from '../types'

// "Match" (#295 part 2): reads the refund's route first ("Check again",
// sends nothing) and lists its refunds that could be this one; staff link
// one -- a different amount only when they accept it -- or, when none is,
// send this refund again. Matching pays nothing.
export function MatchRefundDialog({ refund, check, onCheck, onMatch, onTryAgain, onClose }: {
  refund: SalesOrderRefund
  // A check already made ("Check again" found candidates); otherwise the
  // dialog checks itself when it opens.
  check?: SalesOrderRefundCheck
  onCheck: () => Promise<SalesOrderRefundCheck>
  onMatch: (reference: string, acceptAmountDifference: boolean) => Promise<void>
  onTryAgain: (confirmDifferent: string[]) => Promise<void>
  onClose: () => void
}) {
  const { t } = useTranslation('orders')
  const money = useMoneyFormat()
  const route = refundRouteLabel(refund.route ?? '')
  const [result, setResult] = useState<SalesOrderRefundCheck | null>(check ?? null)
  const [chosen, setChosen] = useState('')
  const [accept, setAccept] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (check) return
    let live = true
    onCheck()
      .then(r => { if (live) setResult(r) })
      .catch((err: unknown) => { if (live) setError(apiErrorText(err) ?? t('refunds.actions.failed')) })
    return () => { live = false }
    // Checks once, when the dialog opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const candidates = result?.candidates ?? []
  const picked: SalesOrderRefundCandidate | undefined = candidates.find(c => c.reference === chosen)
  const differs = !!picked && picked.amount_minor_units !== refund.amount_minor_units
  const stillOpen = result?.refund.state === 'open'

  async function run(fn: () => Promise<void>) {
    setSaving(true)
    setError('')
    try {
      await fn()
    } catch (err) {
      setError(apiErrorText(err) ?? t('refunds.actions.failed'))
      setSaving(false)
    }
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!picked || (differs && !accept)) return
    void run(() => onMatch(picked.reference, differs))
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={t('refunds.actions.matchTitle', { route })}>
      <div className={backdrop} onClick={() => { if (!saving) onClose() }} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{t('refunds.actions.matchTitle', { route })}</h3>
        <p className="text-xs text-ink-3">{t('refunds.actions.matchIntro', { route, amount: money(refund.amount_minor_units, refund.currency_code) })}</p>
        {!result && !error && <p role="status" className="text-xs text-ink-4">{t('refunds.actions.matchReading', { route })}</p>}
        {result && !stillOpen && <p role="status" className="text-xs text-success">{t('refunds.actions.checked.matched', { route })}</p>}
        {result && stillOpen && candidates.length === 0 && (
          <p role="status" className="text-xs text-ink-3">{t('refunds.actions.matchNone', { route })}</p>
        )}
        {stillOpen && candidates.length > 0 && (
          <fieldset className="space-y-1.5" disabled={saving}>
            <legend className="sr-only">{t('refunds.actions.matchLegend', { route })}</legend>
            {candidates.map(c => (
              <label key={c.reference} className="flex items-center gap-2 p-2 rounded-lg border border-line has-[:checked]:border-accent cursor-pointer">
                <input type="radio" name="refund-candidate" value={c.reference} checked={chosen === c.reference}
                  onChange={() => { setChosen(c.reference); setAccept(false) }} className="accent-accent" />
                <span className="flex-1 min-w-0">
                  <span className="block text-xs font-mono text-ink truncate">{c.reference}</span>
                  <span className="block text-2xs text-ink-4">{t(`refunds.actions.candidateStatus.${c.status}`)}</span>
                </span>
                <Money minor={c.amount_minor_units} currency={c.currency_code} className="text-xs font-medium text-ink" />
              </label>
            ))}
          </fieldset>
        )}
        {differs && (
          <label className="flex items-start gap-2 text-xs text-warning">
            <input type="checkbox" checked={accept} onChange={e => setAccept(e.target.checked)} className="mt-0.5 accent-accent" />
            <span>{t('refunds.actions.matchAmountDiffers', {
              amount: money(refund.amount_minor_units, refund.currency_code),
              channel: money(picked.amount_minor_units, picked.currency_code),
            })}</span>
          </label>
        )}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex flex-wrap justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} disabled={saving} className={secondary}>{t('refunds.cancel')}</button>
          {stillOpen && result.refund.can_try_again && (
            <button type="button" disabled={saving} className={secondary}
              onClick={() => { void run(() => onTryAgain(candidates.map(c => c.reference))) }}>
              {candidates.length > 0 ? t('refunds.actions.differentTryAgain') : t('refunds.actions.tryAgain')}
            </button>
          )}
          {stillOpen && candidates.length > 0 && (
            <button type="submit" disabled={saving || !picked || (differs && !accept)} className={primary}>{t('refunds.actions.matchConfirm')}</button>
          )}
        </div>
      </form>
    </Dialog>
  )
}
