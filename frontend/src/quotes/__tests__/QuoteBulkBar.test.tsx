// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { SavedQuoteSummary } from '../types'

vi.mock('../quotesApi', () => ({ listQuotes: vi.fn(), getQuote: vi.fn(), deleteQuote: vi.fn(), bulkQuotes: vi.fn(), bulkQuotePdfs: vi.fn() }))
vi.mock('../../newsletter/download', () => ({ downloadBlob: vi.fn() }))
import * as api from '../quotesApi'
import * as download from '../../newsletter/download'
import { SavedQuotesList } from '../SavedQuotesList'

function quote(id: string, number: number | null, sentAt: string | null = null): SavedQuoteSummary {
  return {
    id, number, reference: number ? `Q-000${number}` : null, reference_text: `Catering ${id}`, quote_date: '2026-12-01', valid_until: null,
    customer: null, currency_code: 'EUR', discount_basis_points: 0, line_count: 1, total_minor_units: 1000, sent_at: sentAt, status: number === null ? 'draft' : sentAt ? 'sent' : 'final',
    created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z',
  }
}

const draft = quote('q-1', null)
const final = quote('q-2', 2, '2026-12-01T12:00:00Z')
const other = quote('q-3', 3)

function renderList() {
  renderAt(<SavedQuotesList token="t" onOpen={vi.fn()} onNew={vi.fn()} />, '/quotes')
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listQuotes).mockResolvedValue({ quotes: [draft, final, other], total: 3 })
})

describe('quote list selection', () => {
  it('shows the bar once quotes are selected, selects the whole page, and marks the sent ones', async () => {
    renderList()
    await screen.findByText('Q-0002')
    expect(screen.getByTestId('saved-quote-Q-0002')).toHaveTextContent('Sent')
    expect(screen.getByTestId('saved-quote-Q-0003')).not.toHaveTextContent('Sent')
    expect(screen.queryByRole('region', { name: 'Selected quotes' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Q-0002' }))
    const bar = screen.getByRole('region', { name: 'Selected quotes' })
    expect(within(bar).getByText('1 selected')).toBeInTheDocument()
    expect(within(bar).getByRole('button', { name: 'Delete drafts' })).toBeDisabled()
    expect(within(bar).getByRole('button', { name: 'Make final' })).toBeDisabled()

    await userEvent.click(screen.getByRole('checkbox', { name: 'Select all quotes on this page' }))
    expect(within(bar).getByText('3 selected')).toBeInTheDocument()
    await userEvent.click(within(bar).getByRole('button', { name: 'Clear selection' }))
    expect(screen.queryByRole('region', { name: 'Selected quotes' })).not.toBeInTheDocument()
  })

  it('sends by email, making drafts final first, and lists the ones left out', async () => {
    vi.mocked(api.bulkQuotes).mockResolvedValue([{ id: 'q-1', ok: true }, { id: 'q-2', ok: false, error_code: 'BULK_NO_EMAIL' }, { id: 'q-3', ok: true }])
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select all quotes on this page' }))

    await userEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    const dialog = screen.getByRole('alertdialog', { name: 'Send 3 quotes by email?' })
    expect(within(dialog).getByText(/1 draft will be made final first\./)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Send 3 quotes' }))

    expect(api.bulkQuotes).toHaveBeenCalledWith('t', 'send', { ids: ['q-1', 'q-2', 'q-3'], finalise_drafts: true })
    const summary = await screen.findByRole('dialog', { name: '2 quotes sent' })
    expect(within(summary).getByText('1 quote was left out:')).toBeInTheDocument()
    expect(within(summary).getByText('No email address to send it to.')).toBeInTheDocument()
    expect(within(summary).getByRole('button', { name: 'Q-0002' })).toBeInTheDocument()
    await waitFor(() => expect(api.listQuotes).toHaveBeenCalledTimes(2))
  })

  it('makes drafts final and deletes drafts, after asking', async () => {
    vi.mocked(api.bulkQuotes).mockResolvedValue([{ id: 'q-1', ok: true }])
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Draft Catering q-1' }))

    await userEvent.click(screen.getByRole('button', { name: 'Make final' }))
    await userEvent.click(within(screen.getByRole('alertdialog', { name: 'Make 1 draft final?' })).getByRole('button', { name: 'Make final' }))
    expect(api.bulkQuotes).toHaveBeenCalledWith('t', 'finalise', { ids: ['q-1'], finalise_drafts: false })
    await userEvent.click(within(await screen.findByRole('dialog', { name: '1 quote made final' })).getByRole('button', { name: 'Close' }))

    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Draft Catering q-1' }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete drafts' }))
    await userEvent.click(within(screen.getByRole('alertdialog', { name: 'Delete 1 draft?' })).getByRole('button', { name: 'Delete drafts' }))
    expect(api.bulkQuotes).toHaveBeenLastCalledWith('t', 'delete', { ids: ['q-1'], finalise_drafts: false })
  })

  it('downloads the PDFs in one zip, naming the ones left out', async () => {
    const zip = new Blob(['PK'])
    vi.mocked(api.bulkQuotePdfs).mockResolvedValue({ zip, name: 'quotes-2026-12-02.zip', leftOut: ['q-3'] })
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select all quotes on this page' }))

    await userEvent.click(screen.getByRole('button', { name: 'Download PDFs' }))

    expect(api.bulkQuotePdfs).toHaveBeenCalledWith('t', ['q-1', 'q-2', 'q-3'])
    expect(download.downloadBlob).toHaveBeenCalledWith(zip, 'quotes-2026-12-02.zip')
    const summary = await screen.findByRole('dialog', { name: '2 PDFs downloaded' })
    expect(within(summary).getByText('Could not be printed.')).toBeInTheDocument()
  })
})

describe('quote list status', () => {
  it('shows where each quote stands and lists only one status when picked', async () => {
    vi.mocked(api.listQuotes).mockResolvedValue({ quotes: [{ ...final, status: 'accepted' }, { ...other, status: 'expired' }], total: 2 })
    renderList()
    expect(await screen.findByTestId('saved-quote-Q-0002')).toHaveTextContent('Accepted')
    expect(screen.getByTestId('saved-quote-Q-0003')).toHaveTextContent('Expired')

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Status' }), 'accepted')

    await waitFor(() => expect(api.listQuotes).toHaveBeenLastCalledWith('t', expect.objectContaining({ status: 'accepted' })))
  })
})
