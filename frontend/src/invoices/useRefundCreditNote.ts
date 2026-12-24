import { useNavigate } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { entityPath } from '../entities/entityTypes'
import { makeRefundCreditNote } from './api'
import { useOrderInvoice } from './OrderInvoiceButton'

/**
 * "Make credit note" on a sales order's refunds (#295): whether the order's
 * invoice is issued (a refund not in it is then a credit note's), and make,
 * which makes the draft credit note of a refund and opens it to be checked.
 * make is undefined with Invoices off or while the invoice loads.
 */
export function useRefundCreditNote(salesOrderId: string) {
  const { invoice } = useOrderInvoice(salesOrderId)
  const { token } = useAuth()
  const navigate = useNavigate()
  const invoiceIssued = !!invoice && invoice.status === 'issued' && !invoice.credits_invoice_id
  async function make(refundId: string) {
    const note = await makeRefundCreditNote(token ?? '', refundId)
    navigate(entityPath('invoice', note.id))
  }
  return { invoiceIssued, make: invoice === undefined ? undefined : make }
}
