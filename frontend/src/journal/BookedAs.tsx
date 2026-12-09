import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { BookOpen } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { listEntries } from './api'
import type { JournalEntry, PostingSourceType } from './types'

// "Booked as": the journal entry a document is posted as, linked to it.
// Shows nothing when the shop keeps no books here (no chart, Financial
// off) or the document is not posted (yet).
export function BookedAs({ token, sourceType, sourceId, currency, version }: {
  token: string
  sourceType: PostingSourceType
  sourceId: string
  currency: string
  /** Changes when the document did, to look again. */
  version?: string
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [current, setCurrent] = useState<JournalEntry | null>(null)

  useEffect(() => {
    let live = true
    listEntries(token, { source_type: sourceType, source_id: sourceId, per_page: 20 })
      .then(p => {
        if (live) setCurrent(p.data.find(e => e.kind === 'auto' && !e.reversed_by_entry_id) ?? null)
      })
      .catch(() => { if (live) setCurrent(null) })
    return () => { live = false }
  }, [token, sourceType, sourceId, version])

  if (!current) return null
  return (
    <p className="flex items-center gap-1.5 text-xs text-ink-3" data-testid="booked-as">
      <BookOpen size={13} className="shrink-0" />
      <span>{t('bookedAs.label')}</span>
      <Link to={`/bookkeeping/entries/${encodeURIComponent(current.id)}`} className="text-accent hover:underline">
        {t('bookedAs.entry', { date: formatDate(current.entry_date) })}
      </Link>
      <span className="tabular-nums text-ink-4"><Money minor={current.total_minor} currency={currency} static /></span>
      {current.corrects_vat_period && (
        <span className="text-warning" data-testid="booked-as-correction">
          {t('bookedAs.correction', {
            from: formatDate(current.corrects_vat_period.start_date), to: formatDate(current.corrects_vat_period.end_date),
          })}
        </span>
      )}
    </p>
  )
}
