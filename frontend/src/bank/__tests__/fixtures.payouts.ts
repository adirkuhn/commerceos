import type { PayoutLine, ProviderPayout, ProviderPayoutDetail } from '../types'

export function providerPayout(over: Partial<ProviderPayout> = {}): ProviderPayout {
  return {
    id: 'po-1', account_id: 'acc-s', import_id: 'imp-1', external_id: 'po_TEST1', paid_on: '2026-11-04',
    bank_transaction_id: 'tx-bank', fee_transaction_id: 'tx-fee', created_at: '2026-11-05T10:00:00Z',
    totals: { charges_minor: 10000, refunds_minor: -2000, disputes_minor: -3000, other_minor: 0, fees_minor: 1665, net_minor: 3335, lines: 3 },
    ...over,
  }
}

export function payoutLine(over: Partial<PayoutLine> = {}): PayoutLine {
  return {
    id: 'l-1', external_id: 'txn_1', kind: 'charge', occurred_on: '2026-11-01', gross_minor: 10000, fee_minor: 165, net_minor: 9835,
    payment_ref: 'pi_1', charge_ref: '', description: 'Order 1', invoice_payment_id: 'pay-1', invoice_id: 'inv-1', invoice_number: '2026-0001',
    transaction_id: null, ...over,
  }
}

export function providerPayoutDetail(lines: PayoutLine[], over: Partial<ProviderPayout> = {}): ProviderPayoutDetail {
  return { ...providerPayout(over), lines }
}
