import type { IncomingDocument } from '../types'

export function incomingDoc(over: Partial<IncomingDocument> = {}): IncomingDocument {
  return {
    id: 'doc-1', kind: 'purchase_invoice', status: 'draft', supplier_id: 'sup-1', supplier_name: 'Beispiel GmbH',
    reference: 'F-2026-17', corrects_reference: '', document_date: '2026-03-01', due_date: '2026-03-15', currency: 'EUR', prices_include_tax: false, notes: '',
    purchase_order_id: null,
    lines: [{ id: 'l1', description: 'Paper', quantity_milli: 2000, unit_price_minor: 1000, unit_price: '10.00', vat_code_id: 'p21', vat_rate_basis_points: 2100, ledger_account_id: null, amount_minor: 2000 }],
    totals: { net_minor: 2000, vat_minor: 420, gross_minor: 2420, by_rate: [{ rate_basis_points: 2100, net_minor: 2000, vat_minor: 420 }] },
    settlement: { paid_minor: 0, balance_minor: 2420 },
    payments: [], attachments: [{ id: 'a1', file_name: 'scan.pdf', content_type: 'application/pdf', size_bytes: 9, from_purchase_order: false, created_at: '2026-03-01T10:00:00Z' }],
    possible_duplicate: false, created_at: '2026-03-01T10:00:00Z', updated_at: '2026-03-01T10:00:00Z',
    ...over,
  }
}
