// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { entry, ledger } from './fixtures'

vi.mock('../../fixedassets/api', () => ({ getAsset: vi.fn(async () => ({ id: 'a-1', name: 'Delivery van', purchase_date: '2026-03-15', cost_minor: 1000000, book_value_minor: 775000 })) }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ default_currency: 'EUR' })) }))
vi.mock('../../bank/api', () => ({ getTransaction: vi.fn(() => new Promise(() => {})), getAccount: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../api', () => ({ listEntries: vi.fn(), getPeriodLock: vi.fn(async () => ({})) }))
vi.mock('../posting', async importOriginal => ({
  ...await importOriginal<object>(),
  getPostingStatus: vi.fn(), listPostingProblems: vi.fn(), retryPostingProblem: vi.fn(), requestPostingCatchUp: vi.fn(),
}))
import * as api from '../api'
import * as posting from '../posting'
import { BookedAs } from '../BookedAs'
import { JournalList } from '../JournalList'
import { PostingPanel } from '../PostingPanel'
import type { PostingProblem } from '../types'
import { CodedApiError } from '../../api/codedApiError'

const problem = (over: Partial<PostingProblem> = {}): PostingProblem => ({
  id: 'p1', source_type: 'bank_transaction', source_id: 'tx1', parent_id: 'acc1', label: 'Jan Voorbeeld',
  code: 'POSTING_EXCHANGE_RATE_MISSING', attempts: 2, first_seen_at: '2026-05-04T09:00:00Z', last_seen_at: '2026-05-06T09:00:00Z', ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(posting.getPostingStatus).mockResolvedValue({ ledger: true, problems: 0 })
  vi.mocked(posting.listPostingProblems).mockResolvedValue([])
  vi.mocked(api.listEntries).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } })
})

