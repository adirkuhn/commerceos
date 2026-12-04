// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { incomingDoc } from './fixtures'

vi.mock('../api', () => ({ listIncomingDeliveries: vi.fn(), setIncomingDelivery: vi.fn() }))
import * as api from '../api'
import { IncomingDelivery } from '../IncomingDelivery'

const deliveries = [
  { id: 'b-march', arrived_at: '2026-03-10T09:00:00Z', quantity: 60, value_minor: 60000, invoice_ids: [] },
  { id: 'b-april', arrived_at: '2026-04-08T09:00:00Z', quantity: 40, value_minor: 40000, invoice_ids: ['doc-other'] },
]

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listIncomingDeliveries).mockResolvedValue(deliveries)
})

describe('IncomingDelivery', () => {
  it("links a draft order invoice to one of the order's deliveries", async () => {
    const onChange = vi.fn()
    const doc = incomingDoc({ purchase_order_id: 'po-1' })
    vi.mocked(api.setIncomingDelivery).mockResolvedValue({ ...doc, delivery_id: 'b-march' })
    render(<IncomingDelivery token="t" doc={doc} draft onChange={onChange} />)

    const select = await screen.findByRole('combobox', { name: 'Delivery' })
    expect(screen.getByRole('option', { name: /40 units.*also on another invoice/ })).toBeInTheDocument()
    await userEvent.selectOptions(select, 'b-march')

    await waitFor(() => expect(api.setIncomingDelivery).toHaveBeenCalledWith('t', 'doc-1', 'b-march'))
    expect(onChange).toHaveBeenCalledWith('b-march')
  })

  it('unlinks with the first option', async () => {
    const doc = incomingDoc({ purchase_order_id: 'po-1', delivery_id: 'b-march' })
    vi.mocked(api.setIncomingDelivery).mockResolvedValue({ ...doc, delivery_id: null })
    render(<IncomingDelivery token="t" doc={doc} draft onChange={vi.fn()} />)
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Delivery' }), '')
    await waitFor(() => expect(api.setIncomingDelivery).toHaveBeenCalledWith('t', 'doc-1', null))
  })

  it('is read-only once booked', async () => {
    render(<IncomingDelivery token="t" doc={incomingDoc({ purchase_order_id: 'po-1', status: 'booked', delivery_id: 'b-march' })} draft={false} onChange={vi.fn()} />)
    expect(await screen.findByRole('combobox', { name: 'Delivery' })).toBeDisabled()
  })

  it('shows nothing for a document without an order', () => {
    const { container } = render(<IncomingDelivery token="t" doc={incomingDoc()} draft onChange={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()
    expect(api.listIncomingDeliveries).not.toHaveBeenCalled()
  })
})
