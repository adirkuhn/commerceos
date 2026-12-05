// @vitest-environment jsdom
import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Assistant from '../Assistant'
import * as api from '../../assistant/api'
import {
  aCustomerPreview, aDetail, aDraftUpdatePreview, aMessage, aProposedMessage, anInvoicePreview,
} from '../../assistant/__tests__/fixtures'
import type { AssistantProposal } from '../../assistant/types'
import { renderAt } from '../../test/renderAt'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: { role: 'customer_admin' }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
vi.mock('../../assistant/api')

beforeEach(() => {
  vi.mocked(api.listAssistantRequests).mockReset().mockResolvedValue({ requests: [], next_cursor: null })
  vi.mocked(api.getAssistantRequest).mockReset()
  vi.mocked(api.confirmAssistantProposal).mockReset()
})
afterEach(async () => { await act(async () => { await i18next.changeLanguage('en') }) })

const opening = aMessage({ seq: 1, content: 'Make an invoice for Example Bakery' })

function show(p: AssistantProposal) {
  vi.mocked(api.getAssistantRequest).mockResolvedValue(
    aDetail({ status: 'awaiting_confirmation' }, [opening, aProposedMessage(2, p.id)], [p]),
  )
  return renderAt(<Assistant />, '/assistant', '/assistant/r-1')
}

function confirmed(p: AssistantProposal, over: Partial<AssistantProposal>) {
  vi.mocked(api.confirmAssistantProposal).mockResolvedValue(aDetail({ status: 'answered' }, [
    opening, aProposedMessage(2, p.id),
    aMessage({ seq: 3, role: 'assistant', content: 'The user confirmed…', notice: 'proposal_confirmed', proposal_id: p.id }),
  ], [{ ...p, status: 'confirmed', ...over }]))
}

const customerProposal = (over: Partial<AssistantProposal> = {}): AssistantProposal =>
  ({ id: 'p-c', kind: 'create_customer', status: 'pending', customer: aCustomerPreview(), created_at: '2026-12-05T10:00:00Z', ...over })

describe('customer proposal', () => {
  it('shows the details read from the message', async () => {
    show(customerProposal())
    const c = await screen.findByTestId('assistant-proposal-p-c')

    expect(within(c).getByText('Proposed customer')).toBeInTheDocument()
    expect(within(c).getByText('Example Bakery B.V.')).toBeInTheDocument()
    expect(within(c).getByText('Company')).toBeInTheDocument()
    expect(within(c).getByTestId('proposal-kvk')).toHaveTextContent('12345678')
    expect(within(c).getByTestId('proposal-vat')).toHaveTextContent('NL123456782B01')
    expect(within(c).getByText('Voorbeeldstraat 1, 1000 AA Amsterdam, NL')).toBeInTheDocument()
    expect(within(c).getByText('Dutch')).toBeInTheDocument()
    expect(within(c).getByText('Jan Voorbeeld')).toBeInTheDocument()
    expect(within(c).queryByTestId('proposal-vat-check')).not.toBeInTheDocument()
    expect(within(c).queryByTestId('proposal-kvk-check')).not.toBeInTheDocument()
  })

  it('shows the VIES and KVK answers when the shop has them on', async () => {
    show(customerProposal({ customer: aCustomerPreview({
      vat_check: { valid: true, name: 'EXAMPLE BAKERY B.V.', error: '' },
      kvk_check: { found: false, name: '', error: '' },
    }) }))
    const c = await screen.findByTestId('assistant-proposal-p-c')

    expect(within(c).getByTestId('proposal-vat-check')).toHaveTextContent('VAT number valid in VIES (EXAMPLE BAKERY B.V.)')
    expect(within(c).getByTestId('proposal-kvk-check')).toHaveTextContent('Not found in the KVK register')
  })

  it('a failed check says why', async () => {
    show(customerProposal({ customer: aCustomerPreview({ vat_check: { valid: false, name: '', error: 'VIES is busy' } }) }))

    expect(await screen.findByTestId('proposal-vat-check')).toHaveTextContent('VIES check failed: VIES is busy')
  })

  it('confirm adds it and links to the customer', async () => {
    const p = customerProposal()
    confirmed(p, { result_id: 'c-new', result_ref: 'K7' })
    show(p)

    await userEvent.click(within(await screen.findByTestId('assistant-proposal-p-c')).getByRole('button', { name: 'Confirm' }))

    const link = await within(await screen.findByTestId('assistant-proposal-p-c')).findByRole('link', { name: 'Customer Example Bakery B.V. added' })
    expect(link).toHaveAttribute('href', '/customers/c-new')
    expect(within(screen.getByTestId('assistant-notice-3')).getByRole('link', { name: '✓ Customer Example Bakery B.V. added' }))
      .toHaveAttribute('href', '/customers/c-new')
  })
})

