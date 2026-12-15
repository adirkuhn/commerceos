// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import invoicesSpec from '../../../../backend/api/invoices/openapi.yaml?raw'
import { renderAt } from '../../test/renderAt'
import type { DuplicatePair } from '../../dedupe/types'
import type { InvoiceDuplicateSummary } from '../types'

vi.mock('../api', () => ({ listInvoiceDuplicates: vi.fn(), mergeInvoices: vi.fn() }))
import * as api from '../api'
import { InvoiceDuplicates } from '../InvoiceDuplicates'

function summary(over: Partial<InvoiceDuplicateSummary>): InvoiceDuplicateSummary {
  return {
    id: 'i', number: '2026-0001', status: 'issued', external: false, credit_note: false, bill_to_name: 'Example Shop B.V.', reference: '',
    issue_date: '2026-11-02', currency: 'EUR', gross_minor: 1210, paid_minor: 0, payments: 0, sends: 1, original_name: '',
    sources: ['order'], created_at: '2026-11-02T10:00:00Z', ...over,
  }
}

const pair: DuplicatePair<InvoiceDuplicateSummary> = {
  keep: summary({ id: 'keep-1' }),
  drop: summary({ id: 'drop-1', number: '2026 0001', external: true, sends: 0, paid_minor: 1210, payments: 1, original_name: 'orig.pdf', sources: ['bookkeeping_import'] }),
  reasons: ['same_number'],
  strong: true,
}
const weak: DuplicatePair<InvoiceDuplicateSummary> = {
  keep: summary({ id: 'x' }), drop: summary({ id: 'y', number: '', status: 'draft', sources: ['manual'] }), reasons: ['same_amount'], strong: false,
}

beforeEach(() => vi.clearAllMocks())

describe('InvoiceDuplicates', () => {
  it('shows the pairs side by side with why, and merges after the confirm', async () => {
    vi.mocked(api.listInvoiceDuplicates).mockResolvedValue([pair, weak])
    vi.mocked(api.mergeInvoices).mockResolvedValue({} as never)
    const onMerged = vi.fn()
    renderAt(<InvoiceDuplicates token="t" onMerged={onMerged} />, '/invoices')

    expect(await screen.findByText('Possible duplicates (2)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    const [row, weakRow] = screen.getAllByTestId('duplicate-pair')
    expect(within(row).getByText('Same number')).toBeInTheDocument()
    expect(within(row).getByText('Status').closest('tr')).toHaveTextContent('Issued here')
    expect(within(row).getByText('Status').closest('tr')).toHaveTextContent('Recorded from elsewhere')
    expect(within(row).getByText('Paid').closest('tr')).toHaveTextContent('1 payment, €12.10')
    expect(within(row).getByText('Came from').closest('tr')).toHaveTextContent('Bookkeeping import')
    expect(within(row).getByText('Original').closest('tr')).toHaveTextContent('orig.pdf')
    expect(within(weakRow).getByText('Only the customer, total and date match: check before merging.')).toBeInTheDocument()

    await userEvent.click(within(row).getByRole('button', { name: 'Merge' }))
    expect(api.mergeInvoices).not.toHaveBeenCalled()
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    await waitFor(() => expect(api.mergeInvoices).toHaveBeenCalledWith('t', 'keep-1', 'drop-1'))
    expect(onMerged).toHaveBeenCalledWith('keep-1', 'drop-1')
  })

  it('on an invoice, shows only its own pairs', async () => {
    vi.mocked(api.listInvoiceDuplicates).mockResolvedValue([pair, weak])
    renderAt(<InvoiceDuplicates token="t" only="drop-1" onMerged={vi.fn()} />, '/invoices/drop-1')
    expect(await screen.findByText('Possible duplicates (1)')).toBeInTheDocument()
  })

  it('shows nothing without pairs', async () => {
    vi.mocked(api.listInvoiceDuplicates).mockResolvedValue([])
    renderAt(<InvoiceDuplicates token="t" onMerged={vi.fn()} />, '/invoices')
    await waitFor(() => expect(api.listInvoiceDuplicates).toHaveBeenCalled())
    expect(screen.queryByText(/Possible duplicates/)).not.toBeInTheDocument()
  })

  it('the summary type has exactly the fields the spec requires', () => {
    const fields: Record<keyof InvoiceDuplicateSummary, boolean> = {
      id: true, number: true, status: true, external: true, credit_note: true, customer_id: false, bill_to_name: true, reference: true,
      issue_date: false, currency: true, gross_minor: true, paid_minor: true, payments: true, sends: true, sales_order_id: false,
      original_name: true, sources: true, created_at: true,
    }
    const block = invoicesSpec.replace(/\r\n/g, '\n').split('\n    InvoiceDuplicateSummary:\n')[1] ?? ''
    const required = (/\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)?.[1] ?? '').split(',').map(s => s.trim()).sort()
    expect(Object.entries(fields).filter(([, r]) => r).map(([k]) => k).sort()).toEqual(required)
  })
})
