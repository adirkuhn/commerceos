// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { CustomerInvoicingFields } from '../CustomerInvoicingFields'
import { emptyInvoicing } from '../invoicing'
import type { CustomerInvoicing } from '../../types'

const filled: CustomerInvoicing = {
  attention: 'Accounts', reminder_email: 'pay@example.com', iban: 'NL91ABNA0417164300', payment_term_days: 14, language: 'nl',
}

describe('CustomerInvoicingFields', () => {
  it('shows how the customer is invoiced', () => {
    render(<CustomerInvoicingFields value={filled} onChange={vi.fn()} />)

    expect(screen.getByRole('group', { name: 'Invoicing' })).toBeInTheDocument()
    expect(screen.getByLabelText('Attention of')).toHaveValue('Accounts')
    expect(screen.getByLabelText('Reminder email')).toHaveValue('pay@example.com')
    expect(screen.getByLabelText('Customer IBAN')).toHaveValue('NL91ABNA0417164300')
    expect(screen.getByLabelText('Payment term (days)')).toHaveValue(14)
    expect(screen.getByLabelText('Document language')).toHaveValue('nl')
  })

  it('says what an empty field falls back to', () => {
    render(<CustomerInvoicingFields value={emptyInvoicing()} onChange={vi.fn()} />)

    expect(screen.getByLabelText('Reminder email')).toHaveAttribute('placeholder', 'Same as the billing email')
    expect(screen.getByLabelText('Payment term (days)')).toHaveAttribute('placeholder', 'Shop default')
    expect(screen.getByRole('option', { name: 'Shop language' })).toHaveValue('')
  })

  it('reports changes; an emptied payment term means the shop default', () => {
    const onChange = vi.fn()
    render(<CustomerInvoicingFields value={filled} onChange={onChange} />)

    fireEvent.change(screen.getByLabelText('Attention of'), { target: { value: 'Finance' } })
    expect(onChange).toHaveBeenLastCalledWith({ ...filled, attention: 'Finance' })

    fireEvent.change(screen.getByLabelText('Payment term (days)'), { target: { value: '' } })
    expect(onChange).toHaveBeenLastCalledWith({ ...filled, payment_term_days: null })

    fireEvent.change(screen.getByLabelText('Payment term (days)'), { target: { value: '30' } })
    expect(onChange).toHaveBeenLastCalledWith({ ...filled, payment_term_days: 30 })

    fireEvent.change(screen.getByLabelText('Document language'), { target: { value: 'en' } })
    expect(onChange).toHaveBeenLastCalledWith({ ...filled, language: 'en' })
  })
})
