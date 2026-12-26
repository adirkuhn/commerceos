// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { acceptConfirm } from '../../../test/confirm'
import { expectHoverCard } from '../../../test/hoverCard'
import SentEmailsPanel from '../SentEmailsPanel'
import type { SentEmail, SentEmailList, SentEmailSummary } from '../../types'

vi.mock('../../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'tok', user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../../api', () => ({
  listSentEmails: vi.fn(),
  getSentEmail: vi.fn(),
  deleteSentEmail: vi.fn(),
  deleteSentEmails: vi.fn(),
  getSentEmailSettings: vi.fn(),
  updateSentEmailSettings: vi.fn(),
  getReadReceiptSettings: vi.fn(),
  updateReadReceiptSettings: vi.fn(),
}))
vi.mock('../../../team/api', () => ({ listMembers: vi.fn(() => Promise.resolve([{ user_id: 'u-1', first_name: 'Sam', last_name: 'Staff', email: 'sam@example.com' }])) }))

vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../../invoices/api', () => ({ getInvoice: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../../oms/api', () => ({ getSalesOrder: vi.fn(() => new Promise(() => {})) }))

import * as api from '../../api'

function entry(overrides: Partial<SentEmailSummary> = {}): SentEmailSummary {
  return {
    id: 'e1', source: 'automation', channel: 'email', recipient: 'ana@example.com', subject: 'Order #1001 confirmed', status: 'sent', reason: '',
    rule_id: 'r1', template_id: 't1', trigger_subject: 'storefront.order.placed', invoice_id: '', invoice_number: '', credit_note: false,
    quote_id: '', quote_number: '', sales_order_id: '', order_number: '', customer_id: '', customer_name: '', sent_by: '', language: '',
    created_at: '2026-10-12T09:30:00Z', reads: [], ...overrides,
  }
}

function page(items: SentEmailSummary[], total = items.length): SentEmailList {
  return { items, total, page: 1, per_page: 50 }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getSentEmailSettings).mockResolvedValue({ keep_days: null })
  vi.mocked(api.getReadReceiptSettings).mockResolvedValue({ ask: true, address: '', sender_address: 'hello@shop.example.com', email_in_on: true })
  vi.mocked(api.listSentEmails).mockResolvedValue(page([
    entry(),
    entry({ id: 'e2', status: 'failed', reason: '550 mailbox unavailable', subject: 'Stock report', source: 'notification' }),
    entry({ id: 'e3', status: 'skipped', reason: 'no_recipient', recipient: '', subject: 'Status update' }),
  ]))
})

