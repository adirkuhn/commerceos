import { useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { ArrowLeft, Undo2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import type { LedgerAccount } from '../bookkeeping/types'
import { Dialog } from '../components/common/Dialog'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { backdrop, input, label, overlay, panel, primary, secondary } from '../bank/ui'
import { accountLabel } from './AccountSelect'
import { getEntry, getPeriodLock, reverseEntry } from './api'
import { KindBadge } from './JournalList'
import { today } from './lines'
import { entrySourceEntity, entrySourcePath } from './posting'
import type { JournalEntry, JournalLine, JournalSource, PeriodLock } from './types'
import { EntityLink } from '../entities/EntityLink'
import { EntityHoverCard } from '../entities/EntityHoverCard'

const TH = 'px-3 py-2 font-medium text-ink-4 caps-label'

// One journal entry (/bookkeeping/entries/<id>) with its lines. An entry
// typed in by hand can be reversed here; it is never changed.
export function EntryPage({ token, id, accounts, currency, canPost, onBack, onOpen, onAccount }: {
  token: string
  id: string
  accounts: LedgerAccount[]
  currency: string
  canPost: boolean
  onBack: () => void
  onOpen: (id: string) => void
  onAccount: (id: string) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate, formatDateTime } = useDateFormat()
  const [entry, setEntry] = useState<JournalEntry | null>(null)
  const [error, setError] = useState('')
  const [reversing, setReversing] = useState(false)

  useEffect(() => {
    let live = true
    getEntry(token, id)
      .then(e => { if (live) { setEntry(e); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, id, t])

  const canReverse = canPost && entry?.kind === 'manual' && !entry.reversed_by_entry_id

  return (
    <div className="flex flex-col h-full overflow-auto">
      {reversing && entry && (
        <ReverseDialog token={token} entry={entry} onClose={() => setReversing(false)} onReversed={r => { setReversing(false); onOpen(r.id) }} />
      )}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
          <ArrowLeft size={13} /> {t('entry.back')}
        </button>
        <h1 className="text-sm font-semibold text-ink min-w-0 truncate">{entry?.description || t('entry.title')}</h1>
        {entry && <KindBadge kind={entry.kind} />}
        {canReverse && (
          <button type="button" onClick={() => setReversing(true)} className={`${secondary} ml-auto`}><Undo2 size={13} /> {t('entry.reverse')}</button>
        )}
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {entry && (
        <div className="p-5 space-y-4 max-w-4xl">
          <dl className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
            <div><dt className="text-2xs text-ink-4 caps-label">{t('entry.date')}</dt><dd className="text-ink">{formatDate(entry.entry_date)}</dd></div>
            <div><dt className="text-2xs text-ink-4 caps-label">{t('entry.kind')}</dt><dd className="text-ink">{t(`kind.${entry.kind}`)}</dd></div>
            <div><dt className="text-2xs text-ink-4 caps-label">{t('entry.total')}</dt><dd className="text-ink tabular-nums"><Money minor={entry.total_minor} currency={currency} /></dd></div>
            <div><dt className="text-2xs text-ink-4 caps-label">{t('entry.posted')}</dt><dd className="text-ink">{formatDateTime(entry.created_at)}</dd></div>
          </dl>
          {entry.source && <SourceLine source={entry.source} />}
          {entry.document_date && (
            <p className="text-xs text-ink-3" data-testid="entry-document-date">
              {entry.corrects_vat_period
                ? t('entry.correction', {
                  date: formatDate(entry.document_date),
                  from: formatDate(entry.corrects_vat_period.start_date), to: formatDate(entry.corrects_vat_period.end_date),
                })
                : t('entry.moved', { date: formatDate(entry.document_date) })}
            </p>
          )}
          {entry.reverses_entry_id && (
            <p className="text-xs text-ink-3">{t('entry.reverses')}{' '}
              <EntityHoverCard type="journal-entry" id={entry.reverses_entry_id}>
                <button type="button" onClick={() => onOpen(entry.reverses_entry_id!)} className="text-accent hover:underline">{t('entry.openReversed')}</button>
              </EntityHoverCard>
            </p>
          )}
          {entry.reversed_by_entry_id && (
            <p className="text-xs text-warning">{t('entry.reversedBy')}{' '}
              <EntityHoverCard type="journal-entry" id={entry.reversed_by_entry_id}>
                <button type="button" onClick={() => onOpen(entry.reversed_by_entry_id!)} className="text-accent hover:underline">{t('entry.openReversal')}</button>
              </EntityHoverCard>
            </p>
          )}
          <table className="w-full text-xs border border-line rounded-lg overflow-hidden">
            <thead className="bg-sunken border-b border-line">
              <tr>
                <th className={`${TH} text-left`}>{t('entry.account')}</th>
                <th className={`${TH} text-left`}>{t('entry.text')}</th>
                <th className={`${TH} text-right`}>{t('entry.debit')}</th>
                <th className={`${TH} text-right`}>{t('entry.credit')}</th>
              </tr>
            </thead>
            <tbody>
              {entry.lines.map(l => (
                <tr key={l.id} className="border-b border-line/60">
                  <td className="px-3 py-2">
                    <button type="button" onClick={() => onAccount(l.ledger_account_id)} className="text-left text-ink hover:underline">
                      {accountLabel(accounts, l.ledger_account_id) || t('entry.unknownAccount')}
                    </button>
                  </td>
                  <td className="px-3 py-2 text-ink-3">
                    {l.description}
                    {l.party_name && <span className="block text-ink-4"><PartyName line={l} /></span>}
                    {l.foreign_currency && l.foreign_amount_minor != null && (
                      <span className="block text-2xs text-ink-4 tabular-nums" data-testid="foreign-amount">
                        <Money minor={l.foreign_amount_minor} currency={l.foreign_currency} />
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-2 text-right tabular-nums">{l.debit_minor > 0 && <Money minor={l.debit_minor} currency={currency} />}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{l.credit_minor > 0 && <Money minor={l.credit_minor} currency={currency} />}</td>
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr className="font-medium text-ink">
                <td className="px-3 py-2" colSpan={2}>{t('entry.total')}</td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={entry.total_minor} currency={currency} /></td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={entry.total_minor} currency={currency} /></td>
              </tr>
            </tfoot>
          </table>
        </div>
      )}
    </div>
  )
}

// The customer or supplier a line is booked on, linked to its record.
function PartyName({ line }: { line: JournalLine }) {
  if (line.customer_id) return <EntityLink type="customer" id={line.customer_id} className="hover:underline">{line.party_name}</EntityLink>
  if (line.supplier_id) return <EntityLink type="supplier" id={line.supplier_id} className="hover:underline">{line.party_name}</EntityLink>
  return <>{line.party_name}</>
}

// Which document an entry was posted from, with a way to it. It follows
// the document: changing or removing the document reverses it.
function SourceLine({ source }: { source: JournalSource }) {
  const { t } = useTranslation('journal')
  const path = entrySourcePath(source)
  const record = entrySourceEntity(source)
  const link = path && <Link to={path} className="text-accent hover:underline">{t('entry.openSource')}</Link>
  return (
    <p className="text-xs text-ink-3">
      {t('entry.source', { doc: t(`posting.source.${source.type}`), version: source.version })}{' '}
      {record ? <EntityHoverCard type={record.type} id={record.id}>{link}</EntityHoverCard> : link}
    </p>
  )
}

function ReverseDialog({ token, entry, onClose, onReversed }: {
  token: string
  entry: JournalEntry
  onClose: () => void
  onReversed: (reversal: JournalEntry) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const first = today() < entry.entry_date ? entry.entry_date : today()
  const [date, setDate] = useState(first)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [lock, setLock] = useState<PeriodLock>({})

  // A locked entry date moves the reversal to the first open day.
  useEffect(() => {
    let live = true
    getPeriodLock(token)
      .then(l => {
        if (!live) return
        setLock(l)
        if (l.first_open_date && entry.entry_date < l.first_open_date) setDate(d => (d < l.first_open_date! ? l.first_open_date! : d))
      })
      .catch(() => { /* the server still refuses a locked date */ })
    return () => { live = false }
  }, [token, entry.entry_date])
  const min = lock.first_open_date && lock.first_open_date > entry.entry_date ? lock.first_open_date : entry.entry_date

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      onReversed(await reverseEntry(token, entry.id, date))
    } catch (err) {
      setError(apiErrorText(err) ?? t('entry.reverseFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={t('entry.reverseTitle')}>
      <div className={backdrop} onClick={onClose} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{t('entry.reverseTitle')}</h3>
        <p className="text-xs text-ink-3">{t('entry.reverseIntro')}</p>
        <div>
          <label htmlFor="reverse-date" className={label}>{t('entry.reverseDate')}</label>
          <input id="reverse-date" type="date" required min={min} value={date} onChange={e => setDate(e.target.value)} className={input} />
        </div>
        {lock.locked_until && lock.first_open_date && entry.entry_date <= lock.locked_until && (
          <p className="text-xs text-ink-3">{t('entry.reverseLocked', { date: formatDate(lock.locked_until), first: formatDate(lock.first_open_date) })}</p>
        )}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('editor.cancel')}</button>
          <button type="submit" disabled={saving} className={primary}>{t('entry.reverseConfirm')}</button>
        </div>
      </form>
    </Dialog>
  )
}
