import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../../api/apiErrorText'
import { input, label, primary, secondary } from '../../bank/ui'
import { MonthYearSelect } from '../../components/common/MonthYearSelect'
import { useConfirm } from '../../components/common/useConfirm'
import { useDateFormat } from '../../format/DateFormatProvider'
import { previewBooksStart, setBooksStart } from '../../journal/api'
import type { BooksStartPreview, Periods } from '../../journal/types'

// The books always start on the first of a month, so only a month is picked.
const month = (day: string) => day.slice(0, 7)

// The day the books start: documents dated before it stay as records and
// are not booked. Setting it removes their bookings for good, so what
// goes is asked first and shown to confirm, or the reasons it cannot.
export function BooksStartPanel({ token, from, isOwner, onPeriods }: {
  token: string
  /** The day now, '' for none. */
  from: string
  isOwner: boolean
  onPeriods: (p: Periods) => void
}) {
  const { t } = useTranslation('settings')
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [date, setDate] = useState(from)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [blocked, setBlocked] = useState<BooksStartPreview | null>(null)
  const [saved, setSaved] = useState(false)
  useEffect(() => setDate(from), [from])

  function question(to: string | null, p: BooksStartPreview) {
    if (to === null) return { title: t('bookkeeping.booksStart.clearTitle'), message: t('bookkeeping.booksStart.clearBody'), confirmLabel: t('bookkeeping.booksStart.clear') }
    const title = t('bookkeeping.booksStart.confirmTitle', { date: formatDate(to) })
    const confirmLabel = t('bookkeeping.booksStart.save')
    if (from && to < from) return { title, message: t('bookkeeping.booksStart.confirmBack'), confirmLabel }
    const parts = [p.entries > 0 ? t('bookkeeping.booksStart.confirmRemove', { count: p.entries }) : t('bookkeeping.booksStart.confirmNothing')]
    if (p.vat_periods_filed_elsewhere > 0) parts.push(t('bookkeeping.booksStart.confirmElsewhere', { count: p.vat_periods_filed_elsewhere }))
    return { title, message: parts.join(' '), confirmLabel, destructive: p.entries > 0 }
  }

  async function change(to: string | null) {
    setBusy(true)
    setError('')
    setBlocked(null)
    setSaved(false)
    try {
      const preview = await previewBooksStart(token, to)
      if (preview.blockers.length > 0) {
        setBlocked(preview)
        return
      }
      if (!(await confirm(question(to, preview)))) return
      onPeriods(await setBooksStart(token, to))
      setSaved(true)
    } catch (e) {
      setError(apiErrorText(e) ?? t('bookkeeping.booksStart.failed'))
    } finally {
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => { e.preventDefault(); void change(date) }

  return (
    <section aria-labelledby="bk-start-title" className="space-y-3" data-testid="books-start">
      {confirmDialog}
      <h3 id="bk-start-title" className="text-base font-semibold text-ink">{t('bookkeeping.booksStart.title')}</h3>
      <p className="text-xs text-ink-3">
        {t('bookkeeping.booksStart.hint')}{' '}
        <Link to="/bookkeeping/opening-balance" className="text-accent hover:underline">{t('bookkeeping.booksStart.openingLink')}</Link>
      </p>
      <form onSubmit={submit} className="flex flex-wrap items-end gap-2">
        <div>
          <span id="bk-books-from" className={label}>{t('bookkeeping.booksStart.date')}</span>
          <MonthYearSelect labelledBy="bk-books-from" value={month(date)} disabled={!isOwner || busy} onChange={m => setDate(m ? `${m}-01` : '')} className={input} />
        </div>
        {isOwner && <button type="submit" disabled={busy || !date || date === from} className={primary}>{t('bookkeeping.booksStart.save')}</button>}
        {isOwner && from && <button type="button" disabled={busy} onClick={() => { void change(null) }} className={secondary}>{t('bookkeeping.booksStart.clear')}</button>}
      </form>
      {!isOwner && <p className="text-xs text-ink-4">{t('bookkeeping.booksStart.ownerOnly')}</p>}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {blocked && (
        <div role="alert" className="text-xs text-danger">
          <p>{t('bookkeeping.booksStart.blocked')}</p>
          <ul className="list-disc pl-4">
            {blocked.blockers.map(b => <li key={b}>{t(`bookkeeping.booksStart.blocker.${b}`, { own: blocked.own_entries })}</li>)}
          </ul>
        </div>
      )}
      {saved && <p role="status" className="text-xs text-success">{t('bookkeeping.booksStart.saved')}</p>}
    </section>
  )
}
