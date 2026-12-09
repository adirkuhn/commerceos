import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import type { Invoice } from './types'

type BadgeKey = 'draft' | 'issued' | 'open' | 'overdue' | 'paid' | 'refund_due' | 'creditNote' | 'creditNoteDraft'

function badgeKey(inv: Pick<Invoice, 'status' | 'settlement' | 'credits_invoice_id'>): BadgeKey {
  if (inv.credits_invoice_id) return inv.status === 'draft' ? 'creditNoteDraft' : 'creditNote'
  if (inv.status === 'draft') return 'draft'
  return inv.settlement?.state ?? 'issued'
}

// Where an invoice is: a draft, or how far it is paid; credit notes say so.
export function StatusBadge({ invoice }: { invoice: Pick<Invoice, 'status' | 'settlement' | 'credits_invoice_id'> }) {
  const { t } = useTranslation('invoices')
  const key = badgeKey(invoice)
  return (
    <span className={clsx('inline-block rounded-full px-2 py-0.5 text-2xs font-medium whitespace-nowrap', {
      'bg-sunken text-ink-3 border border-line': key === 'draft' || key === 'creditNoteDraft',
      'bg-accent/10 text-accent': key === 'issued' || key === 'open',
      'bg-danger/10 text-danger': key === 'overdue',
      'bg-success/10 text-success': key === 'paid',
      'bg-warning/10 text-warning': key === 'refund_due',
      'bg-sunken text-ink-2 border border-line': key === 'creditNote',
    })}>
      {t(`status.${key}`)}
    </span>
  )
}
