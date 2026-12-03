import { useTranslation } from 'react-i18next'
import type { ReadingMark } from './types'

// The mark is drawn after the label's text (CSS ::after), so it never
// becomes part of the field's accessible name; its meaning is in the
// label's title and the reading panel's legend.
const STYLE: Record<ReadingMark, string> = {
  read: 'after:text-accent after:bg-accent/10',
  unsure: 'after:text-warning after:bg-warning/15',
  memory: 'after:text-ink-3 after:bg-sunken',
}

/** A field's label text, marked when the reader filled the field in. */
export function FieldLabel({ text, mark, className, title }: { text: string; mark: ReadingMark | null; className?: string; title?: string }) {
  const { t } = useTranslation('incoming')
  if (!mark) return <span className={className} title={title}>{text}</span>
  return (
    <span className={`${className ?? ''} after:ml-1 after:rounded after:px-1 after:py-px after:text-[10px] after:font-medium after:content-[attr(data-mark-text)] ${STYLE[mark]}`}
      data-mark={mark} data-mark-text={t(`reading.mark.${mark}`)} title={[title, t(`reading.markHint.${mark}`)].filter(Boolean).join(' · ')}>
      {text}
    </span>
  )
}

/** The ring an input gets while its value is one to check. */
export function unsureRing(mark: ReadingMark | null): string {
  return mark === 'unsure' ? ' ring-1 ring-warning' : ''
}
