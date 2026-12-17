// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'

vi.mock('../../search/api', () => ({ globalSearch: vi.fn(async () => ({
  products: [], suppliers: [], sales_orders: [], customers: [{ id: 'c-2', first_name: 'Jan', last_name: 'Voorbeeld', email: 'jan@example.com' }],
})) }))
import { OrderBillTo } from '../OrderBillTo'
import type { SalesOrder } from '../types'

const order = (over: Partial<SalesOrder> = {}) => ({
  id: 'so-1', customer_id: 'c-1',
  billing: { first_name: 'Ana', last_name: 'Souza', address_1: 'Kade 9', postcode: '3011AA', city: 'Rotterdam', email: 'ana@example.com' },
  ...over,
}) as SalesOrder

beforeEach(() => vi.clearAllMocks())

function renderBillTo(o: SalesOrder, onChangeCustomer?: (id: string) => Promise<unknown>) {
  render(<MemoryRouter><OrderBillTo token="tok" order={o} onChangeCustomer={onChangeCustomer} /></MemoryRouter>)
}

async function pickJan() {
  fireEvent.click(screen.getByRole('button', { name: 'Change' }))
  fireEvent.change(screen.getByRole('textbox', { name: 'Customer' }), { target: { value: 'jan' } })
  fireEvent.click(await screen.findByRole('button', { name: /Jan Voorbeeld/ }))
}

describe('OrderBillTo', () => {
  it('shows the billing address with the name linking to the customer, and the email', () => {
    renderBillTo(order())
    expect(screen.getByRole('link', { name: 'Ana Souza' })).toHaveAttribute('href', '/customers/c-1')
    expect(screen.getByText('Kade 9')).toBeInTheDocument()
    expect(screen.getByText('ana@example.com')).toBeInTheDocument()
  })

  it('shows the VAT number the buyer gave on the order', () => {
    renderBillTo(order({ billing: { company: 'Example Shop B.V.', address_1: 'Kade 9', vat_number: 'XX000000001' } }))
    expect(screen.getByText('VAT number: XX000000001')).toBeInTheDocument()
  })

  it('shows no VAT number line when the order has none', () => {
    renderBillTo(order())
    expect(screen.queryByText(/VAT number/)).not.toBeInTheDocument()
  })

  it("names a company customer's order by its company", () => {
    renderBillTo(order({ billing: { company: 'Example Shop B.V.', address_1: 'Kade 9' } }))
    expect(screen.getByRole('link', { name: 'Example Shop B.V.' })).toHaveAttribute('href', '/customers/c-1')
  })

  it('shows the name as plain text for a guest order', () => {
    renderBillTo(order({ customer_id: null }))
    expect(screen.queryByRole('link', { name: 'Ana Souza' })).not.toBeInTheDocument()
    expect(screen.getByText('Ana Souza')).toBeInTheDocument()
  })

  it('offers no change when the order cannot change its customer', () => {
    renderBillTo(order())
    expect(screen.queryByRole('button', { name: 'Change' })).not.toBeInTheDocument()
  })

  it('picking another customer saves it right away and closes the search', async () => {
    const onChange = vi.fn(async () => {})
    renderBillTo(order(), onChange)
    await pickJan()

    await waitFor(() => expect(onChange).toHaveBeenCalledWith('c-2'))
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Customer' })).not.toBeInTheDocument())
    expect(screen.getByRole('button', { name: 'Change' })).toBeInTheDocument()
  })

  it('Cancel closes the search without saving', () => {
    const onChange = vi.fn(async () => {})
    renderBillTo(order(), onChange)
    fireEvent.click(screen.getByRole('button', { name: 'Change' }))
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(onChange).not.toHaveBeenCalled()
    expect(screen.queryByRole('textbox', { name: 'Customer' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Ana Souza' })).toBeInTheDocument()
  })

  it('a failed save keeps the search open with the reason', async () => {
    const onChange = vi.fn(async () => { throw new Error('boom') })
    renderBillTo(order(), onChange)
    await pickJan()

    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
    expect(screen.getByRole('textbox', { name: 'Customer' })).toBeInTheDocument()
  })

  it('an order without a customer offers to choose one', async () => {
    const onChange = vi.fn(async () => {})
    renderBillTo(order({ customer_id: null, billing: {} }), onChange)
    fireEvent.click(screen.getByRole('button', { name: 'Choose a customer' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Customer' }), { target: { value: 'jan' } })
    fireEvent.click(await screen.findByRole('button', { name: /Jan Voorbeeld/ }))

    await waitFor(() => expect(onChange).toHaveBeenCalledWith('c-2'))
  })
})
