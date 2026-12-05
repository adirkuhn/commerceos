// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { Periods } from '../types'

vi.mock('../api', () => ({
  getPeriods: vi.fn(), setVATFrequency: vi.fn(), closingPreview: vi.fn(), closeYear: vi.fn(), reopenYear: vi.fn(),
}))
import * as api from '../api'
import { PeriodsView } from '../PeriodsView'

function periods(over: Partial<Periods> = {}): Periods {
  return {
    years: [
      { id: 'y25', start_date: '2025-03-01', end_date: '2025-12-31', status: 'open', closable: true, reopenable: false },
      { id: 'y26', start_date: '2026-01-01', end_date: '2026-12-31', status: 'open', closable: false, reopenable: false },
    ],
    vat_periods: [
      { id: 'q1', start_date: '2026-01-01', end_date: '2026-03-31', frequency: 'quarter', status: 'filed', filed_at: '2026-04-20T10:00:00Z' },
      { id: 'q2', start_date: '2026-04-01', end_date: '2026-06-30', frequency: 'quarter', status: 'open' },
    ],
    vat_frequency: 'quarter',
    fiscal_year_start_month: 1,
    lock: { locked_until: '2026-03-31', vat_locked_until: '2026-03-31', first_open_date: '2026-04-01' },
    ...over,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getPeriods).mockResolvedValue(periods())
})

function show(canPost = true, isOwner = false) {
  renderAt(<PeriodsView token="t" currency="EUR" canPost={canPost} isOwner={isOwner} onTab={vi.fn()} />, '/bookkeeping/periods')
}

describe('PeriodsView', () => {
  it('shows the lock, the years and the VAT periods', async () => {
    show()
    expect(await screen.findByRole('status')).toHaveTextContent(/Locked up to and including/)
    const years = screen.getByRole('region', { name: 'Financial years' })
    expect(within(years).getAllByRole('row')).toHaveLength(3)
    const vat = screen.getByRole('region', { name: 'VAT periods' })
    expect(within(vat).getByText('Filed')).toBeInTheDocument()
    expect(within(vat).getByTestId('vat-frequency')).toHaveTextContent('VAT return filed: Quarterly')
  })

  it('says nothing is locked yet', async () => {
    vi.mocked(api.getPeriods).mockResolvedValue(periods({ lock: {} }))
    show()
    expect(await screen.findByRole('status')).toHaveTextContent('Nothing is locked yet.')
  })

  it('closes a year after showing its result', async () => {
    vi.mocked(api.closingPreview).mockResolvedValue({
      year: periods().years[0],
      lines: [{ ledger_account_id: 'rev', code: '8000', name: 'Sales', balance_minor: -50000 },
        { ledger_account_id: 'exp', code: '4000', name: 'Rent', balance_minor: 20000 }],
      result_minor: 30000,
      result_account: { id: 'res', code: '0500', name: 'Result' },
    })
    vi.mocked(api.closeYear).mockResolvedValue({ ...periods().years[0], status: 'closed', closable: false })
    show()
    await userEvent.click(await screen.findByRole('button', { name: 'Close year' }))
    const dialog = screen.getByRole('dialog')
    expect(await within(dialog).findByText(/moves its result to 0500 Result/)).toBeInTheDocument()
    expect(within(dialog).getByText('Profit')).toBeInTheDocument()
    expect(within(dialog).getByText('€300.00')).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Close year' }))
    await waitFor(() => expect(api.closeYear).toHaveBeenCalledWith('t', 'y25'))
    await waitFor(() => expect(api.getPeriods).toHaveBeenCalledTimes(2))
  })

  it('explains why a year cannot be closed yet', async () => {
    vi.mocked(api.closingPreview).mockResolvedValue({
      year: periods().years[0], lines: [], result_minor: 0, result_account: { id: 'res', code: '0500', name: 'Result' },
      blocked_code: 'FINANCIAL_YEAR_EARLIER_OPEN',
    })
    show()
    await userEvent.click(await screen.findByRole('button', { name: 'Close year' }))
    const dialog = screen.getByRole('dialog')
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Close the earlier years first.')
    expect(within(dialog).getByRole('button', { name: 'Close year' })).toBeDisabled()
  })

  it('lets only the owner reopen a closed year', async () => {
    const closed = periods({ years: [{ id: 'y25', start_date: '2025-01-01', end_date: '2025-12-31', status: 'closed', closed_at: '2026-02-01T09:00:00Z', closable: false, reopenable: true }] })
    vi.mocked(api.getPeriods).mockResolvedValue(closed)
    show(true, false)
    expect(await screen.findByText('Only the owner can reopen a year.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Reopen' })).not.toBeInTheDocument()
  })

  it('reopens a year for the owner', async () => {
    const closed = periods({ years: [{ id: 'y25', start_date: '2025-01-01', end_date: '2025-12-31', status: 'closed', closable: false, reopenable: true }] })
    vi.mocked(api.getPeriods).mockResolvedValue(closed)
    vi.mocked(api.reopenYear).mockResolvedValue({ ...closed.years[0], status: 'open' })
    show(true, true)
    await userEvent.click(await screen.findByRole('button', { name: 'Reopen' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Reopen year' }))
    await waitFor(() => expect(api.reopenYear).toHaveBeenCalledWith('t', 'y25'))
  })

  it('shows how often the VAT return is filed and links to the settings to change it', async () => {
    show()
    expect(await screen.findByTestId('vat-frequency')).toHaveTextContent('VAT return filed: Quarterly')
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Bookkeeping settings/ })).toHaveAttribute('href', '/settings/bookkeeping')
  })

  it('is read-only for readers', async () => {
    show(false)
    await screen.findByTestId('vat-frequency')
    expect(screen.queryByRole('button', { name: 'Close year' })).not.toBeInTheDocument()
  })
})
