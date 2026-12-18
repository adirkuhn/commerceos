// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MaybeCompanyHint } from '../MaybeCompanyHint'
import type { Customer } from '../../types'

function customer(over: Partial<Customer>): Customer {
  return { id: 'c1', tenant_id: 't', email: '', first_name: 'Jane', last_name: 'Doe', is_paying_customer: false,
    date_created: '', date_modified: '', ...over }
}

describe('MaybeCompanyHint', () => {
  it('says nothing for a company, or a private customer without a company name', () => {
    const { container, rerender } = render(<MaybeCompanyHint customer={customer({ customer_type: 'company', company_name: 'Example BV' })} onMakeCompany={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<MaybeCompanyHint customer={customer({ customer_type: 'private' })} onMakeCompany={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('names the company of a private customer, and makes it a company on request', async () => {
    const onMakeCompany = vi.fn().mockResolvedValue({})
    render(<MaybeCompanyHint customer={customer({ customer_type: 'private', company_name: 'Example BV' })} onMakeCompany={onMakeCompany} />)
    expect(screen.getByText(/Example BV/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Make it a company' }))
    expect(onMakeCompany).toHaveBeenCalled()
  })
})
