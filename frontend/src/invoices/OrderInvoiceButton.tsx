import { useEffect, useState } from 'react'
import { Receipt } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useModules } from '../modules/ModulesProvider'
import { invoiceSalesOrder, listInvoices } from './api'
import type { Invoice } from './types'
import { EntityLink } from '../entities/EntityLink'

const button = 'flex items-center gap-1.5 h-8 px-3 whitespace-nowrap rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink transition-colors disabled:opacity-50'

// A sales order's invoice (with Invoices on): undefined while loading or
// with Invoices off, null when it has none; create makes one from the
// order and opens it.
export function useOrderInvoice(salesOrderId: string) {
  const { t } = useTranslation('invoices')
  const { isOn } = useModules()
  const on = isOn('invoices')
  const { token } = useAuth()
  const navigate = useNavigate()
  const [invoice, setInvoice] = useState<Invoice | null | undefined>(undefined)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!on) return
    let live = true
    listInvoices(token ?? '', { sales_order_id: salesOrderId })
      .then(list => { if (live) setInvoice(list[0] ?? null) })
      .catch(() => { if (live) setInvoice(null) })
    return () => { live = false }
  }, [on, token, salesOrderId])

  async function create() {
    setBusy(true)
    setError('')
    try {
      const inv = await invoiceSalesOrder(token ?? '', salesOrderId)
      navigate(`/invoices/${encodeURIComponent(inv.id)}`)
    } catch (e) {
      setError(apiErrorText(e) ?? t('order.failed'))
      setBusy(false)
    }
  }

  return { invoice: on ? invoice : undefined, busy, error, create }
}

// On a sales order that has an invoice: a link to it. (Making one is in
// the order's More menu.)
export function OrderInvoiceButton({ salesOrderId }: { salesOrderId: string }) {
  const { t } = useTranslation('invoices')
  const { invoice } = useOrderInvoice(salesOrderId)
  if (!invoice) return null
  return (
    <EntityLink type="invoice" id={invoice.id} className={button}>
      <Receipt size={13} /> {invoice.number ? t('order.open', { number: invoice.number }) : t('order.openDraft')}
    </EntityLink>
  )
}
