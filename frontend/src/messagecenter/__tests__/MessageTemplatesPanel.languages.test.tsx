// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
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
  EmailDesignEditor: ({ template, language, languageSwitch }: { template: MessageTemplate; language: string; languageSwitch: React.ReactNode }) => (
    <div data-testid="design-editor">{template.id}:{language}:{template.subject}{languageSwitch}</div>
  ),
}))

import * as messagecenterApi from '../api'

// A Portuguese shop (made-up data): its built-ins come in Portuguese.
const shippedDefault: MessageTemplateDefault = {
  key: 'order_shipped', trigger_subject: 'storefront.order.placed', name: 'Pedido enviado', description: 'Enviado quando o pedido sai.',
  category: 'purchase', channels: ['email', 'whatsapp'], subject: 'Pedido enviado', body: '<p>Enviado</p>', text_body: 'Enviado!',
  text_language: 'pt-BR',
  texts: {
    'pt-BR': { subject: 'Pedido enviado', body: '<p>Enviado</p>', text_body: 'Enviado!' },
    en: { subject: 'Order shipped', body: '<p>Shipped</p>', text_body: 'Shipped!' },
    nl: { subject: 'Bestelling verzonden', body: '<p>Verzonden</p>', text_body: 'Verzonden!' },
  },
}

function template(overrides: Partial<MessageTemplate> = {}): MessageTemplate {
  return {
    id: 'template-1', name: 'Pedido enviado', category: 'purchase', channels: ['email', 'whatsapp'],
    subject: 'Pedido enviado', body: '<p>Enviado</p>', text_body: 'Enviado!', enabled: true, default_key: 'order_shipped',
    text_language: 'pt-BR',
    translations: { en: { subject: 'Order shipped', body: '<p>Shipped</p>', text_body: 'Shipped!' } },
    created_at: '2026-06-01T00:00:00Z', updated_at: '2026-06-01T00:00:00Z',
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(messagecenterApi.listMessageTemplates).mockResolvedValue([template()])
  vi.mocked(messagecenterApi.listMessageTemplateDefaults).mockResolvedValue([shippedDefault])
  vi.mocked(messagecenterApi.updateMessageTemplate).mockResolvedValue(template())
})

describe('MessageTemplatesPanel languages', () => {
  it('the list says which languages a template has no words in', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center')
    expect(await screen.findByText('Missing: Dutch')).toBeInTheDocument()
  })

  it('has a tab per language, its own language first selected, and marks the missing one', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/template-1')

    const pt = await screen.findByRole('tab', { name: /Portuguese/ })
    expect(pt).toHaveAttribute('aria-selected', 'true')
    expect(pt).toHaveTextContent('main')
    expect(screen.getByRole('tab', { name: /Dutch/ })).toHaveTextContent('missing')
    expect(screen.getByRole('tab', { name: /English/ })).not.toHaveTextContent('missing')
    expect(screen.getByLabelText('Subject (email only)')).toHaveValue('Pedido enviado')

    await userEvent.click(screen.getByRole('tab', { name: /English/ }))
    expect(screen.getByRole('tab', { name: /English/ })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByLabelText('Subject (email only)')).toHaveValue('Order shipped')
    expect(screen.getByLabelText('WhatsApp / SMS text')).toHaveValue('Shipped!')
  })

  it('a missing language can start from the built-in text, and saves as a translation', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/template-1')
    await userEvent.click(await screen.findByRole('tab', { name: /Dutch/ }))

    expect(screen.getByText(/customers who read it get the whole message in the shop's language/)).toBeInTheDocument()
    expect(screen.getByLabelText('Subject (email only)')).toHaveValue('')
    await userEvent.click(screen.getByRole('button', { name: 'Start from the built-in text' }))
    expect(screen.getByLabelText('Subject (email only)')).toHaveValue('Bestelling verzonden')
    expect(screen.getByRole('tab', { name: /Dutch/ })).not.toHaveTextContent('missing')

    await userEvent.click(screen.getByText('Save changes'))
    await waitFor(() => expect(messagecenterApi.updateMessageTemplate).toHaveBeenCalledWith('test-token', 'template-1', expect.objectContaining({
      subject: 'Pedido enviado', body: '<p>Enviado</p>', text_body: 'Enviado!', text_language: 'pt-BR',
      translations: {
        en: { subject: 'Order shipped', body: '<p>Shipped</p>', text_body: 'Shipped!' },
        nl: { subject: 'Bestelling verzonden', body: '<p>Verzonden</p>', text_body: 'Verzonden!' },
      },
    })))
  })

  it('a language emptied again is left out: missing, not saved', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/template-1')
    await userEvent.click(await screen.findByRole('tab', { name: /English/ }))
    await userEvent.clear(screen.getByLabelText('Subject (email only)'))
    await userEvent.clear(screen.getByLabelText('Body'))
    await userEvent.clear(screen.getByLabelText('WhatsApp / SMS text'))
    expect(screen.getByRole('tab', { name: /English/ })).toHaveTextContent('missing')

    await userEvent.click(screen.getByText('Save changes'))
    await waitFor(() => expect(messagecenterApi.updateMessageTemplate).toHaveBeenCalledWith('test-token', 'template-1',
      expect.objectContaining({ text_language: 'pt-BR', translations: {} })))
  })

  it('a template saved before languages is in the shop language', async () => {
    vi.mocked(messagecenterApi.listMessageTemplates).mockResolvedValue([template({ text_language: '', translations: {}, default_key: undefined })])
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/template-1')
    expect(await screen.findByRole('tab', { name: /Portuguese/ })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tab', { name: /Portuguese/ })).toHaveTextContent('main')
    // No built-in to start from.
    await userEvent.click(screen.getByRole('tab', { name: /Dutch/ }))
    expect(screen.queryByRole('button', { name: 'Start from the built-in text' })).not.toBeInTheDocument()
  })

  it('a new template starting from a built-in gets every language', async () => {
    vi.mocked(messagecenterApi.createMessageTemplate).mockResolvedValue(template({ id: 'template-new' }))
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/new')
    await screen.findByRole('option', { name: 'Pedido enviado' })
    await userEvent.selectOptions(screen.getByLabelText('Start from'), 'order_shipped')
    await userEvent.click(screen.getByText('Create template'))

    await waitFor(() => expect(messagecenterApi.createMessageTemplate).toHaveBeenCalledWith('test-token', expect.objectContaining({
      subject: 'Pedido enviado', text_language: 'pt-BR', default_key: 'order_shipped',
      translations: {
        en: { subject: 'Order shipped', body: '<p>Shipped</p>', text_body: 'Shipped!' },
        nl: { subject: 'Bestelling verzonden', body: '<p>Verzonden</p>', text_body: 'Verzonden!' },
      },
    })))
  })

  it('the visual editor designs the language in ?lang=, its own by default', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/template-1/design')
    expect(await screen.findByTestId('design-editor')).toHaveTextContent('template-1:pt-BR:Pedido enviado')
  })

  it('the visual editor in another language edits that language', async () => {
    renderAt(<MessageTemplatesPanel />, '/message-center', '/message-center/templates/template-1/design?lang=en')
    expect(await screen.findByTestId('design-editor')).toHaveTextContent('template-1:en:Order shipped')
    await userEvent.selectOptions(screen.getByLabelText('Language'), 'nl')
    expect(await screen.findByTestId('design-editor')).toHaveTextContent('template-1:nl:')
  })
})
