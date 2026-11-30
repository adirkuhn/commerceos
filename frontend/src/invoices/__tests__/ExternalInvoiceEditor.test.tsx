// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { acceptConfirm } from '../../test/confirm'
import { issued } from './fixtures'

vi.mock('../../settings/company/api', () => ({ getCompanyProfile: vi.fn(async () => ({ legal_name: 'Example Shop B.V.', trading_name: '', address: { street: 'Hoofdstraat', house_number: '1', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' }, chamber_of_commerce: '12345678', vat_number: 'NL123456782B01', iban: 'NL91ABNA0417164300' })) }))
vi.mock('../../customers/api', async importOriginal => ({ ...await importOriginal<object>(), getCustomer: vi.fn(async () => ({ id: 'cust-1', billing: {} })) }))
vi.mock('../api', () => ({ recordExternalInvoice: vi.fn(), updateExternalInvoice: vi.fn(), deleteExternalInvoice: vi.fn() }))
vi.mock('../../bookkeeping/api', () => ({
  listVatCodes: vi.fn().mockResolvedValue([
    { id: 'v21', key: 'sales_high', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: ['1a'], active: true, position: 0 },
  ]),
}))
vi.mock('../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings: { default_currency: 'EUR' } }) }))
vi.mock('../../search/api', () => ({ globalSearch: vi.fn() }))
import * as api from '../api'
import { ExternalInvoiceEditor } from '../ExternalInvoiceEditor'

const props = () => ({ token: 't', onSaved: vi.fn(), onDeleted: vi.fn(), onClose: vi.fn() })

const recorded = () => ({ ...issued(), id: 'ext-1', external: true, number: 'OLD-17', file_name: 'factuur.pdf' })

beforeEach(() => vi.clearAllMocks())

async function fillIn() {
  await userEvent.type(screen.getByLabelText('Billed to'), 'Jan Voorbeeld')
  await userEvent.type(screen.getByLabelText('Its number'), 'OLD-17')
  await userEvent.type(screen.getByLabelText('Invoice date'), '2026-10-01')
  await userEvent.type(screen.getByLabelText('Description 1'), 'Catering')
  await userEvent.type(screen.getByLabelText('Unit price 1'), '100')
  const vat = screen.getByLabelText('VAT 1')
  await waitFor(() => expect(within(vat).getAllByRole('option').length).toBeGreaterThan(1))
  await userEvent.selectOptions(vat, 'v21')
}

describe('ExternalInvoiceEditor', () => {
  it('records the invoice with its own number, dates and original', async () => {
    vi.mocked(api.recordExternalInvoice).mockResolvedValue(recorded())
    const p = props()
    render(<MemoryRouter><ExternalInvoiceEditor {...p} invoice={null} /></MemoryRouter>)

    await fillIn()
    await userEvent.type(screen.getByLabelText('Due date'), '2026-10-31')
    const file = new File(['%PDF-1.4'], 'factuur.pdf', { type: 'application/pdf' })
    await userEvent.upload(screen.getByLabelText('Choose a file'), file)
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(p.onSaved).toHaveBeenCalledWith(recorded()))
    const [, input, sent] = vi.mocked(api.recordExternalInvoice).mock.calls[0]
    expect(input).toMatchObject({
      number: 'OLD-17', date: '2026-10-01', due_date: '2026-10-31',
      bill_to: expect.objectContaining({ name: 'Jan Voorbeeld' }),
      lines: [{ description: 'Catering', quantity_milli: 1000, unit_price_minor: 10000, vat_code_id: 'v21', product_id: null, sku_id: null }],
    })
    expect(input).not.toHaveProperty('issue_date')
    expect(input).not.toHaveProperty('layout_id')
    expect(sent).toBe(file)
  })

  it('asks for the number and date before saving', async () => {
    render(<MemoryRouter><ExternalInvoiceEditor {...props()} invoice={null} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('Fill in its number.')).toBeInTheDocument()
    expect(screen.getByText('Fill in its invoice date.')).toBeInTheDocument()
    expect(api.recordExternalInvoice).not.toHaveBeenCalled()
  })

  it('refuses a file that is too large or not a PDF or image', async () => {
    render(<MemoryRouter><ExternalInvoiceEditor {...props()} invoice={null} /></MemoryRouter>)

    await userEvent.upload(screen.getByLabelText('Choose a file'), new File(['x'], 'notes.txt', { type: 'text/plain' }), { applyAccept: false })
    expect(screen.getByRole('alert')).toHaveTextContent('The original must be a PDF, PNG or JPEG file.')
  })

  it('changes a recorded one, and can drop its original', async () => {
    vi.mocked(api.updateExternalInvoice).mockResolvedValue({ ...recorded(), file_name: null })
    const p = props()
    render(<MemoryRouter><ExternalInvoiceEditor {...p} invoice={recorded()} /></MemoryRouter>)

    expect(screen.getByLabelText('Its number')).toHaveValue('OLD-17')
    expect(screen.getByText('factuur.pdf')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(p.onSaved).toHaveBeenCalled())
    const [, id, , file, drop] = vi.mocked(api.updateExternalInvoice).mock.calls[0]
    expect(id).toBe('ext-1')
    expect(file).toBeNull()
    expect(drop).toBe(true)
  })

  it('deletes a recorded one after asking', async () => {
    vi.mocked(api.deleteExternalInvoice).mockResolvedValue(undefined)
    const p = props()
    render(<MemoryRouter><ExternalInvoiceEditor {...p} invoice={recorded()} /></MemoryRouter>)

    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    await acceptConfirm()

    await waitFor(() => expect(p.onDeleted).toHaveBeenCalled())
    expect(api.deleteExternalInvoice).toHaveBeenCalledWith('t', 'ext-1')
  })
})
