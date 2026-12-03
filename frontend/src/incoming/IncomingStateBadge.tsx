import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import type { IncomingDocument } from './types'

const TONE: Record<string, string> = {
  draft: 'bg-sunken text-ink-3 border-line',
  booked: 'bg-sunken text-ink-2 border-line',
  open: 'bg-accent/10 text-accent border-transparent',
  overdue: 'bg-danger/10 text-danger border-transparent',
  partly_paid: 'bg-warning/10 text-warning border-transparent',
  paid: 'bg-success/10 text-success border-transparent',
  overpaid: 'bg-warning/10 text-warning border-transparent',
}

// Where a document stands: to fill in, or once booked how far it is paid
// (a general document is just booked).
export function IncomingStateBadge({ doc }: { doc: Pick<IncomingDocument, 'status' | 'settlement'> }) {
  const { t } = useTranslation('incoming')
  const key = doc.status === 'draft' ? 'draft' : doc.settlement.state ?? 'booked'
  const label = doc.status === 'draft' ? t('status.draft') : doc.settlement.state ? t(`state.${doc.settlement.state}`) : t('status.booked')
  return (
    <span data-testid="incoming-state" className={clsx('inline-block px-1.5 py-0.5 rounded border text-2xs font-semibold', TONE[key])}>{label}</span>
  )
}
