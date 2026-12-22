// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { invoice, issued } from '../../invoices/__tests__/fixtures'

vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', trading_name: '', address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' }, chamber_of_commerce: '12345678', vat_number: 'NL123456782B01', iban: 'NL91ABNA0417164300' })) }))
vi.mock('../../customers/api', async importOriginal => ({ ...await importOriginal<object>(), getCustomer: vi.fn(async () => ({ id: 'cust-1', billing: {} })) }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))
vi.mock('../../invoices/api', () => ({
  listInvoices: vi.fn().mockResolvedValue([]), INVOICE_PAGE_SIZE: 50, listInvoicePage: vi.fn().mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 50 } }), getInvoice: vi.fn(), createInvoice: vi.fn(), updateInvoice: vi.fn(),
  deleteInvoice: vi.fn(), issueInvoice: vi.fn(), invoicePayment: vi.fn(async () => ({ text: '', reference: '', workflow_id: null, workflow_name: 'Standard' })),
  getInvoiceReopen: vi.fn(async () => ({ allowed: true, code: null, message: null })), reopenInvoice: vi.fn(),
  listInvoiceReminders: vi.fn(async () => []), listInvoiceSends: vi.fn(async () => []), listInvoiceDuplicates: vi.fn(async () => []), mergeInvoices: vi.fn(),
  previewInvoicePayment: vi.fn(async () => ({ text: '', reference: '', workflow_id: null, workflow_name: 'Standard' })),
}))
vi.mock('../../workflows/api', () => ({ listWorkflows: vi.fn(async () => []) }))
vi.mock('../../bookkeeping/api', () => ({ listVatCodes: vi.fn().mockResolvedValue([]) }))
vi.mock('../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings: null }) }))

vi.mock('../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
vi.mock('../../senders/api', () => ({ listSenderIdentities: vi.fn(async () => []), setInvoiceSender: vi.fn(), setQuoteSender: vi.fn(), setSalesOrderSender: vi.fn(), setWorkflowSender: vi.fn() }))
vi.mock('../../journal/api', () => ({ listEntries: vi.fn(async () => ({ data: [], meta: { total: 0, page: 1, per_page: 20 } })) }))
import * as api from '../../invoices/api'
import Invoices from '../Invoices'

beforeEach(() => vi.clearAllMocks())

describe('Invoices page', () => {
  it('a new draft keeps its editor and "saved" note after the first save', async () => {
    vi.mocked(api.createInvoice).mockResolvedValue({ ...invoice(), id: 'inv-7' })
    const { router } = renderAt(<Invoices />, '/invoices', '/invoices/new')

    const name = await screen.findByLabelText('Name')
    await userEvent.type(name, 'Jan Voorbeeld')

    await waitFor(() => expect(router.state.location.pathname).toBe('/invoices/inv-7'), { timeout: 3000 })
    await waitFor(() => expect(screen.getByTestId('save-status')).toHaveTextContent('Draft saved'))
    expect(screen.getByLabelText('Name')).toBe(name)
    expect(api.createInvoice).toHaveBeenCalledTimes(1)
    expect(api.getInvoice).not.toHaveBeenCalled()
  })

  it('opens an issued invoice fixed, a draft in the editor', async () => {
    vi.mocked(api.getInvoice).mockResolvedValue(issued())
    renderAt(<Invoices />, '/invoices', '/invoices/inv-1')

    expect(await screen.findByRole('heading', { level: 1, name: /Invoice 2026-0001/ })).toBeInTheDocument()
    expect(screen.queryByTestId('save-status')).not.toBeInTheDocument()
  })
})
