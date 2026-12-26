// @vitest-environment jsdom
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import type { SentEmailSummary } from '../../types'

vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: 'customer_owner' } }) }))
vi.mock('../../api', () => ({ listSentEmails: vi.fn() }))
vi.mock('../../../oms/api', () => ({ getSalesOrder: vi.fn(() => new Promise(() => {})) }))

import * as api from '../../api'
import { SentMessagesCard } from '../SentMessagesCard'

function message(overrides: Partial<SentEmailSummary> = {}): SentEmailSummary {
  return {
    id: 'm1', source: 'order', channel: 'email', recipient: 'ana@example.com', subject: 'Order 1042 confirmed', status: 'sent', reason: '',
    rule_id: '', template_id: '', trigger_subject: '', invoice_id: '', invoice_number: '', credit_note: false,
    quote_id: '', quote_number: '', sales_order_id: 'so-1', order_number: '1042', customer_id: 'c-1', customer_name: 'Ana Silva', sent_by: '', language: '',
    created_at: '2026-12-20T10:00:00Z', reads: [], ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listSentEmails).mockResolvedValue({
    items: [
      message(),
      message({ id: 'm2', channel: 'whatsapp', source: 'order_update', recipient: '+31612345678', subject: 'Your order is on its way', status: 'unknown' }),
    ],
    total: 12, page: 1, per_page: 10,
  })
})

describe('SentMessagesCard', () => {
  it("lists an order's messages, each opening in the Sent list, without linking the order back to itself", async () => {
    const { router } = renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')

    const first = await screen.findByRole('link', { name: 'Order 1042 confirmed' })
    expect(api.listSentEmails).toHaveBeenCalledWith('tok', { sales_order_id: 'so-1', page: 1, per_page: 10 })
    expect(first).toHaveAttribute('href', '/message-center/sent/m1')
    const whatsapp = screen.getByRole('link', { name: 'Your order is on its way' }).closest('li') as HTMLElement
    expect(within(whatsapp).getByText('WhatsApp')).toBeInTheDocument()
    expect(within(whatsapp).getByText('+31612345678', { exact: false })).toBeInTheDocument()
    expect(within(whatsapp).getByText('Unknown')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Order 1042' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Ana Silva' })).not.toBeInTheDocument()
    expect(first.closest('[aria-describedby]')).toBeNull()
    expect(screen.getByText('Showing 2 of 12')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'See all' })).toHaveAttribute('href', '/message-center/sent?sales_order_id=so-1')

    await userEvent.click(first)
    expect(router.state.location.pathname).toBe('/message-center/sent/m1')
  })

  it("lists a customer's messages with links to their orders, not to the customer", async () => {
    renderAt(<SentMessagesCard filter={{ customer_id: 'c-1' }} />, '/customers/c-1')

    await screen.findByRole('link', { name: 'Order 1042 confirmed' })
    expect(api.listSentEmails).toHaveBeenCalledWith('tok', { customer_id: 'c-1', page: 1, per_page: 10 })
    expect(screen.getAllByRole('link', { name: 'Order 1042' })[0]).toHaveAttribute('href', '/sales-orders/so-1')
    expect(screen.queryByRole('link', { name: 'Ana Silva' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'See all' })).toHaveAttribute('href', '/message-center/sent?customer_id=c-1')
  })

  it('says when nothing was sent', async () => {
    vi.mocked(api.listSentEmails).mockResolvedValue({ items: [], total: 0, page: 1, per_page: 10 })
    renderAt(<SentMessagesCard filter={{ customer_id: 'c-1' }} />, '/customers/c-1')

    expect(await screen.findByText('No messages sent yet.')).toBeInTheDocument()
  })

  it('shows a failed read', async () => {
    vi.mocked(api.listSentEmails).mockRejectedValue(new Error('offline'))
    renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')

    expect(await screen.findByRole('alert')).toHaveTextContent('offline')
  })

  it('shows "Read on" for a message a read receipt says was read, and only "Sent" otherwise', async () => {
    vi.mocked(api.listSentEmails).mockResolvedValue({
      items: [
        message({ reads: [{ recipient: 'ana@example.com', read_at: '2026-12-20T11:00:00Z' }] }),
        message({ id: 'm2', subject: 'Invoice 2026-0001', source: 'invoice' }),
      ],
      total: 2, page: 1, per_page: 10,
    })
    renderAt(<SentMessagesCard filter={{ sales_order_id: 'so-1' }} />, '/sales-orders/so-1')

    const read = (await screen.findByRole('link', { name: 'Order 1042 confirmed' })).closest('li') as HTMLElement
    expect(within(read).getByText('Sent')).toBeInTheDocument()
    expect(within(read).getByText(/^Read on /)).toBeInTheDocument()
    const notYet = screen.getByRole('link', { name: 'Invoice 2026-0001' }).closest('li') as HTMLElement
    expect(within(notYet).getByText('Sent')).toBeInTheDocument()
    expect(within(notYet).queryByText(/Read/)).not.toBeInTheDocument()
    expect(screen.queryByText(/not read/i)).not.toBeInTheDocument()
  })
})
