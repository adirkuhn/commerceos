// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
const availability = { vies: true, kvk: false, token: 'tok' }
vi.mock('../useLookupAvailability', () => ({ useLookupAvailability: () => availability }))
vi.mock('../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../api')>()),
  checkVatNumber: vi.fn(), getVatCheck: vi.fn(),
}))
import * as api from '../api'
import { VatCheckButton } from '../VatCheckButton'

const NOT_CHECKED = new CodedApiError('VAT_CHECK_NOT_FOUND', 'never checked')

beforeEach(() => {
  vi.clearAllMocks()
  availability.vies = true
  vi.mocked(api.getVatCheck).mockRejectedValue(NOT_CHECKED)
})

describe('VatCheckButton', () => {
  it('shows nothing while VAT number checks are off', () => {
    availability.vies = false
    const { container } = render(<VatCheckButton id="v" vatNumber="NL123456782B01" />)
    expect(container).toBeEmptyDOMElement()
    expect(api.getVatCheck).not.toHaveBeenCalled()
  })

  it('shows the answer kept for the number without asking VIES', async () => {
    vi.mocked(api.getVatCheck).mockResolvedValue({ vat_number: 'NL123456782B01', valid: true, name: 'EXAMPLE SHOP B.V.', address: '', checked_at: '2026-12-01T10:00:00Z' })
    render(<VatCheckButton id="v" vatNumber="nl 1234 56782 b01" />)

    expect(await screen.findByText(/Valid VAT number/)).toBeInTheDocument()
    expect(screen.getByText('EXAMPLE SHOP B.V.')).toBeInTheDocument()
    expect(api.getVatCheck).toHaveBeenCalledWith('tok', 'NL123456782B01')
    expect(api.checkVatNumber).not.toHaveBeenCalled()
  })

  it('asks VIES only when clicked', async () => {
    vi.mocked(api.checkVatNumber).mockResolvedValue({ vat_number: 'DE123456789', valid: false, name: '', address: '', checked_at: '2026-12-05T10:00:00Z' })
    render(<VatCheckButton id="v" vatNumber="DE123456789" />)

    await userEvent.click(screen.getByRole('button', { name: 'Check with VIES' }))
    await waitFor(() => expect(api.checkVatNumber).toHaveBeenCalledWith('tok', 'DE123456789'))
    expect(await screen.findByText(/Not a valid VAT number/)).toBeInTheDocument()
  })

  it('says VIES is down without blocking anything', async () => {
    vi.mocked(api.checkVatNumber).mockRejectedValue(new CodedApiError('VIES_UNAVAILABLE', 'down'))
    render(<VatCheckButton id="v" vatNumber="DE123456789" />)

    await userEvent.click(screen.getByRole('button', { name: 'Check with VIES' }))
    expect(await screen.findByText(/You can still save/)).toBeInTheDocument()
  })

  it('cannot check an empty number', () => {
    render(<VatCheckButton id="v" vatNumber="" />)
    expect(screen.getByRole('button', { name: 'Check with VIES' })).toBeDisabled()
  })
})
