// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { invoice, issued } from './fixtures'

vi.mock('../api', () => ({ listInvoices: vi.fn() }))
import * as api from '../api'
import { InvoiceList } from '../InvoiceList'

beforeEach(() => vi.clearAllMocks())

describe('InvoiceList', () => {
  it('lists drafts and issued invoices with amount and status', async () => {
    vi.mocked(api.listInvoices).mockResolvedValue([invoice(), { ...issued(), id: 'inv-2', overdue: true }])
    const onOpen = vi.fn()

    renderAt(<InvoiceList token="t" onOpen={onOpen} onNew={vi.fn()} />, '/invoices')

    const draftRow = (await screen.findByRole('button', { name: 'Draft' })).closest('tr')!
    expect(within(draftRow).getByText('Jan Voorbeeld')).toBeInTheDocument()
    expect(within(draftRow).getByText('€27.25')).toBeInTheDocument()
    const overdueRow = screen.getByRole('button', { name: '2026-0001' }).closest('tr')!
    expect(within(overdueRow).getByText('Overdue')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: '2026-0001' }))
    expect(onOpen).toHaveBeenCalledWith('inv-2')
  })

  it('filters by status; overdue shows only issued invoices past due', async () => {
    vi.mocked(api.listInvoices).mockResolvedValue([issued(), { ...issued(), id: 'inv-3', number: '2026-0002', overdue: true }])
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} />, '/invoices')

    await userEvent.click(await screen.findByRole('button', { name: 'Overdue' }))

    await waitFor(() => expect(api.listInvoices).toHaveBeenLastCalledWith('t', { status: 'issued', q: undefined }))
    await waitFor(() => expect(screen.queryByRole('button', { name: '2026-0001' })).not.toBeInTheDocument())
    expect(screen.getByRole('button', { name: '2026-0002' })).toBeInTheDocument()
  })

  it('searches after a pause', async () => {
    vi.mocked(api.listInvoices).mockResolvedValue([])
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} />, '/invoices')

    await userEvent.type(screen.getByLabelText('Search number, customer or reference'), 'jan')

    await waitFor(() => expect(api.listInvoices).toHaveBeenLastCalledWith('t', { status: undefined, q: 'jan' }))
    expect(await screen.findByText('No invoices match.')).toBeInTheDocument()
  })
})
