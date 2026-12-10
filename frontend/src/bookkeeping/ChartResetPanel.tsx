import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { input, label as labelClass, secondary } from '../bank/ui'
import { Dialog } from '../components/common/Dialog'
import { resetChart } from './api'
import type { ChartResetBlocker } from './types'

// Settings > Chart of accounts, for owners and admins: start over while
// nothing but automatic postings used the chart. A reset removes the
// accounts and those postings; documents stay and post again on the new
// chart. Asks for a typed word so it is never a reflexive click.
export function ChartResetPanel({ blockers, onReset }: { blockers: ChartResetBlocker[]; onReset: () => void }) {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)

  return (
    <section aria-labelledby="chart-reset-title" className="space-y-2 border-t border-line pt-6">
      <h3 id="chart-reset-title" className="text-base font-semibold text-ink">{t('chart.reset.title')}</h3>
      {blockers.length === 0 ? (
        <>
          <p className="text-sm text-ink-3">{t('chart.reset.intro')}</p>
          <button type="button" className={secondary} onClick={() => setOpen(true)}>{t('chart.reset.open')}</button>
        </>
      ) : (
        <>
          <p className="text-sm text-ink-3">{t('chart.reset.blocked')}</p>
          <ul className="list-disc pl-5 text-sm text-ink-3">
            {blockers.map(b => <li key={b}>{t(`chart.reset.blocker.${b}`)}</li>)}
          </ul>
        </>
      )}
      {open && <ResetDialog onClose={() => setOpen(false)} onReset={() => { setOpen(false); onReset() }} />}
    </section>
  )
}

function ResetDialog({ onClose, onReset }: { onClose: () => void; onReset: () => void }) {
  const { t } = useTranslation('settings')
  const { token } = useAuth()
  const word = t('chart.reset.word')
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function run() {
    setBusy(true)
    setError('')
    try {
      await resetChart(token ?? '')
      onReset()
    } catch (e) {
      setError(apiErrorText(e) ?? t('chart.reset.failed'))
      setBusy(false)
    }
  }

  return (
    <Dialog onClose={onClose} role="alertdialog" initialFocus="dialog" dismissible={!busy}
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/30">
      <div className="w-full max-w-sm rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-3">
        <h3 className="text-sm font-semibold text-ink">{t('chart.reset.confirmTitle')}</h3>
        <p className="text-xs text-ink-3">{t('chart.reset.confirmBody')}</p>
        <div>
          <label htmlFor="chart-reset-word" className={labelClass}>{t('chart.reset.typeWord', { word })}</label>
          <input id="chart-reset-word" className={input} value={typed} autoComplete="off" disabled={busy}
            onChange={e => setTyped(e.target.value)} />
        </div>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className="px-3 py-1.5 rounded-lg text-xs font-medium bg-fill text-ink-2 hover:bg-hover" disabled={busy} onClick={onClose}>
            {t('chart.reset.cancel')}
          </button>
          <button type="button" className="px-3 py-1.5 rounded-lg text-xs font-medium text-white bg-red-600 hover:bg-red-700 disabled:opacity-50"
            disabled={busy || typed.trim().toLowerCase() !== word.toLowerCase()} onClick={() => { void run() }}>
            {t('chart.reset.confirm')}
          </button>
        </div>
      </div>
    </Dialog>
  )
}