describe('invoice proposal', () => {
  const invoiceProposal: AssistantProposal = { id: 'p-i', kind: 'create_invoice', status: 'pending', invoice: anInvoicePreview(), created_at: '2026-12-05T10:00:00Z' }

  it('shows a draft invoice with its customer and lines', async () => {
    show(invoiceProposal)
    const c = await screen.findByTestId('assistant-proposal-p-i')

    expect(within(c).getByText('Proposed draft invoice')).toBeInTheDocument()
    expect(within(c).getByTestId('proposal-customer')).toHaveTextContent('Example Bakery B.V.')
    expect(within(c).getByText('Carne Seca')).toBeInTheDocument()
    expect(within(c).getByText('Saved as a draft. You check it and issue it yourself.')).toBeInTheDocument()
  })

  it('confirm links to the draft invoice', async () => {
    confirmed(invoiceProposal, { result_id: 'inv-1' })
    show(invoiceProposal)

    await userEvent.click(within(await screen.findByTestId('assistant-proposal-p-i')).getByRole('button', { name: 'Confirm' }))

    const link = await within(await screen.findByTestId('assistant-proposal-p-i')).findByRole('link', { name: 'Draft invoice created' })
    expect(link).toHaveAttribute('href', '/invoices/inv-1')
  })
})

describe('draft change proposal', () => {
  it('a new customer shows before and after; unchanged lines say so', async () => {
    show({ id: 'p-d', kind: 'update_draft', status: 'pending', draft_update: aDraftUpdatePreview(), created_at: '2026-12-05T10:00:00Z' })
    const c = await screen.findByTestId('assistant-proposal-p-d')

    expect(within(c).getByText('Proposed change to a draft quote')).toBeInTheDocument()
    const change = within(c).getByTestId('proposal-customer-change')
    expect(change).toHaveTextContent('Before: No customer')
    expect(change).toHaveTextContent('After: Example Bakery B.V.')
    expect(within(c).getByText('The lines stay as they are.')).toBeInTheDocument()
  })

  it('changed lines show the totals before and after', async () => {
    const preview = aDraftUpdatePreview({ document: 'invoice', id: 'inv-1' })
    preview.after = { ...preview.before, discount_basis_points: 1000, total_minor_units: 1438,
      lines: [{ ...preview.before.lines[0], unit_price_minor_units: 719, line_total_minor_units: 1438 }] }
    const p: AssistantProposal = { id: 'p-d', kind: 'update_draft', status: 'pending', draft_update: preview, created_at: '2026-12-05T10:00:00Z' }
    confirmed(p, { result_id: 'inv-1' })
    show(p)
    const c = await screen.findByTestId('assistant-proposal-p-d')

    expect(within(c).getByText('Proposed change to a draft invoice')).toBeInTheDocument()
    expect(within(c).getByTestId('proposal-total-before')).toBeInTheDocument()
    expect(within(c).getByText('10% discount')).toBeInTheDocument()

    await userEvent.click(within(c).getByRole('button', { name: 'Confirm' }))
    const link = await within(await screen.findByTestId('assistant-proposal-p-d')).findByRole('link', { name: 'Draft invoice updated' })
    expect(link).toHaveAttribute('href', '/invoices/inv-1')
  })
})

describe('amounts on proposals', () => {
  it('follow the screen language, so pt-BR writes 7,99', async () => {
    await act(async () => { await i18next.changeLanguage('pt-BR') })
    show({ id: 'p-i', kind: 'create_invoice', status: 'pending', invoice: anInvoicePreview(), created_at: '2026-12-05T10:00:00Z' })
    const c = await screen.findByTestId('assistant-proposal-p-i')

    expect(within(c).getByText('Fatura rascunho proposta')).toBeInTheDocument()
    expect(within(c).getByTestId('proposal-total')).toHaveTextContent(/15,98/)
    expect(within(c).getAllByText(/7,99/).length).toBeGreaterThan(0)
    expect(within(c).getByText('Preços com IVA')).toBeInTheDocument()
  })
})
