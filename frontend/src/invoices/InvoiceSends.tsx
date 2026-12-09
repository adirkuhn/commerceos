import { DocumentSends } from '../documents/DocumentSends'
import { cancelInvoiceSend, listInvoiceSends } from './api'

// How the invoice went (or will go) to the customer: emailed, marked as
// sent, or an email planned for later that can still be cancelled.
export function InvoiceSends({ token, invoiceId, version }: { token: string; invoiceId: string; version?: string }) {
  return (
    <DocumentSends testId="invoice-sends" version={`${invoiceId}/${version ?? ''}`}
      list={() => listInvoiceSends(token, invoiceId)} cancel={id => cancelInvoiceSend(token, invoiceId, id)} />
  )
}
