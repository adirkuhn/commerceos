// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import type { KvkProfile } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
const availability: { vies: boolean; kvk: boolean; kvk_source: '' | 'api' | 'website'; token: string } = { vies: false, kvk: true, kvk_source: 'api', token: 'tok' }
vi.mock('../useLookupAvailability', () => ({ useLookupAvailability: () => availability }))
vi.mock('../api', () => ({ searchKvk: vi.fn(), getKvkProfile: vi.fn() }))
import * as api from '../api'
import { KvkFinder } from '../KvkFinder'

const profile: KvkProfile = {
  kvk_number: '12345678', establishment_number: '000012345678', name: 'Example Shop B.V.', trade_names: ['Example Shop B.V.'], legal_form: 'B.V.',
  address: { street: 'Voorbeeldstraat', house_number: '1a', postal_code: '1234 AB', city: 'Amsterdam', country: 'NL' },
}

beforeEach(() => {
  vi.clearAllMocks()
  availability.kvk = true
  availability.kvk_source = 'api'
})

describe('KvkFinder', () => {
  it('shows nothing while KVK lookups are off', () => {
    availability.kvk = false
    const { container } = render(<KvkFinder initial="" onPick={() => {}} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('searches and fills the form with the picked business', async () => {
    vi.mocked(api.searchKvk).mockResolvedValue([
      { kvk_number: '12345678', establishment_number: '000012345678', name: 'Example Shop B.V.', street: 'Voorbeeldstraat', city: 'Amsterdam', main: true },
    ])
    vi.mocked(api.getKvkProfile).mockResolvedValue(profile)
    const onPick = vi.fn()
    render(<KvkFinder initial="Example Shop" onPick={onPick} />)

    await userEvent.click(screen.getByRole('button', { name: 'Find in KVK' }))
    expect(screen.getByLabelText('KVK number or name')).toHaveValue('Example Shop')
    await userEvent.click(screen.getByRole('button', { name: 'Search' }))
    await waitFor(() => expect(api.searchKvk).toHaveBeenCalledWith('tok', 'Example Shop'))

    await userEvent.click(await screen.findByRole('button', { name: /Example Shop B.V./ }))
    await waitFor(() => expect(onPick).toHaveBeenCalledWith(profile))
    expect(api.getKvkProfile).toHaveBeenCalledWith('tok', '12345678', '000012345678')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('says when nothing was found or KVK refused', async () => {
    vi.mocked(api.searchKvk).mockResolvedValueOnce([]).mockRejectedValueOnce(new CodedApiError('KVK_RATE_LIMITED', 'slow down'))
    render(<KvkFinder initial="Nobody here" onPick={() => {}} />)
    await userEvent.click(screen.getByRole('button', { name: 'Find in KVK' }))

    await userEvent.click(screen.getByRole('button', { name: 'Search' }))
    expect(await screen.findByText('No business found.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Search' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Too many KVK lookups at once.')
  })

  it('shows no website note while the official API is used', async () => {
    render(<KvkFinder initial="" onPick={() => {}} />)
    await userEvent.click(screen.getByRole('button', { name: 'Find in KVK' }))
    expect(screen.queryByTestId('kvk-website-note')).not.toBeInTheDocument()
  })

  it('notes the website search in the dialog', async () => {
    availability.kvk_source = 'website'
    vi.mocked(api.searchKvk).mockRejectedValue(new CodedApiError('KVK_BLOCKED', 'blocked'))
    render(<KvkFinder initial="Example" onPick={() => {}} />)
    await userEvent.click(screen.getByRole('button', { name: 'Find in KVK' }))
    expect(screen.getByTestId('kvk-website-note')).toHaveTextContent('Experimental')
    await userEvent.click(screen.getByRole('button', { name: 'Search' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Fill in the details by hand.')
  })
})
