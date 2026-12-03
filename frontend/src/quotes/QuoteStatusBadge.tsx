import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import type { QuoteStatus } from './types'

const tone: Record<QuoteStatus, string> = {
  draft: 'bg-fill text-ink-3',
  final: 'bg-fill text-ink-2',
  sent: 'bg-success/10 text-success',
  accepted: 'bg-success/15 text-success',
  rejected: 'bg-danger/10 text-danger',
  expired: 'bg-warning/15 text-warning',
}

/** Where a quote stands, as a small label. */
export function QuoteStatusBadge({ status, title, className }: { status: QuoteStatus; title?: string; className?: string }) {
  const { t } = useTranslation('quotes')
  return (
    <span title={title} data-testid="quote-status"
      className={clsx('inline-block px-1.5 py-0.5 rounded font-sans text-2xs font-semibold', tone[status], className)}>
      {t(`status.${status}`)}
    </span>
  )
}
