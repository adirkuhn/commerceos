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

// On a sales order (with Invoices on): its invoice, or a button that makes
// one from the order.
export function OrderInvoiceButton({ salesOrderId }: { salesOrderId: string }) {
  const { isOn } = useModules()
  if (!isOn('invoices')) return null
  return <OrderInvoice salesOrderId={salesOrderId} />
}

function OrderInvoice({ salesOrderId }: { salesOrderId: string }) {
  const { t } = useTranslation('invoices')
  const { token } = useAuth()
  const navigate = useNavigate()
  const [invoice, setInvoice] = useState<Invoice | null | undefined>(undefined)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listInvoices(token ?? '', { sales_order_id: salesOrderId })
      .then(list => { if (live) setInvoice(list[0] ?? null) })
      .catch(() => { if (live) setInvoice(null) })
    return () => { live = false }
  }, [token, salesOrderId])

  if (invoice === undefined) return null
  if (invoice) {
    return (
      <EntityLink type="invoice" id={invoice.id} className={button}>
        <Receipt size={13} /> {invoice.number ? t('order.open', { number: invoice.number }) : t('order.openDraft')}
      </EntityLink>
    )
  }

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

  return (
    <>
      <button type="button" onClick={create} disabled={busy} className={button}>
        <Receipt size={13} /> {busy ? t('order.creating') : t('order.create')}
      </button>
      {error && <span role="alert" className="text-xs text-danger">{error}</span>}
    </>
  )
}
