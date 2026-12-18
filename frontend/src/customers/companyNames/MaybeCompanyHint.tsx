import { useState } from 'react'
import { Building2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import type { Customer } from '../types'
import type { SalesOrder } from '../../oms/types'

// What making a customer a company also sets: the company name and VAT
// number an order suggested (see businessSuggestion).
export interface CompanyFields {
  company_name?: string
  vat_number?: string
}

export interface BusinessSuggestion {
  orderNumber: string
  company: string
  vatNumber: string
}

// businessSuggestion is the newest of orders (newest first) billed to a
// company with a VAT number: a sign the buyer is that company. Only a
// suggestion: a company alone may be a private buyer's employer, and the
// import never makes a customer a company.
export function businessSuggestion(orders: SalesOrder[]): BusinessSuggestion | null {
  for (const o of orders) {
    const company = o.billing?.company?.trim() ?? ''
    const vatNumber = o.billing?.vat_number?.trim() ?? ''
    if (company && vatNumber) return { orderNumber: o.number || o.external_order_id, company, vatNumber }
  }
  return null
}

// MaybeCompanyHint marks a private customer that may be a company: one of
// its orders was billed to a company with a VAT number, or it has a
// company name (one the webshop import or the repair took from its billing
// company; it may be an employer's). The import never decides; the shop
// does, with "Make it a company", which from an order's suggestion also
// takes that order's company name and VAT number (a VAT number the
// customer has is kept).
export function MaybeCompanyHint({ customer, orders = [], onMakeCompany }: {
  customer: Customer
  // The customer's orders, newest first.
  orders?: SalesOrder[]
  onMakeCompany: (fields: CompanyFields) => Promise<unknown>
}) {
  const { t } = useTranslation('customers')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const company = customer.company_name?.trim()
  const suggestion = businessSuggestion(orders)
  if (customer.customer_type === 'company' || (!company && !suggestion)) return null

  function fields(): CompanyFields {
    if (!suggestion) return {}
    if (customer.vat_number?.trim()) return { company_name: company || suggestion.company }
    return { company_name: suggestion.company, vat_number: suggestion.vatNumber }
  }

  async function makeCompany() {
    setBusy(true)
    setError('')
    try {
      await onMakeCompany(fields())
    } catch (e) {
      setError(apiErrorText(e) ?? t('companyNames.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mt-1 flex flex-wrap items-center gap-2 text-2xs text-ink-4">
      <Building2 size={11} className="text-warning" />
      <span>{suggestion
        ? t('companyNames.orderSuggestsCompany', { number: suggestion.orderNumber, company: suggestion.company, vatNumber: suggestion.vatNumber })
        : t('companyNames.maybeCompany', { company })}</span>
      <button type="button" disabled={busy} onClick={makeCompany} className="text-accent hover:underline disabled:opacity-50">
        {t('companyNames.makeCompany')}
      </button>
      {error && <span role="alert" className="text-danger">{error}</span>}
    </div>
  )
}
