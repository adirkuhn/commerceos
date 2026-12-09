// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import type { CustomField } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: auth.role } }) }))
vi.mock('../api', () => ({
  listCustomFields: vi.fn(), createCustomField: vi.fn(), updateCustomField: vi.fn(), archiveCustomField: vi.fn(),
  restoreCustomField: vi.fn(), reorderCustomFields: vi.fn(),
}))
import * as api from '../api'
import { CustomFieldsSection, keyOf } from '../CustomFieldsSection'

const field = (id: string, over: Partial<CustomField> = {}): CustomField => ({
  id, entity: 'customer', key: id, labels: { en: id }, type: 'text', options: [], required: false, show_on_pdf: false,
  position: 0, archived_at: null, created_at: '', updated_at: '', ...over,
})

describe('CustomFieldsSection', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    auth.role = 'customer_owner'
  })

  it('lists the fields of each kind of record', async () => {
    vi.mocked(api.listCustomFields).mockImplementation(async (_t, e) =>
      e === 'invoice' ? [field('po', { entity: 'invoice', labels: { en: 'PO number' }, required: true, show_on_pdf: true })] : [])
    render(<CustomFieldsSection />)

    expect(await screen.findByText('No fields on customers yet.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('tab', { name: 'Invoices' }))
    const row = await screen.findByTestId('custom-field-row')
    expect(row).toHaveTextContent('PO number')
    expect(row).toHaveTextContent('Required')
    expect(row).toHaveTextContent('On PDF')
  })

  it('adds a choice field with a key from its name', async () => {
    vi.mocked(api.listCustomFields).mockResolvedValue([])
    vi.mocked(api.createCustomField).mockResolvedValue(field('x'))
    render(<CustomFieldsSection />)

    await userEvent.click(await screen.findByRole('button', { name: 'Add field' }))
    const form = screen.getByRole('form', { name: 'New field on customers' })
    await userEvent.type(within(form).getByLabelText('Name in English'), 'Customer segment')
    expect(within(form).getByLabelText('Key')).toHaveValue('customer_segment')
    await userEvent.selectOptions(within(form).getByLabelText('Type'), 'Choice')
    await userEvent.type(within(form).getByLabelText('Option 1'), 'Retail')
    await userEvent.click(within(form).getByRole('button', { name: 'Add option' }))
    await userEvent.type(within(form).getByLabelText('Option 2'), 'Wholesale')
    expect(within(form).queryByLabelText('Print on the PDF')).toBeNull()
    await userEvent.click(within(form).getByRole('button', { name: 'Save field' }))

    await waitFor(() => expect(api.createCustomField).toHaveBeenCalledWith('t', {
      entity: 'customer', key: 'customer_segment', labels: { en: 'Customer segment' }, type: 'select',
      options: [{ key: 'retail', labels: { en: 'Retail' } }, { key: 'wholesale', labels: { en: 'Wholesale' } }],
      required: false, show_on_pdf: false,
    }))
  })

  it('moves, archives and restores', async () => {
    vi.mocked(api.listCustomFields).mockResolvedValue([field('a'), field('b'), field('c', { archived_at: '2026-12-01T00:00:00Z' })])
    vi.mocked(api.reorderCustomFields).mockResolvedValue([])
    vi.mocked(api.archiveCustomField).mockResolvedValue(field('a'))
    vi.mocked(api.restoreCustomField).mockResolvedValue(field('c'))
    render(<CustomFieldsSection />)

    await userEvent.click(await screen.findByRole('button', { name: 'Move a down' }))
    expect(api.reorderCustomFields).toHaveBeenCalledWith('t', 'customer', ['b', 'a', 'c'])
    await userEvent.click(screen.getAllByRole('button', { name: 'Archive' })[0])
    expect(api.archiveCustomField).toHaveBeenCalledWith('t', 'a')
    await userEvent.click(screen.getByRole('button', { name: 'Restore' }))
    expect(api.restoreCustomField).toHaveBeenCalledWith('t', 'c')
  })

  it('is read-only for staff', async () => {
    auth.role = 'customer_user'
    vi.mocked(api.listCustomFields).mockResolvedValue([field('a')])
    render(<CustomFieldsSection />)

    await screen.findByTestId('custom-field-row')
    expect(screen.getByText('Only owners and admins change custom fields.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Add field' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Archive' })).toBeNull()
  })
})

describe('keyOf', () => {
  it('makes a key from a name', () => {
    expect(keyOf('Número do pedido')).toBe('numero_do_pedido')
    expect(keyOf('1st contact')).toBe('f_1st_contact')
    expect(keyOf('  ')).toBe('')
  })
})
