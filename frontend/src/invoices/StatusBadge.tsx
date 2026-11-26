import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import type { Invoice } from './types'

// Draft, issued, or overdue (issued and past its due date).
export function StatusBadge({ invoice }: { invoice: Pick<Invoice, 'status' | 'overdue'> }) {
  const { t } = useTranslation('invoices')
  const key = invoice.overdue ? 'overdue' : invoice.status
  return (
    <span className={clsx('inline-block rounded-full px-2 py-0.5 text-2xs font-medium', {
      'bg-sunken text-ink-3 border border-line': key === 'draft',
      'bg-accent/10 text-accent': key === 'issued',
      'bg-danger/10 text-danger': key === 'overdue',
    })}>
      {t(`status.${key}`)}
    </span>
  )
}
