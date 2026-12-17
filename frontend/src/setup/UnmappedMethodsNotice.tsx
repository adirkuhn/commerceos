import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { CreditCard } from 'lucide-react'
import { SETUP_PATHS } from './steps'

// Today's notice of a payment method used in the last 30 days that has no
// place for its money yet (#118): its orders' invoices get no payment
// recorded. Shown on its own once the checklist that names it is hidden or
// complete; gone once every recent code is mapped or not paid at checkout.
export function UnmappedMethodsNotice() {
  const { t } = useTranslation('setup')
  return (
    <div role="status" className="flex flex-wrap items-center gap-3 px-4 py-2.5 rounded-lg border border-line bg-warning/10 text-sm text-ink">
      <CreditCard size={16} className="shrink-0 text-warning" aria-hidden />
      <span className="flex-1 min-w-[12rem]">{t('unmappedNotice.text')}</span>
      <Link to={SETUP_PATHS.payment_methods} className="text-xs font-semibold text-accent hover:underline">{t('unmappedNotice.action')}</Link>
    </div>
  )
}
