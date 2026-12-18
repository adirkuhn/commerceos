// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { invoice, issued, page } from './fixtures'

vi.mock('../api', () => ({ INVOICE_PAGE_SIZE: 50, listInvoicePage: vi.fn(), bulkInvoices: vi.fn(), bulkInvoicePdfs: vi.fn(), listInvoiceDuplicates: vi.fn(async () => []), mergeInvoices: vi.fn() }))
vi.mock('../../newsletter/download', () => ({ downloadBlob: vi.fn() }))
import * as api from '../api'
import * as download from '../../newsletter/download'
import { InvoiceList } from '../InvoiceList'

const draft = { ...invoice(), id: 'inv-1' }
const open = { ...issued(), id: 'inv-2', number: '2026-0001' }
const other = { ...issued(), id: 'inv-3', number: '2026-0002' }

function renderList(onOpen = vi.fn()) {
  renderAt(<InvoiceList token="t" onOpen={onOpen} onNew={vi.fn()} onRecordExternal={vi.fn()} />, '/invoices')
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listInvoicePage).mockResolvedValue(page([draft, open, other]))
})

describe('invoice list selection', () => {
  it('shows the bar once invoices are selected, and selects the whole page', async () => {
    renderList()
    await screen.findByRole('button', { name: '2026-0001' })
    expect(screen.queryByRole('region', { name: 'Selected invoices' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('checkbox', { name: 'Select 2026-0001' }))
    const bar = screen.getByRole('region', { name: 'Selected invoices' })
    expect(within(bar).getByText('1 selected')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('checkbox', { name: 'Select all invoices on this page' }))
    expect(within(bar).getByText('3 selected')).toBeInTheDocument()
    await userEvent.click(within(bar).getByRole('button', { name: 'Clear selection' }))
    expect(screen.queryByRole('region', { name: 'Selected invoices' })).not.toBeInTheDocument()
  })

  it('selecting does not open the invoice', async () => {
    const onOpen = vi.fn()
    renderList(onOpen)
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select 2026-0001' }))
    expect(onOpen).not.toHaveBeenCalled()
  })

  it('sends by email, saying drafts are issued first, and lists the ones left out', async () => {
    vi.mocked(api.bulkInvoices).mockResolvedValue([
      { id: 'inv-1', ok: true }, { id: 'inv-2', ok: false, error_code: 'INVOICE_BULK_NO_EMAIL' }, { id: 'inv-3', ok: true },
    ])
    const onOpen = vi.fn()
    renderList(onOpen)
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select all invoices on this page' }))

    await userEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    const dialog = screen.getByRole('dialog', { name: 'Send 3 invoices by email?' })
    expect(within(dialog).getByText('1 draft will be issued first.')).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Attach the UBL file' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Send 3 invoices' }))

    expect(api.bulkInvoices).toHaveBeenCalledWith('t', 'send', { ids: ['inv-1', 'inv-2', 'inv-3'], attach_ubl: true, issue_drafts: true })
    const summary = await screen.findByRole('dialog', { name: '2 invoices sent' })
    expect(within(summary).getByText('No email address to send it to.')).toBeInTheDocument()
    await waitFor(() => expect(api.listInvoicePage).toHaveBeenCalledTimes(2), { timeout: 2000 })

    await userEvent.click(within(summary).getByRole('button', { name: /2026-0001/ }))
    expect(onOpen).toHaveBeenCalledWith('inv-2')
  })

  it('says why an invoice paid at checkout was held back, with where to set its payment method', async () => {
    vi.mocked(api.bulkInvoices).mockResolvedValue([
      { id: 'inv-2', ok: false, error_code: 'INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED', reason: 'no_account' },
      { id: 'inv-3', ok: false, error_code: 'INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED', reason: 'amounts_differ' },
    ])
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select 2026-0001' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select 2026-0002' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send by email' }))
    await userEvent.click(within(screen.getByRole('dialog', { name: 'Send 2 invoices by email?' })).getByRole('button', { name: 'Send 2 invoices' }))

    const summary = await screen.findByRole('dialog', { name: '0 invoices sent' })
    expect(within(summary).getByText(/the payment method has no account/)).toBeInTheDocument()
    expect(within(summary).getByText(/another amount than the invoice/)).toBeInTheDocument()
    expect(within(summary).getByRole('link', { name: 'Payment methods' })).toHaveAttribute('href', '/settings/payment-methods')
  })

  it('records as paid after a confirm', async () => {
    vi.mocked(api.bulkInvoices).mockResolvedValue([{ id: 'inv-2', ok: true }])
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select 2026-0001' }))

    await userEvent.click(screen.getByRole('button', { name: 'Record as paid' }))
    const confirm = screen.getByRole('alertdialog', { name: 'Record 1 invoice as paid?' })
    await userEvent.click(within(confirm).getByRole('button', { name: 'Record as paid' }))

    expect(api.bulkInvoices).toHaveBeenCalledWith('t', 'pay', { ids: ['inv-2'] })
    expect(await screen.findByRole('dialog', { name: '1 invoice recorded as paid' })).toBeInTheDocument()
  })

  it('deletes drafts only when there are some, and not when cancelled', async () => {
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select 2026-0001' }))
    expect(screen.getByRole('button', { name: 'Delete drafts' })).toBeDisabled()

    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Draft' }))
    await userEvent.click(screen.getByRole('button', { name: 'Delete drafts' }))
    const confirm = screen.getByRole('alertdialog', { name: 'Delete 1 draft?' })
    await userEvent.click(within(confirm).getByRole('button', { name: 'Cancel' }))
    expect(api.bulkInvoices).not.toHaveBeenCalled()
  })

  it('downloads the PDFs as one zip and names the ones left out', async () => {
    const zip = new Blob(['zip'])
    vi.mocked(api.bulkInvoicePdfs).mockResolvedValue({ zip, name: 'invoices-2026-12-02.zip', leftOut: ['inv-3'] })
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select all invoices on this page' }))

    await userEvent.click(screen.getByRole('button', { name: 'Download PDFs' }))

    expect(api.bulkInvoicePdfs).toHaveBeenCalledWith('t', ['inv-1', 'inv-2', 'inv-3'])
    expect(download.downloadBlob).toHaveBeenCalledWith(zip, 'invoices-2026-12-02.zip')
    const summary = await screen.findByRole('dialog', { name: '2 PDFs downloaded' })
    expect(within(summary).getByText('Could not be printed.')).toBeInTheDocument()
  })

  it('shows an error when the action fails as a whole', async () => {
    const { CodedApiError } = await import('../../api/codedApiError')
    vi.mocked(api.bulkInvoices).mockRejectedValue(CodedApiError.fromEnvelope({ code: 'INVOICE_BULK_TOO_MANY', message: 'x' }, 422))
    renderList()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select 2026-0001' }))
    await userEvent.click(screen.getByRole('button', { name: 'Mark as sent' }))
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Mark as sent' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Select at most 200 invoices at a time.')
  })
})
