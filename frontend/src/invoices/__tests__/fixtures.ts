import type { Invoice, InvoicePage } from '../types'

export function invoice(over: Partial<Invoice> = {}): Invoice {
  return {
    id: 'inv-1', number: '', status: 'draft', external: false, file_name: null, overdue: false, credits_invoice_id: null, credits_invoice_number: '', payments: [], credit_notes: [], settlement: null, customer_id: null, sales_order_id: null,
    bill_to: { name: 'Jan Voorbeeld', attention: '', address_1: 'Hoofdstraat 1', address_2: '', postcode: '1234 AB', city: 'Utrecht', country: 'NL', email: '', vat_number: '' },
    reference: '', currency: 'EUR', prices_include_tax: false, language: 'en', issue_date: null, due_date: null, payment_term_days: 14, notes: '', layout_id: null,
    lines: [{ id: 'l1', description: 'Coffee beans', quantity_milli: 2000, unit_price_minor: 1250, vat_code_id: 'v9', vat_rate_basis_points: 900, product_id: null, sku_id: null, ledger_account_id: null, amount_minor: 2500 }],
    totals: { net_minor: 2500, vat_minor: 225, gross_minor: 2725, by_rate: [{ rate_basis_points: 900, net_minor: 2500, vat_minor: 225 }] },
    created_at: '2026-11-26T10:00:00Z', updated_at: '2026-11-26T10:00:00Z',
    ...over,
  }
}

export const issued = () => invoice({
  number: '2026-0001', status: 'issued', issue_date: '2026-11-01', due_date: '2026-11-15',
  settlement: { credited_minor: 0, paid_minor: 0, balance_minor: 2725, state: 'open' },
})

export const creditNote = () => invoice({
  id: 'cn-1', number: '2026-0002', status: 'issued', issue_date: '2026-11-20', due_date: '2026-11-20', payment_term_days: 0,
  credits_invoice_id: 'inv-1', credits_invoice_number: '2026-0001',
  lines: [{ id: 'l2', description: 'Coffee beans', quantity_milli: -2000, unit_price_minor: 1250, vat_code_id: 'v9', vat_rate_basis_points: 900, product_id: null, sku_id: null, ledger_account_id: null, amount_minor: -2500 }],
  totals: { net_minor: -2500, vat_minor: -225, gross_minor: -2725, by_rate: [{ rate_basis_points: 900, net_minor: -2500, vat_minor: -225 }] },
})

/** A list response holding list, of total matches in all. */
export const page = (list: Invoice[], total = list.length): InvoicePage => ({ data: list, meta: { total, page: 1, per_page: 50 } })
