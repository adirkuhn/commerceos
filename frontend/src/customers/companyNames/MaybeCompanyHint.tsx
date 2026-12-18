import { useState } from 'react'
import { Building2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import type { Customer } from '../types'

// MaybeCompanyHint marks a private customer that has a company name (one
// the webshop import or the repair took from its billing company): it may
// be a company, or a buyer who gave an employer's name. The import never
// decides; the shop does, with "Make it a company".
export function MaybeCompanyHint({ customer, onMakeCompany }: {
  customer: Customer
  onMakeCompany: () => Promise<unknown>
}) {
  const { t } = useTranslation('customers')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const company = customer.company_name?.trim()
  if (customer.customer_type === 'company' || !company) return null

  async function makeCompany() {
    setBusy(true)
    setError('')
    try {
      await onMakeCompany()
    } catch (e) {
      setError(apiErrorText(e) ?? t('companyNames.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mt-1 flex flex-wrap items-center gap-2 text-2xs text-ink-4">
      <Building2 size={11} className="text-warning" />
      <span>{t('companyNames.maybeCompany', { company })}</span>
      <button type="button" disabled={busy} onClick={makeCompany} className="text-accent hover:underline disabled:opacity-50">
        {t('companyNames.makeCompany')}
      </button>
      {error && <span role="alert" className="text-danger">{error}</span>}
    </div>
  )
}