describe('SentEmailsPanel', () => {
  it('lists the history with status, source and why an email failed or was skipped', async () => {
    renderAt(<SentEmailsPanel />, '/message-center/sent')

    expect(await screen.findByText('Order #1001 confirmed')).toBeInTheDocument()
    expect(screen.getByText('3 messages')).toBeInTheDocument()
    expect(screen.getByText('550 mailbox unavailable')).toBeInTheDocument()
    expect(screen.getByText('Nobody to send to (no customer email and no extra recipients)')).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: 'Staff notification' })).toBeInTheDocument()
    expect(api.listSentEmails).toHaveBeenCalledWith('tok', expect.objectContaining({ page: 1, per_page: 50 }))
  })

  it('shows the language each message was written in', async () => {
    vi.mocked(api.listSentEmails).mockResolvedValue(page([
      entry({ id: 'e1', subject: 'Pedido confirmado', language: 'pt-BR' }),
      entry({ id: 'e2', subject: 'Bestelling bevestigd', language: 'nl' }),
      entry({ id: 'e3', subject: 'Old message', language: '' }),
    ]))
    renderAt(<SentEmailsPanel />, '/message-center/sent')

    expect(await screen.findByRole('columnheader', { name: 'Language' })).toBeInTheDocument()
    expect(screen.getByRole('row', { name: /Pedido confirmado/ })).toHaveTextContent('Portuguese')
    expect(screen.getByRole('row', { name: /Bestelling bevestigd/ })).toHaveTextContent('Dutch')
    expect(screen.getByRole('row', { name: /Old message/ })).toHaveTextContent('—')
  })

  it('filters live in the URL and go to the API', async () => {
    const { router } = renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent?page=2')
    await screen.findByText('Order #1001 confirmed')

    await userEvent.selectOptions(screen.getByLabelText('Status'), 'failed')

    await waitFor(() => expect(api.listSentEmails).toHaveBeenLastCalledWith('tok', expect.objectContaining({ status: 'failed', page: 1 })))
    expect(router.state.location.search).toBe('?status=failed')
  })

  it('a date filter covers whole days', async () => {
    renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent?from=2026-10-01&to=2026-10-01')

    await waitFor(() => expect(api.listSentEmails).toHaveBeenCalled())
    const filter = vi.mocked(api.listSentEmails).mock.calls[0][1]
    expect(new Date(filter.to!).getTime() - new Date(filter.from!).getTime()).toBe(24 * 60 * 60 * 1000)
  })

  it('deletes the selected emails after asking', async () => {
    vi.mocked(api.deleteSentEmails).mockResolvedValue({ deleted: 2 })
    renderAt(<SentEmailsPanel />, '/message-center/sent')
    await screen.findByText('Order #1001 confirmed')

    await userEvent.click(screen.getByLabelText('Select “Order #1001 confirmed”'))
    await userEvent.click(screen.getByLabelText('Select “Stock report”'))
    await userEvent.click(screen.getByText('Delete 2'))
    await acceptConfirm()

    await waitFor(() => expect(api.deleteSentEmails).toHaveBeenCalledWith('tok', ['e1', 'e2']))
    await waitFor(() => expect(api.listSentEmails).toHaveBeenCalledTimes(2))
  })

  it('a list error is shown', async () => {
    vi.mocked(api.listSentEmails).mockRejectedValue(new Error('offline'))
    renderAt(<SentEmailsPanel />, '/message-center/sent')

    expect(await screen.findByRole('alert')).toHaveTextContent('offline')
  })

  it('opening a row shows the email as sent, and it can be deleted', async () => {
    const email: SentEmail = { ...entry(), html_body: '<p>Hi Ana</p>' }
    vi.mocked(api.getSentEmail).mockResolvedValue(email)
    vi.mocked(api.deleteSentEmail).mockResolvedValue(null)
    const { router } = renderAt(<SentEmailsPanel />, '/message-center/sent')

    await userEvent.click(await screen.findByText('Order #1001 confirmed'))

    expect(router.state.location.pathname).toBe('/message-center/sent/e1')
    const frame = await screen.findByTitle('Email as sent')
    expect(frame).toHaveAttribute('srcdoc', '<p>Hi Ana</p>')
    expect(frame).toHaveAttribute('sandbox', '')
    expect(screen.getByText(/Storefront order placed/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: /Delete/ }))
    await acceptConfirm()
    await waitFor(() => expect(api.deleteSentEmail).toHaveBeenCalledWith('tok', 'e1'))
    await waitFor(() => expect(router.state.location.pathname).toBe('/message-center/sent'))
  })

  it('a skipped email has no body to show', async () => {
    vi.mocked(api.getSentEmail).mockResolvedValue({ ...entry({ status: 'skipped', reason: 'template_disabled' }), html_body: '' })
    renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent/e3')

    expect(await screen.findByText('Nothing was sent, so there is no message to show.')).toBeInTheDocument()
    const status = screen.getByText('Status').nextElementSibling as HTMLElement
    expect(within(status).getByText(/The template is switched off/)).toBeInTheDocument()
  })

  describe('invoice emails', () => {
    const invoiceEmail = (overrides: Partial<SentEmailSummary> = {}) => entry({
      id: 's1', source: 'invoice', recipient: 'billing@example.com, jan@example.com', subject: 'Factuur 2026-0001', status: 'sent',
      rule_id: '', template_id: '', trigger_subject: '', invoice_id: 'inv-1', invoice_number: '2026-0001', ...overrides,
    })

    beforeEach(() => {
      vi.mocked(api.listSentEmails).mockResolvedValue(page([
        invoiceEmail({ id: 's3', status: 'scheduled', subject: 'Factuur {invoice_number}', recipient: 'later@example.com' }),
        invoiceEmail(),
        invoiceEmail({ id: 's2', status: 'failed', credit_note: true, invoice_id: 'inv-2', invoice_number: '2026-0002', subject: 'Creditnota 2026-0002' }),
        invoiceEmail({ id: 's4', status: 'unknown', subject: 'Factuur 2026-0003', invoice_number: '2026-0003' }),
        invoiceEmail({ id: 's5', recipient: '', subject: '', invoice_number: '2026-0004' }),
        entry(),
      ]))
    })

    it('lists them with whom, status and a link to the invoice', async () => {
      renderAt(<SentEmailsPanel />, '/message-center/sent')

      expect(await screen.findByText('Factuur 2026-0001')).toBeInTheDocument()
      const sent = screen.getByText('Factuur 2026-0001').closest('tr') as HTMLElement
      expect(within(sent).getByText('billing@example.com, jan@example.com')).toBeInTheDocument()
      expect(within(sent).getByRole('link', { name: 'Invoice 2026-0001' })).toHaveAttribute('href', '/invoices/inv-1')
      expect(screen.getByRole('link', { name: 'Credit note 2026-0002' })).toHaveAttribute('href', '/invoices/inv-2')
      const scheduled = screen.getByText('Factuur {invoice_number}').closest('tr') as HTMLElement
      expect(within(scheduled).getByText('Scheduled')).toBeInTheDocument()
      const failed = screen.getByText('Creditnota 2026-0002').closest('tr') as HTMLElement
      expect(within(failed).getByText('Failed')).toBeInTheDocument()
      expect(screen.getByText('It may or may not have gone out. Check before sending again.')).toBeInTheDocument()
      const legacy = screen.getByRole('link', { name: 'Invoice 2026-0004' }).closest('tr') as HTMLElement
      expect(within(legacy).getAllByText('—').length).toBeGreaterThan(0)
    })

    it("shows an invoice's card on its link, without opening the email", async () => {
      const { router } = renderAt(<SentEmailsPanel />, '/message-center/sent')
      const row = (await screen.findByText('Factuur 2026-0001')).closest('tr') as HTMLElement
      const link = within(row).getByRole('link', { name: 'Invoice 2026-0001' })

      await expectHoverCard(link, '/invoices/inv-1')
      await userEvent.click(link)
      expect(router.state.location.pathname).toBe('/invoices/inv-1')
    })

    it('says why one failed', async () => {
      vi.mocked(api.listSentEmails).mockResolvedValue(page([
        invoiceEmail({ id: 's2', status: 'failed', subject: 'Factuur 2026-0002', reason: 'smtp.Client.Send: 550 mailbox unavailable' }),
      ]))
      renderAt(<SentEmailsPanel />, '/message-center/sent')

      const failed = (await screen.findByText('Factuur 2026-0002')).closest('tr') as HTMLElement
      expect(within(failed).getByText('smtp.Client.Send: 550 mailbox unavailable')).toBeInTheDocument()
    })

    it('cannot be selected for deleting: they stay with the invoice', async () => {
      renderAt(<SentEmailsPanel />, '/message-center/sent')
      await screen.findByText('Factuur 2026-0001')

      expect(screen.queryByLabelText('Select “Factuur 2026-0001”')).not.toBeInTheDocument()
      expect(screen.getByLabelText('Select “Order #1001 confirmed”')).toBeInTheDocument()
    })

    it('the source filter offers invoices', async () => {
      renderAt(<SentEmailsPanel />, '/message-center/sent')
      await screen.findByText('Factuur 2026-0001')

      await userEvent.selectOptions(screen.getByLabelText('Source'), 'invoice')

      await waitFor(() => expect(api.listSentEmails).toHaveBeenLastCalledWith('tok', expect.objectContaining({ source: 'invoice' })))
    })

    it('opening one shows its message and the invoice, without delete', async () => {
      vi.mocked(api.getSentEmail).mockResolvedValue({ ...invoiceEmail(), html_body: '<p>Hallo</p>' })
      const { router } = renderAt(<SentEmailsPanel />, '/message-center/sent')

      await userEvent.click(await screen.findByText('Factuur 2026-0001'))

      expect(router.state.location.pathname).toBe('/message-center/sent/s1')
      expect(await screen.findByTitle('Email as sent')).toHaveAttribute('srcdoc', '<p>Hallo</p>')
      await expectHoverCard(screen.getByRole('link', { name: 'Invoice 2026-0001' }), '/invoices/inv-1')
      expect(screen.getByText('The invoice PDF was attached.')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /Delete/ })).not.toBeInTheDocument()
    })

    it('one sent before emails were kept says so', async () => {
      vi.mocked(api.getSentEmail).mockResolvedValue({ ...invoiceEmail({ recipient: '', subject: '' }), html_body: '' })
      renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent/s1')

      expect(await screen.findByText('This email was sent before invoice emails were kept, so its recipients and message are not known.')).toBeInTheDocument()
    })
  })

  describe('every message: email and WhatsApp', () => {
    const whatsapp = (overrides: Partial<SentEmailSummary> = {}) => entry({
      id: 'w1', source: 'order_update', channel: 'whatsapp', recipient: '+31612345678', subject: 'Your order 1042 is on its way',
      rule_id: '', template_id: '', trigger_subject: '', sales_order_id: 'so-1', order_number: '1042', customer_id: 'c-1', customer_name: 'Ana Silva',
      ...overrides,
    })

    beforeEach(() => {
      vi.mocked(api.listSentEmails).mockResolvedValue(page([
        whatsapp(),
        entry({ id: 'q1', source: 'quote', subject: 'Your quote', quote_id: 'qu-7', quote_number: 'Q-7', customer_id: 'c-1', customer_name: 'Ana Silva', rule_id: '', template_id: '', trigger_subject: '' }),
        entry({ id: 'p1', source: 'payment_reminder', subject: 'Reminder', status: 'unknown', invoice_id: 'inv-9', invoice_number: '2026-0009' }),
        whatsapp({ id: 'w2', source: 'whatsapp_bot', subject: 'Hi! How can I help?', sales_order_id: '', order_number: '', status: 'sending' }),
      ]))
    })

    it('shows each message\'s channel, source and links to its order, customer, quote and invoice', async () => {
      renderAt(<SentEmailsPanel />, '/message-center/sent')

      const row = (await screen.findByText('Your order 1042 is on its way')).closest('tr') as HTMLElement
      expect(within(row).getByText('WhatsApp')).toBeInTheDocument()
      expect(within(row).getByText('Order update')).toBeInTheDocument()
      expect(within(row).getByRole('link', { name: 'Order 1042' })).toHaveAttribute('href', '/sales-orders/so-1')
      expect(within(row).getByRole('link', { name: 'Ana Silva' })).toHaveAttribute('href', '/customers/c-1')
      const quote = screen.getByText('Your quote').closest('tr') as HTMLElement
      expect(within(quote).getByText('Email')).toBeInTheDocument()
      expect(within(quote).getByRole('link', { name: 'Quote Q-7' })).toHaveAttribute('href', '/quotes/qu-7')
      expect(within(quote).queryByLabelText('Select “Your quote”')).not.toBeInTheDocument()
      const reminder = screen.getByText('Reminder').closest('tr') as HTMLElement
      expect(within(reminder).getByText('Payment reminder')).toBeInTheDocument()
      expect(within(reminder).getByRole('link', { name: 'Invoice 2026-0009' })).toHaveAttribute('href', '/invoices/inv-9')
      expect(within(reminder).getByText('Unknown')).toHaveAttribute('title', expect.stringContaining('never sent again by itself'))
      const bot = screen.getByText('Hi! How can I help?').closest('tr') as HTMLElement
      expect(within(bot).getByText('WhatsApp assistant')).toBeInTheDocument()
      expect(within(bot).getByText('Sending')).toHaveAttribute('title', 'Saved and going out now.')
      expect(within(bot).getByLabelText('Select “Hi! How can I help?”')).toBeInTheDocument()
    })

    it('an order link shows its card and opens the order, not the message', async () => {
      const { router } = renderAt(<SentEmailsPanel />, '/message-center/sent')
      const row = (await screen.findByText('Your order 1042 is on its way')).closest('tr') as HTMLElement
      const link = within(row).getByRole('link', { name: 'Order 1042' })

      await expectHoverCard(link, '/sales-orders/so-1')
      await userEvent.click(link)
      expect(router.state.location.pathname).toBe('/sales-orders/so-1')
    })

    it('the channel filter lives in the URL and goes to the API', async () => {
      const { router } = renderAt(<SentEmailsPanel />, '/message-center/sent')
      await screen.findByText('Your order 1042 is on its way')

      await userEvent.selectOptions(screen.getByLabelText('Channel'), 'whatsapp')

      await waitFor(() => expect(api.listSentEmails).toHaveBeenLastCalledWith('tok', expect.objectContaining({ channel: 'whatsapp', page: 1 })))
      expect(router.state.location.search).toBe('?channel=whatsapp')
    })

    it('the source filter offers the new sources', async () => {
      renderAt(<SentEmailsPanel />, '/message-center/sent')
      await screen.findByText('Your order 1042 is on its way')

      const source = screen.getByLabelText('Source')
      for (const label of ['Quote', 'Order confirmation', 'Payment reminder', 'Signed quote', 'Order update', 'WhatsApp assistant']) {
        expect(within(source).getByRole('option', { name: label })).toBeInTheDocument()
      }
    })

    it('a deep link to one order lists its messages, names it in a chip that removes the filter, and does not link it again', async () => {
      vi.mocked(api.listSentEmails).mockResolvedValue(page([whatsapp()]))
      const { router } = renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent?sales_order_id=so-1')

      const row = (await screen.findByText('Your order 1042 is on its way')).closest('tr') as HTMLElement
      expect(api.listSentEmails).toHaveBeenCalledWith('tok', expect.objectContaining({ sales_order_id: 'so-1' }))
      expect(within(row).queryByRole('link', { name: 'Order 1042' })).not.toBeInTheDocument()
      expect(within(row).getByRole('link', { name: 'Ana Silva' })).toBeInTheDocument()

      await userEvent.click(screen.getByRole('button', { name: 'Remove filter: Order 1042' }))

      expect(router.state.location.search).toBe('')
      await waitFor(() => expect(api.listSentEmails).toHaveBeenLastCalledWith('tok', expect.objectContaining({ sales_order_id: undefined })))
    })

    it('a deep link to one customer names them in a chip', async () => {
      vi.mocked(api.listSentEmails).mockResolvedValue(page([whatsapp()]))
      renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent?customer_id=c-1')

      expect(await screen.findByRole('button', { name: 'Remove filter: Customer Ana Silva' })).toBeInTheDocument()
      expect(api.listSentEmails).toHaveBeenCalledWith('tok', expect.objectContaining({ customer_id: 'c-1' }))
      const row = screen.getByText('Your order 1042 is on its way').closest('tr') as HTMLElement
      expect(within(row).queryByRole('link', { name: 'Ana Silva' })).not.toBeInTheDocument()
    })

    it('a chip without a listed message still says what it filters', async () => {
      vi.mocked(api.listSentEmails).mockResolvedValue(page([]))
      renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent?sales_order_id=so-9')

      expect(await screen.findByRole('button', { name: 'Remove filter: This order' })).toBeInTheDocument()
    })

    it('opening a WhatsApp message shows it as sent, its channel, order, customer and who sent it', async () => {
      vi.mocked(api.getSentEmail).mockResolvedValue({ ...whatsapp({ sent_by: 'u-1' }), html_body: '<pre>Your order is on its way</pre>' })
      renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent/w1')

      expect(await screen.findByTitle('WhatsApp message as sent')).toHaveAttribute('srcdoc', '<pre>Your order is on its way</pre>')
      const channel = screen.getByText('Channel').nextElementSibling as HTMLElement
      expect(channel).toHaveTextContent('WhatsApp')
      expect(screen.getByRole('link', { name: 'Order 1042' })).toHaveAttribute('href', '/sales-orders/so-1')
      expect(screen.getByRole('link', { name: 'Ana Silva' })).toHaveAttribute('href', '/customers/c-1')
      expect(await screen.findByRole('link', { name: 'Sam Staff' })).toHaveAttribute('href', expect.stringContaining('u-1'))
      expect(screen.getByRole('button', { name: /Delete/ })).toBeInTheDocument()
    })

    it('a message an automation sent names nobody as its sender', async () => {
      vi.mocked(api.getSentEmail).mockResolvedValue({ ...whatsapp(), html_body: '<pre>x</pre>' })
      renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent/w1')

      await screen.findByTitle('WhatsApp message as sent')
      expect(screen.queryByText('Sent by')).not.toBeInTheDocument()
    })

    it('a quote email opens with its quote and without delete', async () => {
      vi.mocked(api.getSentEmail).mockResolvedValue({
        ...entry({ id: 'q1', source: 'quote', subject: 'Quote Q-7', quote_id: 'qu-7', quote_number: 'Q-7' }), html_body: '',
      })
      renderAt(<SentEmailsPanel />, '/message-center/sent', '/message-center/sent/q1')

      expect(await screen.findByRole('link', { name: 'Quote Q-7' })).toHaveAttribute('href', '/quotes/qu-7')
      expect(screen.getByText('This email was sent before its message was kept.')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /Delete/ })).not.toBeInTheDocument()
    })
  })

  it('shows who read a document email sent to several addresses', async () => {
    vi.mocked(api.listSentEmails).mockResolvedValue(page([
      entry({ id: 'e9', source: 'invoice', recipient: 'ana@example.com, bo@example.com', subject: 'Invoice 2026-0001',
        reads: [{ recipient: 'bo@example.com', read_at: '2026-12-21T08:00:00Z' }] }),
    ]))
    renderAt(<SentEmailsPanel />, '/message-center/sent')

    expect(await screen.findByText(/^Read by bo@example.com on /)).toBeInTheDocument()
    expect(screen.queryByText(/ana@example.com on/)).not.toBeInTheDocument()
    expect(screen.getByText('Read receipts', { exact: false, selector: 'summary' })).toBeInTheDocument()
  })
})
