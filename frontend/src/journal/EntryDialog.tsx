import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../components/common/Dialog'
import { apiErrorText } from '../api/apiErrorText'
import type { LedgerAccount } from '../bookkeeping/types'
import { backdrop, input, label, overlay, panel, primary, secondary } from '../bank/ui'
import { createEntry } from './api'
import { LinesEditor } from './LinesEditor'
import { emptyLine, today, toInput, type DraftLine } from './lines'
import type { JournalEntry } from './types'

// Types in a journal entry by hand. It posts only once its debits equal
// its credits; after that it can only be reversed.
export function EntryDialog({ token, accounts, currency, onClose, onPosted }: {
  token: string
  accounts: LedgerAccount[]
  currency: string
  onClose: () => void
  onPosted: (entry: JournalEntry) => void
}) {
  const { t } = useTranslation('journal')
  const [date, setDate] = useState(today())
  const [description, setDescription] = useState('')
  const [lines, setLines] = useState<DraftLine[]>(() => [emptyLine(), emptyLine()])
  const [error, setError] = useState('')
  const [posting, setPosting] = useState(false)

  async function submit(e: FormEvent) {
    e.preventDefault()
    const checked = toInput(lines)
    if ('problem' in checked) {
      setError(t(`editor.problem.${checked.problem}`))
      return
    }
    setPosting(true)
    setError('')
    try {
      onPosted(await createEntry(token, { entry_date: date, description: description.trim(), lines: checked.lines }))
    } catch (err) {
      setError(apiErrorText(err) ?? t('editor.postFailed'))
    } finally {
      setPosting(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!posting} label={t('editor.title')}>
      <div className={backdrop} onClick={onClose} />
      <form onSubmit={submit} className={`${panel} max-w-3xl space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{t('editor.title')}</h3>
        <div className="grid grid-cols-1 sm:grid-cols-[10rem_1fr] gap-3">
          <div>
            <label htmlFor="entry-date" className={label}>{t('editor.date')}</label>
            <input id="entry-date" type="date" required value={date} onChange={e => setDate(e.target.value)} className={input} />
          </div>
          <div>
            <label htmlFor="entry-description" className={label}>{t('editor.description')}</label>
            <input id="entry-description" maxLength={500} value={description} onChange={e => setDescription(e.target.value)} className={input} />
          </div>
        </div>
        <LinesEditor accounts={accounts} currency={currency} lines={lines} onChange={setLines} disabled={posting} />
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('editor.cancel')}</button>
          <button type="submit" disabled={posting} className={primary}>{posting ? t('editor.posting') : t('editor.post')}</button>
        </div>
      </form>
    </Dialog>
  )
}
