import { EntityLink } from '../entities/EntityLink'
import { Loader2, ScanText, TriangleAlert, UserCheck, UserPlus } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { sourcesOf } from './reading'
import { RemarkIcon } from './Remarks'
import type { IncomingReading, SupplierSuggestion } from './types'

interface Props {
  reading: IncomingReading
  /** The draft has a supplier: the sender read is not offered as a new one. */
  hasSupplier: boolean
  /** What the lines come to now, to compare with the total on the file. */
  grossMinor: number | null
  currency: string
  draft: boolean
  busy: boolean
  onMakeSupplier: () => void
  /**
   * Suppliers here with the sender's name, nothing else telling them
   * apart: offered next to making a new one, used only on the user's click.
   */
  suggestions?: SupplierSuggestion[]
  onUseSupplier?: (supplierId: string) => void
}

// What reading the document's file did: still reading, what it filled in
// and from what, what could not be read, and the sender it found when
// none of the shop's suppliers is it.
export function IncomingReadingPanel({ reading, hasSupplier, grossMinor, currency, draft, busy, onMakeSupplier, suggestions = [], onUseSupplier }: Props) {
  const { t, i18n } = useTranslation('incoming')
  const filled = Object.keys(reading.marks).length
  const source = new Intl.ListFormat(i18n.language, { type: 'conjunction' }).format(sourcesOf(reading).map(s => t(`reading.source.${s}`)))
  const sender = reading.supplier
  const facts = [sender.vat_number, sender.kvk && `KvK ${sender.kvk}`, sender.iban, sender.city].filter(Boolean).join(' · ')
  const totalDiffers = reading.status === 'done' && reading.read_total_minor != null && grossMinor != null && grossMinor !== reading.read_total_minor
  return (
    <section aria-label={t('reading.title')} data-testid="incoming-reading" className="px-5 py-2 border-b border-line text-xs text-ink-2 space-y-1.5">
      <div className="flex flex-wrap items-center gap-2" role="status" aria-live="polite">
        {reading.status === 'pending' && (
          <><Loader2 size={13} className="animate-spin text-accent" aria-hidden /> <span>{t('reading.pending')}</span></>
        )}
        {reading.status === 'done' && (
          <>
            <ScanText size={13} className="text-accent" aria-hidden />
            <span>{filled > 0 ? t('reading.done', { count: filled, source }) : t('reading.nothingNew')}</span>
            {filled > 0 && (
              <span className="flex flex-wrap items-center gap-2 text-2xs text-ink-4">
                {(['read', 'unsure', 'memory'] as const).filter(m => Object.values(reading.marks).includes(m)).map(m => (
                  <span key={m} className="inline-flex items-center gap-0.5"><RemarkIcon kind={m} /> {t(`reading.legend.${m}`)}</span>
                ))}
              </span>
            )}
          </>
        )}
        {(reading.status === 'failed' || reading.status === 'unreadable') && (
          <><TriangleAlert size={13} className="text-warning" aria-hidden /> <span>{t(`reading.error.${reading.error_code || 'NOTHING_READ'}`, { defaultValue: t('reading.error.NOTHING_READ') })}</span></>
        )}
      </div>
      {draft && reading.line_choice && (
        <p className="flex items-center gap-1 text-warning" data-testid="incoming-reading-choice">
          <TriangleAlert size={12} aria-hidden /> {t('reading.choice.notice')}
        </p>
      )}
      {totalDiffers && (
        <p className="flex items-center gap-1 text-warning" data-testid="incoming-reading-total">
          <TriangleAlert size={12} aria-hidden />
          {t('reading.totalDiffers')} <Money minor={reading.read_total_minor ?? 0} currency={currency} />
        </p>
      )}
      {reading.memory_document_id && reading.marks.line_categories === 'memory' && (
        <p className="text-ink-3">
          {t('reading.fromEarlier')}{' '}
          <EntityLink type="incoming" id={reading.memory_document_id} className="text-accent hover:underline">{t('reading.earlierDocument')}</EntityLink>
        </p>
      )}
      {draft && !hasSupplier && reading.status === 'done' && sender.name && (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-line bg-raised px-3 py-2" data-testid="incoming-reading-sender">
          <span className="text-ink-3">{t('reading.sender')}</span>
          <span className="font-medium text-ink">{sender.name}</span>
          {facts && <span className="text-ink-4">{facts}</span>}
          <button type="button" onClick={onMakeSupplier} disabled={busy} className="ml-auto flex items-center gap-1 text-accent hover:underline disabled:opacity-50">
            <UserPlus size={12} /> {t('reading.makeSupplier')}
          </button>
          {suggestions.map(s => (
            <p key={s.id} className="basis-full flex flex-wrap items-center gap-2 text-ink-3" data-testid="incoming-reading-suggestion">
              <span>
                <SameName text={t('reading.sameName', { name: NAME })}>
                  <EntityLink type="supplier" id={s.id} className="font-medium text-ink hover:underline">{s.name}</EntityLink>
                </SameName>
              </span>
              <button type="button" onClick={() => onUseSupplier?.(s.id)} disabled={busy} className="ml-auto flex items-center gap-1 text-accent hover:underline disabled:opacity-50">
                <UserCheck size={12} /> {t('reading.useSupplier', { name: s.name })}
              </button>
            </p>
          ))}
        </div>
      )}
    </section>
  )
}

// NAME stands for the supplier's name in its sentence, where SameName puts
// the link to it: the sentence stays whole for the translation.
const NAME = '\u0000'

function SameName({ text, children }: { text: string, children: ReactNode }) {
  const [before, after = ''] = text.split(NAME)
  return <>{before}{children}{after}</>
}
