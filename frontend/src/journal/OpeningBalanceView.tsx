import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import type { LedgerAccount } from '../bookkeeping/types'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { input, label, primary, secondary } from '../bank/ui'
import { listSuppliers } from '../suppliers/api'
import type { Supplier } from '../suppliers/types'
import { getOpening, getPeriodLock, setOpening } from './api'
import { BooksHeader } from './BooksHeader'
import { LinesEditor } from './LinesEditor'
import { draftFrom, emptyLine, today, toInput, yearOf, type DraftLine } from './lines'
import type { JournalEntry } from './types'
import { showApiError } from '../components/common/errorToast'

const startLines = (e: JournalEntry | null): DraftLine[] => (e ? [...draftFrom(e.lines), emptyLine()] : [emptyLine(), emptyLine()])

// Opening balance (/bookkeeping/opening-balance): the balances the books
// start from. Saving replaces it -- the old one is reversed, never changed.
export function OpeningBalanceView({ token, accounts, currency, canPost }: {
  token: string
  accounts: LedgerAccount[]
  currency: string
  canPost: boolean
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const [current, setCurrent] = useState<JournalEntry | null | undefined>(undefined)
  const [date, setDate] = useState(yearOf(today()).from)
  const [lines, setLines] = useState<DraftLine[]>(() => startLines(null))
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [saving, setSaving] = useState(false)
  const [suppliers, setSuppliers] = useState<Supplier[]>([])

  function show(e: JournalEntry | null) {
    setCurrent(e)
    setLines(startLines(e))
    if (e) setDate(e.entry_date)
  }

  useEffect(() => {
    let live = true
    // A new opening balance is dated the day the books start, when the
    // shop picked one. The lock failing to load keeps 1 January and says
    // so: a failed read must not pass for "no lock".
    Promise.all([getOpening(token), getPeriodLock(token).catch(err => { showApiError(err); return null })])
      .then(([e, lock]) => {
        if (!live) return
        show(e)
        if (!e && lock?.books_from) setDate(lock.books_from)
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, t])

  useEffect(() => {
    let live = true
    listSuppliers(token).then(l => { if (live) setSuppliers(l) }).catch(showApiError)
    return () => { live = false }
  }, [token])

  async function save(next: DraftLine[] | null) {
    setSaving(true)
    setError('')
    setNotice('')
    try {
      let body: Parameters<typeof setOpening>[2] = []
      if (next) {
        const checked = toInput(next)
        if ('problem' in checked) {
          setError(t(`editor.problem.${checked.problem}`))
          return
        }
        body = checked.lines
      }
      const saved = await setOpening(token, date, body)
      show(saved)
      setNotice(saved ? t('opening.saved') : t('opening.cleared'))
    } catch (err) {
      setError(apiErrorText(err) ?? t('opening.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  async function clear() {
    if (!(await confirm({ title: t('opening.clearConfirm'), confirmLabel: t('opening.clear'), destructive: true }))) return
    await save(null)
  }

  const submit = (e: FormEvent) => { e.preventDefault(); void save(lines) }

  return (
    <div className="flex flex-col h-full overflow-auto">
      {confirmDialog}
      <BooksHeader page="opening" />
      <form onSubmit={submit} className="p-5 space-y-4 max-w-4xl">
        <p className="text-xs text-ink-3">{t('opening.intro')}</p>
        {current !== undefined && (
          <p className="text-xs text-ink-4">{current ? t('opening.current', { date: formatDate(current.created_at) }) : t('opening.none')}</p>
        )}
        {!canPost && <p className="text-xs text-ink-4">{t('readOnly')}</p>}
        <div className="w-44">
          <label htmlFor="opening-date" className={label}>{t('opening.date')}</label>
          <input id="opening-date" type="date" required value={date} disabled={!canPost || saving} onChange={e => setDate(e.target.value)} className={input} />
        </div>
        <LinesEditor accounts={accounts} currency={currency} lines={lines} onChange={setLines} disabled={!canPost || saving} parties={{ token, suppliers }} />
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        {notice && <p role="status" className="text-xs text-success">{notice}</p>}
        {canPost && (
          <div className="flex gap-2">
            <button type="submit" disabled={saving} className={primary}>{saving ? t('opening.saving') : t('opening.save')}</button>
            {current && <button type="button" disabled={saving} onClick={() => { void clear() }} className={secondary}>{t('opening.clear')}</button>}
          </div>
        )}
      </form>
    </div>
  )
}
