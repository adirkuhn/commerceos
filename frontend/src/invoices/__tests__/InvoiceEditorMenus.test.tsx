// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import { creditNote, invoice, issued } from './fixtures'

vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', trading_name: '', address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' } })) }))
vi.mock('../../customers/api', async importOriginal => ({ ...await importOriginal<object>(), getCustomer: vi.fn(async () => ({ id: 'cust-1', billing: {} })) }))
vi.mock('../api', () => ({ createInvoice: vi.fn(), updateInvoice: vi.fn(), deleteInvoice: vi.fn(), issueInvoice: vi.fn(), invoicePdf: vi.fn(),
  previewInvoicePayment: vi.fn(async () => ({ text: '', reference: '', provisional: true, workflow_id: null, workflow_name: 'Standard', language: 'en', template: '', editable: true })) }))
vi.mock('../../workflows/api', () => ({ listWorkflows: vi.fn(async () => []) }))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn(async () => []) }))
vi.mock('../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings: { default_currency: 'EUR' } }) }))
vi.mock('../../search/api', () => ({ globalSearch: vi.fn() }))
vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setInvoiceSender: vi.fn(), setQuoteSender: vi.fn(), setSalesOrderSender: vi.fn(), setWorkflowSender: vi.fn() }))
import * as api from '../api'
import { InvoiceEditor } from '../InvoiceEditor'

const props = () => ({ token: 't', onSaved: vi.fn(), onIssued: vi.fn(), onDeleted: vi.fn(), onClose: vi.fn() })

beforeEach(() => vi.clearAllMocks())

describe('InvoiceEditor header menus', () => {
  it('offers Send, Download and More on a draft, as on an issued invoice', async () => {
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    expect(screen.getByRole('menuitem', { name: /Send by email/ })).toBeEnabled()
    expect(screen.getByRole('menuitem', { name: /Mark as sent/ })).toBeEnabled()
    await userEvent.keyboard('{Escape}')

    await userEvent.click(screen.getByRole('button', { name: 'Download' }))
    expect(screen.getByRole('menuitem', { name: /PDF \(draft\)/ })).toBeEnabled()
    const ubl = screen.getByRole('menuitem', { name: /UBL file/ })
    expect(ubl).toBeDisabled()
    expect(ubl).toHaveTextContent('Available once issued')
    await userEvent.keyboard('{Escape}')

    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.getByRole('menuitem', { name: /Delete draft/ })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Issue invoice' })).toBeInTheDocument()
  })

  it('a reopened draft shows the number it keeps, keeps its date and is never deleted', async () => {
    const reopened = invoice({ number: '2026-0007', issue_date: '2026-11-01' })
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={reopened} /></MemoryRouter>)

    expect(screen.getByRole('heading', { name: 'Invoice 2026-0007 (reopened)' })).toBeInTheDocument()
    expect(screen.getByText(/It keeps its number 2026-0007/)).toBeInTheDocument()
    expect(screen.getByLabelText('Invoice date')).toHaveAttribute('readonly')
    expect(screen.queryByRole('button', { name: 'More' })).not.toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Workflow' })).not.toBeInTheDocument()
    expect(screen.getByText(/Kept with its number, whose series it is in/)).toBeInTheDocument()
  })

  it('sending a draft issues it first, after asking, then hands over to the send form', async () => {
    const p = props()
    vi.mocked(api.issueInvoice).mockResolvedValue(issued())
    render(<MemoryRouter><InvoiceEditor {...p} invoice={invoice()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))
    const dialog = await acceptConfirm()

    expect(dialog).toHaveTextContent('issued first')
    await waitFor(() => expect(api.issueInvoice).toHaveBeenCalledWith('t', 'inv-1'))
    expect(p.onIssued).toHaveBeenCalledWith(issued(), 'email')
  })

  it('marking a draft as sent issues it, then opens the mark-as-sent form', async () => {
    const p = props()
    vi.mocked(api.issueInvoice).mockResolvedValue(issued())
    render(<MemoryRouter><InvoiceEditor {...p} invoice={invoice()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Mark as sent/ }))
    await acceptConfirm()

    await waitFor(() => expect(p.onIssued).toHaveBeenCalledWith(issued(), 'manual'))
  })

  it('a credit note draft says so when it is issued to be sent', async () => {
    vi.mocked(api.issueInvoice).mockResolvedValue(issued())
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={creditNote()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Send by email/ }))

    expect(await screen.findByRole('alertdialog')).toHaveTextContent('credit note')
  })

  it('deletes the draft from More, after asking', async () => {
    const p = props()
    vi.mocked(api.deleteInvoice).mockResolvedValue(undefined)
    render(<MemoryRouter><InvoiceEditor {...p} invoice={invoice()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'More' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /Delete draft/ }))
    await acceptConfirm()

    await waitFor(() => expect(api.deleteInvoice).toHaveBeenCalledWith('t', 'inv-1'))
    expect(p.onDeleted).toHaveBeenCalled()
  })

  it('opens the draft PDF from Download', async () => {
    vi.mocked(api.invoicePdf).mockResolvedValue(new Blob(['%PDF']))
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    render(<MemoryRouter><InvoiceEditor {...props()} invoice={invoice()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Download' }))
    await userEvent.click(screen.getByRole('menuitem', { name: /PDF \(draft\)/ }))

    await waitFor(() => expect(api.invoicePdf).toHaveBeenCalledWith('t', 'inv-1'))
    expect(open).toHaveBeenCalled()
    open.mockRestore()
  })
})
