import { Info, Zap } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { IncomingReading, LineOrigin, MatchedDetail, ReadingField, ReadingMark, ReadSupplier } from './types'

// The small icons after a label or on a line that say where a filled-in
// value came from, and why. Their text is the tooltip and what a screen
// reader says; they sit next to a label, never inside it, so they are no
// part of a field's name.

type RemarkKind = ReadingMark | 'why'

const COLOR: Record<RemarkKind, string> = { read: 'text-accent', unsure: 'text-warning', memory: 'text-ink-4', why: 'text-ink-4' }

/** A remark's icon alone, for a legend. */
export function RemarkIcon({ kind }: { kind: RemarkKind }) {
  return kind === 'why'
    ? <Info size={12} className={COLOR[kind]} aria-hidden />
    : <Zap size={12} fill="currentColor" strokeWidth={1.25} className={COLOR[kind]} aria-hidden />
}

/** One remark; a link when it is about another document. */
export function Remark({ kind, text, to }: { kind: RemarkKind; text: string; to?: string }) {
  const icon = <RemarkIcon kind={kind} />
  if (to) return <Link to={to} aria-label={text} title={text} data-mark={kind} className="inline-flex shrink-0 rounded hover:opacity-70">{icon}</Link>
  return <span role="img" aria-label={text} title={text} data-mark={kind} className="inline-flex shrink-0">{icon}</span>
}

function useRemarkTexts() {
  const { t, i18n } = useTranslation('incoming')
  const list = (items: string[]) => new Intl.ListFormat(i18n.language, { type: 'conjunction' }).format(items)
  return {
    /** Read from the file, and by what when known. */
    filled(mark: 'read' | 'unsure', source?: LineOrigin['source']): string {
      if (!source) return t(`reading.remark.${mark}`)
      return t(`reading.remark.${mark}By`, { source: t(`reading.by.${source}`) })
    },
    memory: (from: 'memory' | 'paymentTerm' | 'defaultCategory') => t(`reading.remark.${from}`),
    details: (matched: MatchedDetail[], s: ReadSupplier) => list(matched.map(d => {
      const value = detailValue(d, s)
      return value ? `${t(`reading.matched.${d}`)} '${value}'` : t(`reading.matched.${d}`)
    })),
    words: (words: string[]) => list(words.map(w => `'${w}'`)),
    t,
  }
}

function detailValue(d: MatchedDetail, s: ReadSupplier): string | undefined {
  switch (d) {
    case 'email_domain': return s.email || s.website
    case 'address': return s.address1
    default: return s[d]
  }
}

/** The remarks of a field the reading filled in; none without a mark. */
export function FieldRemarks({ reading, field, mark }: { reading?: IncomingReading | null; field: ReadingField; mark: ReadingMark | null }) {
  const texts = useRemarkTexts()
  if (!mark) return null
  const origin = reading?.marks[field] === mark ? reading.origins[field] : undefined
  if (mark === 'memory') return <Remark kind="memory" text={texts.memory(field === 'due_date' ? 'paymentTerm' : 'memory')} />

  let why = ''
  switch (origin?.reason) {
    case 'supplier_match':
      if (origin.matched.length > 0) why = texts.t('reading.why.supplier_match', { details: texts.details(origin.matched, reading?.supplier ?? {}) })
      break
    case 'words':
      why = texts.t('reading.why.words', { words: texts.words(origin.words) })
      break
    case 'totals': case 'header': case 'receipt': case 'vat_summary':
      why = texts.t(`reading.why.${origin.reason}`)
      break
  }
  return (
    <>
      <Remark kind={mark} text={texts.filled(mark, origin?.source)} />
      {why && <Remark kind="why" text={why} />}
    </>
  )
}

/** What read a line. */
export function LineRemark({ origin, unsure }: { origin: LineOrigin; unsure: boolean }) {
  const texts = useRemarkTexts()
  if (!origin.source) return null
  const mark = unsure ? 'unsure' : 'read'
  return <Remark kind={mark} text={texts.filled(mark, origin.source)} />
}

/** Where a line's category or VAT code came from, linked to the earlier document. */
export function LineMemoryRemark({ from, documentId }: { from: LineOrigin['vat']; documentId?: string | null }) {
  const texts = useRemarkTexts()
  if (!from) return null
  if (from === 'supplier') return <Remark kind="memory" text={texts.memory('defaultCategory')} />
  return <Remark kind="memory" text={texts.memory('memory')} to={documentId ? `/incoming/${encodeURIComponent(documentId)}` : undefined} />
}

/** A field's label with its remarks after it. */
export function FieldLabel({ text, htmlFor, title, children }: { text: string; htmlFor?: string; title?: string; children?: ReactNode }) {
  const Tag = htmlFor ? 'label' : 'span'
  return (
    <div className="flex items-center gap-1 mb-0.5">
      <Tag htmlFor={htmlFor} title={title} className="text-2xs font-medium text-ink-4">{text}</Tag>
      {children}
    </div>
  )
}

/** The ring an input gets while its value is one to check. */
export function unsureRing(mark: ReadingMark | null): string {
  return mark === 'unsure' ? ' ring-1 ring-warning' : ''
}
