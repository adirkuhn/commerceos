import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

// Invoices and recurring invoices, side by side above their lists.
export function InvoiceTabs({ current }: { current: 'invoices' | 'recurring' }) {
  const { t } = useTranslation('invoices')
  const tab = (active: boolean) => clsx('px-3 py-2 text-xs font-semibold border-b-2 -mb-px', active ? 'border-accent text-accent' : 'border-transparent text-ink-3 hover:text-ink')
  return (
    <nav aria-label={t('recurring.tabs')} className="flex gap-2 px-5 border-b border-line bg-sunken shrink-0">
      <Link to="/invoices" aria-current={current === 'invoices' ? 'page' : undefined} className={tab(current === 'invoices')}>{t('recurring.tabInvoices')}</Link>
      <Link to="/invoices/recurring" aria-current={current === 'recurring' ? 'page' : undefined} className={tab(current === 'recurring')}>{t('recurring.tabRecurring')}</Link>
    </nav>
  )
}
