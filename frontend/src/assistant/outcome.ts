import type { TFunction } from 'i18next'
import { customerPath, invoicePath, quotePath, salesOrderPath } from './format'
import type { AssistantProposal } from './types'

// What a confirmed proposal created or changed: the line that says so and
// where it opens. Null until it's confirmed.
export function proposalOutcome(p: AssistantProposal, t: TFunction<'assistant'>): { label: string; to: string | null } | null {
  if (p.status !== 'confirmed') return null
  const ref = p.result_ref ?? ''
  const id = p.result_id ?? ''
  const at = (path: (id: string) => string) => (id ? path(id) : null)
  switch (p.kind) {
    case 'convert_quote':
      return { label: t('proposal.createdOrder', { ref }), to: at(salesOrderPath) }
    case 'create_customer':
      return { label: t('proposal.createdCustomer', { name: p.customer?.name ?? ref }), to: at(customerPath) }
    case 'create_invoice':
      return { label: t('proposal.createdInvoice'), to: at(invoicePath) }
    case 'update_draft':
      return p.draft_update?.document === 'invoice'
        ? { label: t('proposal.updatedInvoice'), to: at(invoicePath) }
        : { label: t('proposal.updatedQuote'), to: at(quotePath) }
    default:
      return { label: t('proposal.createdQuote', { ref }), to: at(quotePath) }
  }
}
