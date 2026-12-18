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
}))

vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../../invoices/api', () => ({ getInvoice: vi.fn(() => new Promise(() => {})) }))

import * as api from '../../api'

function entry(overrides: Partial<SentEmailSummary> = {}): SentEmailSummary {
  return {
    id: 'e1', source: 'automation', recipient: 'ana@example.com', subject: 'Order #1001 confirmed', status: 'sent', reason: '',
    rule_id: 'r1', template_id: 't1', trigger_subject: 'storefront.order.placed', invoice_id: '', invoice_number: '', credit_note: false,
    created_at: '2026-10-12T09:30:00Z', ...overrides,
  }
}

function page(items: SentEmailSummary[], total = items.length): SentEmailList {
  return { items, total, page: 1, per_page: 50 }
}

beforeEach(() => {
  vi.clearAllMocks()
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
    expect(screen.getByText('3 emails')).toBeInTheDocument()
    expect(screen.getByText('550 mailbox unavailable')).toBeInTheDocument()
    expect(screen.getByText('Nobody to send to (no customer email and no extra recipients)')).toBeInTheDocument()
    expect(screen.getByRole('cell', { name: 'Staff notification' })).toBeInTheDocument()
    expect(api.listSentEmails).toHaveBeenCalledWith('tok', expect.objectContaining({ page: 1, per_page: 50 }))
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
})
