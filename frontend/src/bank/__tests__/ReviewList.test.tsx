// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { ReviewList } from '../ReviewList'
import { MATCH_KIND, type BankTransaction, type MatchProposal } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../invoices/api', () => ({ getInvoice: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../incoming/api', () => ({
  getIncoming: vi.fn().mockResolvedValue({ id: 'doc-INV-77', kind: 'purchase_invoice', status: 'booked', reference: 'INV-77', currency: 'EUR',
    supplier_name: 'Example Supplies B.V.', totals: { gross_minor: 4200 }, settlement: { state: 'open' } }),
  fetchIncomingThumbnail: vi.fn().mockResolvedValue(null),
}))
vi.mock('../api', () => ({
  listProposals: vi.fn(),
  confirmProposal: vi.fn(),
  confirmProposals: vi.fn(),
  rejectProposal: vi.fn(),
}))
import { listProposals } from '../api'

const tx: BankTransaction = {
  id: 'tx-1', account_id: 'acc-1', booking_date: '2026-12-10', value_date: null, amount_minor: 4200, currency: 'EUR',
  counterparty_name: 'Jane Doe', counterparty_iban: '', description: 'Invoice 2026-0001', bank_reference: '', source: 'manual',
  import_id: null, payout_of: null, linked_minor: 0, state: 'unmatched', created_at: '2026-12-10T00:00:00Z',
} as BankTransaction

function proposal(kind: MatchProposal['kind'], label: string): MatchProposal {
  return { id: `p-${label}`, transaction: tx, kind, document_id: `doc-${label}`, label, party_name: 'Jane Doe', reasons: ['amount'], created_at: '' }
}

function show(items: MatchProposal[]) {
  vi.mocked(listProposals).mockResolvedValue({ data: items, meta: { total: items.length, page: 1, per_page: 50 } } as never)
  renderAt(<ReviewList token="tok" accountId="acc-1" reload={0} onChanged={vi.fn()} onOpen={vi.fn()} />, '/')
}

describe('ReviewList', () => {
  it('a proposed invoice links to the invoice with its hover card', async () => {
    show([proposal(MATCH_KIND.invoice, '2026-0001')])

    const link = await screen.findByRole('link', { name: '2026-0001' })
    expect(link).toHaveAttribute('href', '/invoices/doc-2026-0001')
    await expectHoverCard(link, '/invoices/doc-2026-0001')
  })

  it('a proposed incoming document links to the document with its hover card', async () => {
    show([proposal(MATCH_KIND.incoming, 'INV-77')])

    const link = await screen.findByRole('link', { name: 'INV-77' })
    expect(link).toHaveAttribute('href', '/incoming/doc-INV-77')
    await expectHoverCard(link, '/incoming/doc-INV-77')
  })
})
