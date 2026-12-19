// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { invoice, issued, page } from './fixtures'

vi.mock('../api', () => ({ INVOICE_PAGE_SIZE: 50, listInvoicePage: vi.fn(), listInvoiceDuplicates: vi.fn(async () => []), mergeInvoices: vi.fn() }))
import * as api from '../api'
import { InvoiceList } from '../InvoiceList'

beforeEach(() => vi.clearAllMocks())

describe('InvoiceList', () => {
  it('leaves out New and Record external when the user may not make them (#210)', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([invoice()]))

    renderAt(<InvoiceList token="t" onOpen={vi.fn()} />, '/invoices')

    await screen.findByRole('button', { name: 'Draft' })
    expect(screen.queryByRole('button', { name: /new invoice/i })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Record external invoice' })).not.toBeInTheDocument()
  })

  it('lists drafts and issued invoices with amount and status', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([invoice(), { ...issued(), id: 'inv-2', overdue: true, settlement: { credited_minor: 0, paid_minor: 0, balance_minor: 2725, state: 'overdue' } }]))
    const onOpen = vi.fn()

    renderAt(<InvoiceList token="t" onOpen={onOpen} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices')

    const draftRow = (await screen.findByRole('button', { name: 'Draft' })).closest('tr')!
    expect(within(draftRow).getByText('Jan Voorbeeld')).toBeInTheDocument()
    expect(within(draftRow).getAllByText('€27.25')).toHaveLength(1)
    const overdueRow = screen.getByRole('button', { name: '2026-0001' }).closest('tr')!
    expect(within(overdueRow).getByText('Overdue')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: '2026-0001' }))
    expect(onOpen).toHaveBeenCalledWith('inv-2')
  })

  it('shows how many payment reminders an invoice got', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([{ ...issued(), overdue: true, reminders_sent: 2 }]))

    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices')

    const row = (await screen.findByRole('button', { name: '2026-0001' })).closest('tr')!
    expect(within(row).getByLabelText('2 payment reminders sent')).toHaveTextContent('2')
  })

  it('filters drafts by status and issued invoices by payment state', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([]))
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices')
    const group = await screen.findByRole('group', { name: 'Show' })

    await userEvent.click(within(group).getByRole('button', { name: 'Drafts' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { status: 'draft', q: undefined }, 1))
    await userEvent.click(within(group).getByRole('button', { name: 'Overdue' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { state: 'overdue', q: undefined }, 1))
    await userEvent.click(within(group).getByRole('button', { name: 'Paid' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { state: 'paid', q: undefined }, 1))
    await userEvent.click(within(group).getByRole('button', { name: 'Open' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { state: 'open', q: undefined }, 1))
  })

  it('lists the invoices a rule could not record the payment of, from the Today page (#121)', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([]))
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices', '/invoices?show=rule_payment_failed')

    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { rule_payment_failed: 'true', q: undefined }, 1))
    expect(screen.getByText('Payment not recorded by a rule')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show all invoices' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { status: undefined, q: undefined }, 1))
  })

  it('shows what is left to pay', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([{ ...issued(), settlement: { credited_minor: 0, paid_minor: 1000, balance_minor: 1725, state: 'open' } }]))
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices')

    const row = (await screen.findByRole('button', { name: '2026-0001' })).closest('tr')!
    expect(within(row).getByText('€17.25')).toBeInTheDocument()
    expect(within(row).getByText('Open')).toBeInTheDocument()
  })

  it('searches after a pause', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([]))
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices')

    await userEvent.type(screen.getByLabelText('Search number, customer or reference'), 'jan')

    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { status: undefined, q: 'jan' }, 1))
    expect(await screen.findByText('No invoices match.')).toBeInTheDocument()
  })

  it('marks external invoices, lists only them on request, and offers to record one', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([{ ...issued(), external: true, number: 'OLD-17' }]))
    const onRecordExternal = vi.fn()
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} onRecordExternal={onRecordExternal} />, '/invoices')

    const row = (await screen.findByRole('button', { name: 'OLD-17' })).closest('tr')!
    expect(within(row).getByText('External')).toBeInTheDocument()
    await userEvent.click(within(screen.getByRole('group', { name: 'Show' })).getByRole('button', { name: 'External' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { external: 'true', q: undefined }, 1))
    await userEvent.click(screen.getByRole('button', { name: 'Record external invoice' }))
    expect(onRecordExternal).toHaveBeenCalled()
  })

  it('pages through every invoice, counting them all, and starts over on a new filter', async () => {
    vi.mocked(api.listInvoicePage).mockResolvedValue(page([issued()], 120))
    renderAt(<InvoiceList token="t" onOpen={vi.fn()} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices')

    expect(await screen.findByText('1–50 of 120')).toBeInTheDocument()
    expect(screen.getByText('120 invoices')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { status: undefined, q: undefined }, 2))
    expect(await screen.findByText('51–100 of 120')).toBeInTheDocument()

    await userEvent.click(within(screen.getByRole('group', { name: 'Show' })).getByRole('button', { name: 'Drafts' }))
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenLastCalledWith('t', { status: 'draft', q: undefined }, 1))
    expect(vi.mocked(api.listInvoicePage).mock.calls.filter(c => c[2] === 2)).toHaveLength(1)
  })
})
