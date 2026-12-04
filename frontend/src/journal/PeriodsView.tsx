import { useCallback, useEffect, useState } from 'react'
import clsx from 'clsx'
import { Lock, LockOpen } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import i18next from 'i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { backdrop, input, overlay, panel, primary, secondary } from '../bank/ui'
import { closeYear, closingPreview, getPeriods, reopenYear, setVATFrequency } from './api'
import { BooksHeader, type BooksTab } from './BooksHeader'
import { VAT_FREQUENCIES, type ClosingPreview, type FinancialYear, type Periods, type VATFrequency } from './types'

const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label text-left'

function StatusBadge({ locked, text }: { locked: boolean; text: string }) {
  return (
    <span className={clsx('inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-2xs font-medium whitespace-nowrap',
      locked ? 'bg-hover text-ink-3' : 'bg-success/10 text-success')}>
      {locked ? <Lock size={11} /> : <LockOpen size={11} />} {text}
    </span>
  )
}

// Periods (/bookkeeping/periods): the financial years with close and
// reopen, how often the VAT return is filed, the VAT periods, and how far
// the books are locked. Owners and admins close years and set the
// frequency; only the owner reopens a year.
export function PeriodsView({ token, currency, canPost, isOwner, onTab }: {
  token: string
  currency: string
  canPost: boolean
  isOwner: boolean
  onTab: (tab: BooksTab) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [data, setData] = useState<Periods | null>(null)
  const [error, setError] = useState('')
  const [closing, setClosing] = useState<FinancialYear | null>(null)
  const [reopening, setReopening] = useState<FinancialYear | null>(null)
  const [saving, setSaving] = useState(false)

  const load = useCallback(() => {
    getPeriods(token)
      .then(d => { setData(d); setError('') })
      .catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
  }, [token, t])
  useEffect(load, [load])

  const span = (y: { start_date: string; end_date: string }) => `${formatDate(y.start_date)} – ${formatDate(y.end_date)}`

  async function changeFrequency(f: VATFrequency) {
    setSaving(true)
    try {
      setData(await setVATFrequency(token, f))
      setError('')
    } catch (e) {
      setError(apiErrorText(e) ?? t('periods.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  const lock = data?.lock
  return (
    <div className="flex flex-col h-full overflow-auto">
      <BooksHeader tab="periods" onTab={onTab} />
      <div className="px-5 py-3 border-b border-line space-y-1">
        <p className="text-xs text-ink-4">{t('periods.intro')}</p>
        {lock && (
          <p role="status" className="flex items-center gap-1.5 text-xs text-ink-2">
            {lock.locked_until ? <Lock size={13} /> : <LockOpen size={13} />}
            {lock.locked_until && lock.first_open_date
              ? t('periods.lockUntil', { date: formatDate(lock.locked_until), first: formatDate(lock.first_open_date) })
              : t('periods.lockNone')}
          </p>
        )}
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {data && data.years.length === 0 && <p className="px-5 py-8 text-center text-xs text-ink-3">{t('periods.noChart')}</p>}
      {data && data.years.length > 0 && (
        <div className="grid gap-6 p-5 lg:grid-cols-2 items-start">
          <section aria-labelledby="years-heading" className="rounded-xl border border-line bg-raised overflow-hidden">
            <h2 id="years-heading" className="px-3 py-2.5 text-xs font-semibold text-ink border-b border-line">{t('periods.years')}</h2>
            <table className="w-full text-xs">
              <thead className="border-b border-line bg-sunken">
                <tr>
                  <th className={TH}>{t('periods.period')}</th>
                  <th className={TH}>{t('periods.status')}</th>
                  <th className={TH}><span className="sr-only">{t('periods.close')}</span></th>
                </tr>
              </thead>
              <tbody>
                {[...data.years].reverse().map(y => (
                  <tr key={y.id} className="border-b border-line/60 last:border-0">
                    <td className="px-3 py-2 whitespace-nowrap text-ink">{span(y)}</td>
                    <td className="px-3 py-2">
                      <StatusBadge locked={y.status === 'closed'} text={y.status === 'closed' ? t('periods.statusClosed') : t('periods.statusOpen')} />
                      {y.closed_at && <span className="ml-2 text-2xs text-ink-4">{t('periods.closedOn')} {formatDate(y.closed_at.slice(0, 10))}</span>}
                    </td>
                    <td className="px-3 py-2 text-right">
                      {canPost && y.closable && (
                        <button type="button" onClick={() => setClosing(y)} className={`${secondary} ml-auto`}><Lock size={13} /> {t('periods.close')}</button>
                      )}
                      {y.reopenable && (isOwner
                        ? <button type="button" onClick={() => setReopening(y)} className={`${secondary} ml-auto`}><LockOpen size={13} /> {t('periods.reopen')}</button>
                        : <span className="text-2xs text-ink-4">{t('periods.ownerOnly')}</span>)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>

          <section aria-labelledby="vat-heading" className="rounded-xl border border-line bg-raised overflow-hidden">
            <div className="flex flex-wrap items-end gap-3 px-3 py-2.5 border-b border-line">
              <h2 id="vat-heading" className="text-xs font-semibold text-ink mr-auto">{t('periods.vat')}</h2>
              <label className="text-2xs text-ink-4">{t('periods.frequency')}
                <select value={data.vat_frequency} disabled={!canPost || saving} onChange={e => changeFrequency(e.target.value as VATFrequency)}
                  className={`${input} mt-0.5 w-36`}>
                  {VAT_FREQUENCIES.map(f => <option key={f} value={f}>{t(`periods.freq.${f}`)}</option>)}
                </select>
              </label>
            </div>
            <p className="px-3 py-2 text-2xs text-ink-4 border-b border-line">{t('periods.freqHint')} {t('periods.filedLater')}</p>
            <table className="w-full text-xs">
              <thead className="border-b border-line bg-sunken">
                <tr>
                  <th className={TH}>{t('periods.period')}</th>
                  <th className={TH}>{t('periods.frequency')}</th>
                  <th className={TH}>{t('periods.status')}</th>
                </tr>
              </thead>
              <tbody>
                {[...data.vat_periods].reverse().map(p => (
                  <tr key={p.id} className="border-b border-line/60 last:border-0">
                    <td className="px-3 py-2 whitespace-nowrap text-ink">{span(p)}</td>
                    <td className="px-3 py-2 text-ink-3">{t(`periods.freq.${p.frequency}`)}</td>
                    <td className="px-3 py-2">
                      <StatusBadge locked={p.status === 'filed'} text={p.status === 'filed' ? t('periods.statusFiled') : t('periods.statusOpen')} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        </div>
      )}
      {closing && (
        <CloseDialog token={token} currency={currency} year={closing} title={t('periods.closeTitle', { period: span(closing) })}
          onClose={() => setClosing(null)} onDone={() => { setClosing(null); load() }} />
      )}
      {reopening && (
        <ReopenDialog token={token} year={reopening} title={t('periods.reopenTitle', { period: span(reopening) })}
          onClose={() => setReopening(null)} onDone={() => { setReopening(null); load() }} />
      )}
    </div>
  )
}

function CloseDialog({ token, currency, year, title, onClose, onDone }: {
  token: string
  currency: string
  year: FinancialYear
  title: string
  onClose: () => void
  onDone: () => void
}) {
  const { t } = useTranslation('journal')
  const [preview, setPreview] = useState<ClosingPreview | null>(null)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let live = true
    closingPreview(token, year.id)
      .then(p => { if (live) setPreview(p) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, year.id, t])

  async function confirm() {
    setSaving(true)
    setError('')
    try {
      await closeYear(token, year.id)
      onDone()
    } catch (e) {
      setError(apiErrorText(e) ?? t('periods.closeFailed'))
    } finally {
      setSaving(false)
    }
  }

  const blocked = preview?.blocked_code
  const account = preview ? `${preview.result_account.code} ${preview.result_account.name}` : ''
  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={title}>
      <div className={backdrop} onClick={onClose} />
      <div className={`${panel} max-w-lg space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{title}</h3>
        {preview && <p className="text-xs text-ink-3">{t('periods.closeIntro', { account })}</p>}
        {preview && preview.lines.length === 0 && <p className="text-xs text-ink-3">{t('periods.noMovement')}</p>}
        {preview && preview.lines.length > 0 && (
          <table className="w-full text-xs">
            <thead className="border-b border-line">
              <tr>
                <th className={TH}>{t('periods.account')}</th>
                <th className={`${TH} text-right`}>{t('periods.balance')}</th>
              </tr>
            </thead>
            <tbody>
              {preview.lines.map(l => (
                <tr key={l.ledger_account_id} className="border-b border-line/60">
                  <td className="px-3 py-1.5"><span className="font-mono text-ink-3 mr-2">{l.code}</span>{l.name}</td>
                  <td className="px-3 py-1.5 text-right tabular-nums"><Money minor={l.balance_minor} currency={currency} /></td>
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr className="font-semibold text-ink">
                <td className="px-3 py-2">{preview.result_minor >= 0 ? t('periods.profit') : t('periods.loss')}</td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={Math.abs(preview.result_minor)} currency={currency} /></td>
              </tr>
            </tfoot>
          </table>
        )}
        {blocked && <p role="alert" className="text-xs text-warning">{i18next.t(`errors:${blocked}` as 'errors:INTERNAL')}</p>}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('periods.cancel')}</button>
          <button type="button" onClick={confirm} disabled={saving || !preview || !!blocked} className={primary}>
            <Lock size={13} /> {t('periods.closeConfirm')}
          </button>
        </div>
      </div>
    </Dialog>
  )
}

function ReopenDialog({ token, year, title, onClose, onDone }: {
  token: string
  year: FinancialYear
  title: string
  onClose: () => void
  onDone: () => void
}) {
  const { t } = useTranslation('journal')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)

  async function confirm() {
    setSaving(true)
    setError('')
    try {
      await reopenYear(token, year.id)
      onDone()
    } catch (e) {
      setError(apiErrorText(e) ?? t('periods.reopenFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={title}>
      <div className={backdrop} onClick={onClose} />
      <div className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{title}</h3>
        <p className="text-xs text-ink-3">{t('periods.reopenIntro')}</p>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('periods.cancel')}</button>
          <button type="button" onClick={confirm} disabled={saving} className={primary}><LockOpen size={13} /> {t('periods.reopenConfirm')}</button>
        </div>
      </div>
    </Dialog>
  )
}

