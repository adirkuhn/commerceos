// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { describe, it, expect, vi, afterEach } from 'vitest'
import { RulePicker } from '../components/RulePicker'
import { CodedApiError } from '../../api/codedApiError'
import type { PermissionRule } from '../types'

afterEach(async () => { await i18next.changeLanguage('en') })

const rules: PermissionRule[] = [
  { rule: 'contacts.customer_shipping_addresses.delete', routes: ['DELETE /api/v1/customers/:id/shipping-addresses/:addressId'] },
  { rule: 'contacts.customers.delete', routes: ['DELETE /api/v1/customers/:id'] },
  { rule: 'oms.invoices.send', routes: ['POST /api/v1/invoices/:id/send', 'POST /api/v1/invoices/bulk/send'] },
  { rule: 'oms.line_item.refund', routes: [] },
]

describe('RulePicker', () => {
  it('offers only the rules the API checks, grouped by system, minus those granted', () => {
    render(<RulePicker rules={rules} granted={['contacts.customers.delete']} onAssign={vi.fn()} />)

    const options = screen.getAllByRole('option').map(o => o.textContent)
    expect(options).toEqual([
      'Pick a permission…',
      'Customer shipping addresses: delete (contacts.customer_shipping_addresses.delete)',
      'Invoices: send (oms.invoices.send)',
      'Line item: refund (oms.line_item.refund)',
    ])
    expect(screen.getByRole('group', { name: 'Contacts' })).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Sales' })).toBeInTheDocument()
    expect(screen.queryByText(/pms\.product\.create/)).not.toBeInTheDocument()
  })

  it('shows what a rule allows and assigns it', async () => {
    const onAssign = vi.fn().mockResolvedValue(undefined)
    render(<RulePicker rules={rules} granted={[]} onAssign={onAssign} />)

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Permission to grant' }), 'contacts.customer_shipping_addresses.delete')
    expect(screen.getByText('DELETE /customers/:id/shipping-addresses/:addressId')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Assign' }))

    expect(onAssign).toHaveBeenCalledWith('contacts.customer_shipping_addresses.delete')
  })

  it('filters by search text', async () => {
    render(<RulePicker rules={rules} granted={[]} onAssign={vi.fn()} />)
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search permissions' }), 'shipping')
    expect(screen.getAllByRole('option')).toHaveLength(2)
  })

  it('shows the API error when assigning fails', async () => {
    const onAssign = vi.fn().mockRejectedValue(new CodedApiError('IAM_PERMISSION_UNKNOWN', 'x'))
    render(<RulePicker rules={rules} granted={[]} onAssign={onAssign} />)
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Permission to grant' }), 'oms.invoices.send')
    await userEvent.click(screen.getByRole('button', { name: 'Assign' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Nothing checks this permission')
  })

  it('speaks Dutch when the admin language is nl', async () => {
    await i18next.changeLanguage('nl')
    render(<RulePicker rules={rules} granted={[]} onAssign={vi.fn()} />)
    expect(screen.getByRole('group', { name: 'Contacten' })).toBeInTheDocument()
    expect(screen.getByText('Customer shipping addresses: verwijderen (contacts.customer_shipping_addresses.delete)')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Recht om toe te kennen' })).toBeInTheDocument()
  })
})
