// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MaybeCompanyHint, businessSuggestion } from '../MaybeCompanyHint'
import type { Customer } from '../../types'
import type { SalesOrder } from '../../../oms/types'

function customer(over: Partial<Customer>): Customer {
  return { id: 'c1', tenant_id: 't', email: '', first_name: 'Jane', last_name: 'Doe', is_paying_customer: false,
    date_created: '', date_modified: '', ...over }
}

function order(number: string, company: string, vat: string): SalesOrder {
  return { id: `o-${number}`, number, billing: { company, vat_number: vat } } as SalesOrder
}

describe('businessSuggestion', () => {
  it('is the newest order billed to a company with a VAT number', () => {
    expect(businessSuggestion([order('3', 'Example BV', ''), order('2', '', 'XX000000001'), order('1', ' Example BV ', ' XX000000002 ')]))
      .toEqual({ orderNumber: '1', company: 'Example BV', vatNumber: 'XX000000002' })
  })

  it('is none when no order gave both a company and a VAT number', () => {
    expect(businessSuggestion([order('1', 'Example BV', ''), order('2', '', 'XX000000001')])).toBeNull()
  })
})

describe('MaybeCompanyHint', () => {
  it('says nothing for a company, or a private customer without a company name or a business order', () => {
    const { container, rerender } = render(<MaybeCompanyHint customer={customer({ customer_type: 'company', company_name: 'Example BV' })}
      orders={[order('1', 'Example BV', 'XX000000001')]} onMakeCompany={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<MaybeCompanyHint customer={customer({ customer_type: 'private' })} orders={[order('1', 'Example BV', '')]} onMakeCompany={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('names the company of a private customer, and makes it a company on request', async () => {
    const onMakeCompany = vi.fn().mockResolvedValue({})
    render(<MaybeCompanyHint customer={customer({ customer_type: 'private', company_name: 'Example BV' })} onMakeCompany={onMakeCompany} />)
    expect(screen.getByText(/Example BV/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Make it a company' }))
    expect(onMakeCompany).toHaveBeenCalledWith({})
  })

  it('suggests a business from an order with a company and a VAT number, and takes both on request', async () => {
    const onMakeCompany = vi.fn().mockResolvedValue({})
    render(<MaybeCompanyHint customer={customer({ customer_type: 'private' })} orders={[order('CO-7', 'Example BV', 'XX000000001')]}
      onMakeCompany={onMakeCompany} />)
    expect(screen.getByText(/CO-7.*Example BV.*XX000000001/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Make it a company' }))
    expect(onMakeCompany).toHaveBeenCalledWith({ company_name: 'Example BV', vat_number: 'XX000000001' })
  })

  it("keeps a customer's own VAT number", async () => {
    const onMakeCompany = vi.fn().mockResolvedValue({})
    render(<MaybeCompanyHint customer={customer({ customer_type: 'private', vat_number: 'XX000000009' })}
      orders={[order('CO-7', 'Example BV', 'XX000000001')]} onMakeCompany={onMakeCompany} />)
    await userEvent.click(screen.getByRole('button', { name: 'Make it a company' }))
    expect(onMakeCompany).toHaveBeenCalledWith({ company_name: 'Example BV' })
  })
})