describe('PostingPanel', () => {
  it('shows nothing when all is well', async () => {
    const { container } = renderAt(<PostingPanel token="t" canPost />, '/bookkeeping')
    await waitFor(() => expect(posting.listPostingProblems).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('shows the card of the bank transaction a problem is about', async () => {
    vi.mocked(posting.listPostingProblems).mockResolvedValue([problem()])
    renderAt(<PostingPanel token="t" canPost />, '/bookkeeping')
    await expectHoverCard(await screen.findByRole('link', { name: 'Jan Voorbeeld' }), '/bank/transactions/tx1')
  })

  it('shows the card of the asset a problem is about', async () => {
    vi.mocked(posting.listPostingProblems).mockResolvedValue([problem({ source_type: 'fixed_asset', source_id: 'a-1', parent_id: null, label: 'Delivery van' })])
    renderAt(<PostingPanel token="t" canPost />, '/bookkeeping')
    await expectHoverCard(await screen.findByRole('link', { name: 'Delivery van' }), '/assets/a-1')
  })

  it('lists what could not be posted, with a way to each document, and tries again', async () => {
    vi.mocked(posting.listPostingProblems).mockResolvedValue([
      problem(),
      problem({ id: 'p2', source_type: 'invoice_payment', source_id: 'pay1', parent_id: 'inv1', label: '2026-0007', code: 'SOMETHING_NEW', attempts: 1 }),
    ])
    renderAt(<PostingPanel token="t" canPost />, '/bookkeeping')
    const list = await screen.findByRole('region', { name: 'Needs attention' })
    expect(within(list).getByText('Needs attention (2 documents)')).toBeInTheDocument()
    expect(within(list).getByRole('link', { name: 'Jan Voorbeeld' })).toHaveAttribute('href', '/bank/acc1?tx=tx1')
    expect(within(list).getByRole('link', { name: '2026-0007' })).toHaveAttribute('href', '/invoices/inv1')
    expect(within(list).getByText(/another currency than your shop's/)).toBeInTheDocument()
    expect(within(list).getByText('SOMETHING_NEW')).toBeInTheDocument()

    vi.mocked(posting.retryPostingProblem).mockResolvedValue(problem({ attempts: 3 }))
    await userEvent.click(within(list).getByRole('button', { name: 'Try Jan Voorbeeld again' }))
    expect(posting.retryPostingProblem).toHaveBeenCalledWith('t', 'p1')
    expect(await screen.findByRole('alert')).toHaveTextContent('Jan Voorbeeld still cannot be posted.')

    vi.mocked(posting.listPostingProblems).mockResolvedValue([])
    vi.mocked(posting.retryPostingProblem).mockResolvedValue(null)
    await userEvent.click(within(list).getByRole('button', { name: 'Try 2026-0007 again' }))
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Needs attention' })).not.toBeInTheDocument())
  })

  it('has no Try again for read-only users', async () => {
    vi.mocked(posting.listPostingProblems).mockResolvedValue([problem()])
    renderAt(<PostingPanel token="t" canPost={false} />, '/bookkeeping')
    await screen.findByRole('region', { name: 'Needs attention' })
    expect(screen.queryByRole('button', { name: /again/ })).not.toBeInTheDocument()
  })
})

describe('JournalList catch-up', () => {
  it('asks for missing documents to be posted', async () => {
    vi.mocked(posting.requestPostingCatchUp).mockResolvedValue()
    renderAt(<JournalList token="t" accounts={ledger} currency="EUR" canPost onOpen={vi.fn()} />, '/bookkeeping')
    await userEvent.click(await screen.findByRole('button', { name: 'Post missing documents' }))
    expect(posting.requestPostingCatchUp).toHaveBeenCalledWith('t', false)
    expect(await screen.findByRole('status')).toHaveTextContent('Posting in the background.')
    expect(screen.getByRole('button', { name: 'Post missing documents' })).toBeDisabled()
  })

  it('can look at every document again', async () => {
    vi.mocked(posting.requestPostingCatchUp).mockResolvedValue()
    renderAt(<JournalList token="t" accounts={ledger} currency="EUR" canPost onOpen={vi.fn()} />, '/bookkeeping')
    await userEvent.click(await screen.findByRole('button', { name: 'Check all documents' }))
    expect(posting.requestPostingCatchUp).toHaveBeenCalledWith('t', true)
    expect(await screen.findByRole('status')).toHaveTextContent('Posting in the background.')
  })

  it('says why it could not start', async () => {
    vi.mocked(posting.requestPostingCatchUp).mockRejectedValue(new CodedApiError('CHART_NOT_SET_UP', 'set up the chart of accounts first'))
    renderAt(<JournalList token="t" accounts={ledger} currency="EUR" canPost onOpen={vi.fn()} />, '/bookkeeping')
    await userEvent.click(await screen.findByRole('button', { name: 'Post missing documents' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Post missing documents' })).toBeEnabled()
  })

  it('is not offered to read-only users', async () => {
    renderAt(<JournalList token="t" accounts={ledger} currency="EUR" canPost={false} onOpen={vi.fn()} />, '/bookkeeping')
    await waitFor(() => expect(api.listEntries).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: 'Post missing documents' })).not.toBeInTheDocument()
  })
})

describe('BookedAs', () => {
  it('shows the card of the entry a document is booked as', async () => {
    vi.mocked(api.listEntries).mockResolvedValue({ data: [entry({ id: 'e-9', kind: 'auto' })], meta: { total: 1, page: 1, per_page: 20 } })
    renderAt(<BookedAs token="t" sourceType="sales_invoice" sourceId="inv1" currency="EUR" />, '/invoices')
    const booked = await screen.findByTestId('booked-as')
    await expectHoverCard(within(booked).getByRole('link'), '/bookkeeping/entries/e-9')
  })

  it('links the entry a document stands posted as', async () => {
    vi.mocked(api.listEntries).mockResolvedValue({ data: [
      entry({ id: 'old', kind: 'auto', reversed_by_entry_id: 'rev' }),
      entry({ id: 'rev', kind: 'reversal', reverses_entry_id: 'old' }),
      entry({ id: 'now', kind: 'auto', entry_date: '2026-05-04' }),
    ], meta: { total: 3, page: 1, per_page: 20 } })
    renderAt(<BookedAs token="t" sourceType="sales_invoice" sourceId="inv1" currency="EUR" />, '/invoices')
    const link = await screen.findByRole('link', { name: /journal entry of/ })
    expect(link).toHaveAttribute('href', '/bookkeeping/entries/now')
    expect(api.listEntries).toHaveBeenCalledWith('t', expect.objectContaining({ source_type: 'sales_invoice', source_id: 'inv1' }))
  })

  it('says when the entry is a correction of a filed VAT return', async () => {
    vi.mocked(api.listEntries).mockResolvedValue({ data: [
      entry({ id: 'late', kind: 'auto', entry_date: '2026-04-01', document_date: '2026-03-20',
        corrects_vat_period: { id: 'vp1', start_date: '2026-01-01', end_date: '2026-03-31' } }),
    ], meta: { total: 1, page: 1, per_page: 20 } })
    renderAt(<BookedAs token="t" sourceType="sales_invoice" sourceId="inv1" currency="EUR" />, '/invoices')
    expect(await screen.findByTestId('booked-as-correction')).toHaveTextContent('a correction of the filed VAT return')
  })

  it('says a document from before the books start is not booked', async () => {
    vi.mocked(api.getPeriodLock).mockResolvedValue({ books_from: '2026-01-01' })
    const { unmount } = renderAt(<BookedAs token="t" sourceType="sales_invoice" sourceId="inv1" currency="EUR" date="2025-12-31" />, '/invoices')
    expect(await screen.findByTestId('before-books')).toHaveTextContent('not booked')
    unmount()
    vi.clearAllMocks()
    renderAt(<BookedAs token="t" sourceType="sales_invoice" sourceId="inv2" currency="EUR" date="2026-01-01" />, '/invoices')
    await waitFor(() => expect(api.getPeriodLock).toHaveBeenCalled())
    expect(screen.queryByTestId('before-books')).not.toBeInTheDocument()
  })

  it('shows nothing when the document is not posted or there are no books', async () => {
    vi.mocked(api.listEntries).mockRejectedValue(new CodedApiError('MODULE_OFF', 'off'))
    const { container } = renderAt(<BookedAs token="t" sourceType="incoming_document" sourceId="d1" currency="EUR" />, '/incoming')
    await waitFor(() => expect(api.listEntries).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('says when it could not look the entry up', async () => {
    vi.mocked(api.listEntries).mockRejectedValue(new CodedApiError('INTERNAL', 'boom'))
    renderAt(<BookedAs token="t" sourceType="sales_invoice" sourceId="inv1" currency="EUR" />, '/invoices')
    expect(await screen.findByRole('alert')).toHaveTextContent('Booked as: Something went wrong on our side. Please try again.')
  })

  it('says when it could not read where the books start', async () => {
    vi.mocked(api.listEntries).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 20 } })
    vi.mocked(api.getPeriodLock).mockRejectedValue(new CodedApiError('INTERNAL', 'boom'))
    renderAt(<BookedAs token="t" sourceType="sales_invoice" sourceId="inv1" currency="EUR" date="2025-12-31" />, '/invoices')
    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong on our side.')
  })
})
