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

// Marks a supplier's credit note: its amounts, shown as printed, are money
// back.
export function CreditNoteBadge() {
  const { t } = useTranslation('incoming')
  return (
    <span data-testid="incoming-credit-note" title={t('creditNote.hint')}
      className="inline-block px-1.5 py-0.5 rounded border border-transparent bg-success/10 text-success text-2xs font-semibold">{t('kind.credit_note')}</span>
  )
}

// Where a document stands: to fill in, or once booked how far it is paid
// (a general document is just booked); a credit note how far the supplier
// paid it back.
export function IncomingStateBadge({ doc }: { doc: Pick<IncomingDocument, 'status' | 'settlement'> & Partial<Pick<IncomingDocument, 'kind'>> }) {
  const { t } = useTranslation('incoming')
  const key = doc.status === 'draft' ? 'draft' : doc.settlement.state ?? 'booked'
  const states = doc.kind === 'credit_note' ? 'stateCredit' : 'state'
  const label = doc.status === 'draft' ? t('status.draft') : doc.settlement.state ? t(`${states}.${doc.settlement.state}`) : t('status.booked')
  return (
    <span data-testid="incoming-state" className={clsx('inline-block px-1.5 py-0.5 rounded border text-2xs font-semibold', TONE[key])}>{label}</span>
  )
}
