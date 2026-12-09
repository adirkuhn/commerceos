// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { PublicQuote } from '../api'

vi.mock('../api', () => ({ openQuote: vi.fn(), acceptQuote: vi.fn(), rejectQuote: vi.fn(), quotePdfUrl: (t: string) => `/pdf/${t}` }))
// Drawing needs a real canvas: the pad here "draws" with a click.
vi.mock('../../documents/SignaturePad', () => ({
  SignaturePad: ({ label, onChange }: { label: string; onChange: (v: string | null) => void }) => (
    <button type="button" onClick={() => onChange('data:image/png;base64,AAAA')}>{label}</button>
  ),
}))
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { QuoteAnswerPage, quoteToken } from '../QuoteAnswerPage'

const TOKEN = 'abcdefghijklmnopqrstuvwxyz012345'

const quote = (over: Partial<PublicQuote> = {}): PublicQuote => ({
  number: 'Q-0007', language: 'nl', quote_date: '2026-12-03', valid_until: '2027-01-02', reference: 'Catering', shop_name: 'Example Shop',
  shop_email: 'shop@example.com', customer_name: 'Beispiel GmbH', currency: 'EUR', prices_include_tax: false,
  lines: [{ description: 'Koffie', quantity_milli: 2000, unit_price_minor: 1250, vat_rate_basis_points: 900, amount_minor: 2500 }],
  net_minor: 2500, vat_minor: 225, gross_minor: 2725, notes: '', status: 'sent', answerable: true, answer: null, answered_at: null, signer_name: '',
  ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.openQuote).mockResolvedValue(quote())
})

describe('quoteToken', () => {
  it('reads the token from /q/{token} only', () => {
    expect(quoteToken(`/q/${TOKEN}`)).toBe(TOKEN)
    expect(quoteToken(`/q/${TOKEN}/`)).toBe(TOKEN)
    expect(quoteToken('/quotes')).toBe('')
    expect(quoteToken('/q/')).toBe('')
  })
})

describe('the page a quote link opens', () => {
  it('shows the quote in its own language with its PDF', async () => {
    render(<QuoteAnswerPage token={TOKEN} />)

    expect(await screen.findByRole('heading', { name: 'Offerte Q-0007' })).toBeInTheDocument()
    expect(screen.getByText('Koffie')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Offerte downloaden/ })).toHaveAttribute('href', `/pdf/${TOKEN}`)
    expect(api.openQuote).toHaveBeenCalledWith(TOKEN)
  })

  it('accepts with a name, an email address and a signature', async () => {
    vi.mocked(api.acceptQuote).mockResolvedValue(quote({ status: 'accepted', answerable: false, answer: 'accepted', answered_at: '2026-12-03T10:00:00Z', signer_name: 'Jan Voorbeeld' }))
    render(<QuoteAnswerPage token={TOKEN} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Offerte accepteren' }))

    await userEvent.type(screen.getByLabelText('Je naam'), 'Jan Voorbeeld')
    await userEvent.type(screen.getByLabelText('Je e-mailadres'), 'jan@example.com')
    await userEvent.click(screen.getByRole('button', { name: 'Ondertekenen en accepteren' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Teken een handtekening')
    expect(api.acceptQuote).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Teken hier je handtekening' }))
    await userEvent.click(screen.getByRole('button', { name: 'Ondertekenen en accepteren' }))

    expect(api.acceptQuote).toHaveBeenCalledWith(TOKEN, { name: 'Jan Voorbeeld', email: 'jan@example.com', signature: 'data:image/png;base64,AAAA' })
    expect(await screen.findByRole('status')).toHaveTextContent('Geaccepteerd door Jan Voorbeeld')
    expect(screen.queryByRole('button', { name: 'Offerte accepteren' })).not.toBeInTheDocument()
  })

  it('shows what the server refuses in the quote’s language', async () => {
    vi.mocked(api.acceptQuote).mockRejectedValue(new CodedApiError('QUOTE_SIGNER_EMAIL', 'give a valid email address'))
    render(<QuoteAnswerPage token={TOKEN} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Offerte accepteren' }))
    await userEvent.type(screen.getByLabelText('Je naam'), 'Jan')
    await userEvent.click(screen.getByRole('button', { name: 'Teken hier je handtekening' }))
    await userEvent.click(screen.getByRole('button', { name: 'Ondertekenen en accepteren' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Vul een geldig e-mailadres in.')
  })

  it('declines with a reason', async () => {
    vi.mocked(api.rejectQuote).mockResolvedValue(quote({ status: 'rejected', answerable: false, answer: 'rejected', answered_at: '2026-12-03T10:00:00Z' }))
    render(<QuoteAnswerPage token={TOKEN} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Afwijzen' }))
    await userEvent.type(screen.getByLabelText('Waarom niet? (optioneel)'), 'Te duur')
    await userEvent.click(screen.getByRole('button', { name: 'Offerte afwijzen' }))

    expect(api.rejectQuote).toHaveBeenCalledWith(TOKEN, 'Te duur')
    expect(await screen.findByRole('status')).toHaveTextContent('Afgewezen op')
  })

  it('cannot be answered once it ran out', async () => {
    vi.mocked(api.openQuote).mockResolvedValue(quote({ status: 'expired', answerable: false, language: 'en' }))
    render(<QuoteAnswerPage token={TOKEN} />)

    expect(await screen.findByRole('status')).toHaveTextContent('can no longer be answered online')
    expect(screen.queryByRole('button', { name: 'Accept the quote' })).not.toBeInTheDocument()
  })

  it('says a wrong or expired link does not work', async () => {
    vi.mocked(api.openQuote).mockRejectedValue(new CodedApiError('QUOTE_LINK_NOT_FOUND', 'x'))
    render(<QuoteAnswerPage token={TOKEN} />)

    expect(await screen.findByRole('heading', { name: /does not work/ })).toBeInTheDocument()
  })
})
