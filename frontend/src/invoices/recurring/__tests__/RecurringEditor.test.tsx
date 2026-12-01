// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { RecurringInvoice } from '../types'

vi.mock('../../../layouts/api', () => ({ listLayouts: vi.fn(async () => []) }))
vi.mock('../../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings: { default_currency: 'EUR' } }) }))
vi.mock('../../../bookkeeping/api', () => ({
  listVatCodes: vi.fn(async () => [{ id: 'v21', key: 'sales_high', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: [], active: true, position: 0 }]),
}))
vi.mock('../../../customers/api', async importOriginal => ({ ...await importOriginal<object>(), getCustomer: vi.fn(async () => ({ id: 'c-1', email: '', billing: {} })) }))
vi.mock('../../../search/api', () => ({ globalSearch: vi.fn(async () => ({
  products: [], suppliers: [], sales_orders: [], customers: [{ id: 'c-1', first_name: 'Jan', last_name: 'Voorbeeld', email: '' }],
})) }))
vi.mock('../../api', () => ({ listInvoices: vi.fn(async () => [{ id: 'inv-9', number: '2026-0009', issue_date: '2026-12-01', currency: 'EUR', totals: { gross_minor: 3025 } }]) }))
vi.mock('../api', () => ({ createRecurring: vi.fn(), updateRecurring: vi.fn(), deleteRecurring: vi.fn(), setRecurringActive: vi.fn() }))
vi.mock('../../../workflows/api', () => ({ listWorkflows: vi.fn(async () => []) }))
import * as api from '../api'
import { RecurringEditor } from '../RecurringEditor'

const saved: RecurringInvoice = {
  id: 'rec-1', customer_id: 'c-1', customer_name: 'Jan Voorbeeld', reference: '', currency: 'EUR', prices_include_tax: false, language: '',
  payment_term_days: null, workflow_id: null, notes: '', layout_id: null, every: 1, unit: 'month', start_date: '2026-12-01', next_date: '2027-01-01', end_date: null,
  auto_send: false, active: true, ended: false, created_at: '', updated_at: '',
  lines: [{ description: 'Hosting', quantity_milli: 1000, unit_price_minor: 2500, vat_code_id: 'v21' }],
}
const props = () => ({ token: 't', onSaved: vi.fn(), onDeleted: vi.fn(), onClose: vi.fn(), onOpenInvoice: vi.fn() })

beforeEach(() => vi.clearAllMocks())

describe('RecurringEditor', () => {
  it('sets up a monthly invoice for a customer, starting tomorrow', async () => {
    const p = props()
    vi.mocked(api.createRecurring).mockResolvedValue(saved)
    render(<MemoryRouter><RecurringEditor {...p} recurring={null} /></MemoryRouter>)

    await userEvent.type(screen.getByRole('textbox', { name: 'Customer' }), 'jan')
    await userEvent.click(await screen.findByRole('button', { name: /Jan Voorbeeld/ }))
    await userEvent.type(screen.getByLabelText('Description 1'), 'Hosting')
    await userEvent.type(screen.getByLabelText('Unit price 1'), '25')
    await waitFor(() => expect(within(screen.getByLabelText('VAT 1')).getAllByRole('option').length).toBeGreaterThan(1))
    await userEvent.selectOptions(screen.getByLabelText('VAT 1'), 'v21')
    await userEvent.clear(screen.getByLabelText('Every'))
    await userEvent.type(screen.getByLabelText('Every'), '3')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.createRecurring).toHaveBeenCalledWith('t', expect.objectContaining({
      customer_id: 'c-1', every: 3, unit: 'month', auto_send: false,
      lines: [{ description: 'Hosting', quantity_milli: 1000, unit_price_minor: 2500, vat_code_id: 'v21' }],
    })))
    expect(p.onSaved).toHaveBeenCalledWith(saved)
  })

  it('will not send by itself to a customer without an email address', async () => {
    render(<MemoryRouter><RecurringEditor {...props()} recurring={saved} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('checkbox', { name: /Email each invoice/ }))

    expect(await screen.findByText('This customer has no email address.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Add one' })).toHaveAttribute('href', '/customers/c-1')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(api.updateRecurring).not.toHaveBeenCalled()
  })

  it('shows the next date and the invoices made, and pauses', async () => {
    const p = props()
    vi.mocked(api.setRecurringActive).mockResolvedValue({ ...saved, active: false })
    render(<MemoryRouter><RecurringEditor {...p} recurring={saved} /></MemoryRouter>)

    expect(screen.getByTestId('recurring-next')).toHaveTextContent('Next invoice on')
    await userEvent.click(await screen.findByRole('button', { name: '2026-0009' }))
    expect(p.onOpenInvoice).toHaveBeenCalledWith('inv-9')

    await userEvent.click(screen.getByRole('button', { name: 'Pause' }))
    await waitFor(() => expect(api.setRecurringActive).toHaveBeenCalledWith('t', 'rec-1', false))
  })
})
