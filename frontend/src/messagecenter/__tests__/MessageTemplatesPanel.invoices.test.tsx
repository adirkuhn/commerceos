// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderAt } from '../../test/renderAt'
import MessageTemplatesPanel from '../MessageTemplatesPanel'
import type { MessageTemplate, MessageTemplateDefault } from '../types'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../api', () => ({
  listMessageTemplates: vi.fn(),
  createMessageTemplate: vi.fn(),
  updateMessageTemplate: vi.fn(),
  deleteMessageTemplate: vi.fn(),
  resetMessageTemplate: vi.fn(),
  listMessageTemplateDefaults: vi.fn(),
  listMessageTriggers: vi.fn(),
}))

vi.mock('../design/EmailDesignEditor', () => ({
  EmailDesignEditor: ({ template }: { template: MessageTemplate }) => <div data-testid="design-editor">{template.id}</div>,
}))

import * as messagecenterApi from '../api'

const invoiceDue: MessageTemplate = {
  id: 't-due', name: 'Invoice to pay', category: 'invoices', channels: ['email'],
  subject: 'Invoice for your order #{{order_number}}', body: '<p>Hi</p>', enabled: true,
  text_language: 'en', translations: {}, default_key: 'invoice_due',
  sent_with: 'invoices', preview_trigger: 'documents.invoice.email_due',
  overridden_by: [{ workflow_id: 'wf-b2b', workflow_name: 'B2B', languages: ['nl', 'pt-BR'] }],
  created_at: '2026-06-01T00:00:00Z', updated_at: '2026-06-01T00:00:00Z',
}

const defaultOf = (key: string, category: MessageTemplateDefault['category'], name: string, sent_with?: MessageTemplateDefault['sent_with']): MessageTemplateDefault => ({
  key, trigger_subject: 'storefront.order.placed', name, description: '', category, channels: ['email'], subject: '', body: '', text_body: '', sent_with,
})

const orderDocument: MessageTemplate = {
  ...invoiceDue, id: 't-order', name: 'Order confirmation (PDF)', category: 'purchase', default_key: 'order_document',
  sent_with: 'orders', preview_trigger: 'documents.sales_order.email', overridden_by: [],
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(messagecenterApi.listMessageTemplates).mockResolvedValue([invoiceDue])
  vi.mocked(messagecenterApi.listMessageTemplateDefaults).mockResolvedValue([
    defaultOf('order_confirmation', 'purchase', 'Order confirmation'), defaultOf('invoice_due', 'invoices', 'Invoice to pay', 'invoices'),
    defaultOf('order_document', 'purchase', 'Order confirmation (PDF)', 'orders'),
  ])
})

describe('MessageTemplatesPanel document emails (#409)', () => {
  it('lists an invoice template as sent with the invoices, naming the workflows that override it', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center')

    expect(await screen.findByText('Sent with the invoices')).toBeInTheDocument()
    expect(screen.getByRole('rowheader', { name: /^Invoices/ })).toBeInTheDocument()
    const link = screen.getByRole('link', { name: 'B2B' })
    expect(link).toHaveAttribute('href', expect.stringContaining('wf-b2b'))
    expect(link.parentElement).toHaveTextContent('B2B (Dutch, Portuguese)')
  })

  it('editing one says what sends it and has no switch to turn it off', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center/templates/t-due')

    expect(await screen.findByText(/The invoices send this email themselves/)).toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Enabled' })).not.toBeInTheDocument()
  })

  it('a new template cannot start from a document email', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/new')

    await screen.findByRole('option', { name: 'Order confirmation' })
    expect(screen.queryByRole('option', { name: 'Invoice to pay' })).not.toBeInTheDocument()
    expect(screen.queryByRole('option', { name: 'Order confirmation (PDF)' })).not.toBeInTheDocument()
  })

  it('the order confirmation is sent with the orders', async () => {
    vi.mocked(messagecenterApi.listMessageTemplates).mockResolvedValue([orderDocument])

    renderAt(<MessageTemplatesPanel />, '/message-center/templates/t-order')

    expect(await screen.findByText(/The sales orders send this email themselves/)).toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Enabled' })).not.toBeInTheDocument()
  })
})
