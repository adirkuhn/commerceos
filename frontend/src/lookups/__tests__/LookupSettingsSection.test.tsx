// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { CodedApiError } from '../../api/codedApiError'
import type { LookupSettings } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../api', () => ({
  getLookupSettings: vi.fn(), saveLookupSettings: vi.fn(), setKvkKey: vi.fn(), removeKvkKey: vi.fn(), testKvkKey: vi.fn(),
  setKvkWebsiteSearch: vi.fn(), checkKvkWebsiteSearch: vi.fn(),
}))
import * as api from '../api'
import { LookupSettingsSection } from '../LookupSettingsSection'

const KEY = 'l7xxexample0000000000000000000000000'

function settings(over: Partial<LookupSettings> = {}): LookupSettings {
  return {
    vies_enabled: false, kvk_enabled: false, kvk_environment: 'production', kvk_ready: false, kvk_key_set_at: null, kvk_key_fingerprint: '',
    kvk_website_enabled: false, kvk_source: '',
    ...over,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('LookupSettingsSection', () => {
  it('is off by default and switches both lookups on', async () => {
    vi.mocked(api.getLookupSettings).mockResolvedValue(settings())
    vi.mocked(api.saveLookupSettings).mockResolvedValue(settings({ vies_enabled: true, kvk_enabled: true, kvk_environment: 'test' }))
    renderAt(<LookupSettingsSection />, '/settings/lookups')

    const vies = await screen.findByRole('checkbox', { name: 'Check VAT numbers with VIES' })
    const kvk = screen.getByRole('checkbox', { name: 'Find businesses in the KVK register' })
    expect(vies).not.toBeChecked()
    expect(kvk).not.toBeChecked()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()

    await userEvent.click(vies)
    await userEvent.click(kvk)
    await userEvent.selectOptions(screen.getByLabelText('KVK environment'), 'test')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.saveLookupSettings).toHaveBeenCalledWith('tok', { vies_enabled: true, kvk_enabled: true, kvk_environment: 'test' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Lookup settings saved.')
  })

  it('saves the KVK key, clears the field and shows only its fingerprint', async () => {
    vi.mocked(api.getLookupSettings).mockResolvedValue(settings({ kvk_enabled: true }))
    vi.mocked(api.setKvkKey).mockResolvedValue(settings({
      kvk_enabled: true, kvk_ready: true, kvk_key_set_at: '2026-12-05T10:00:00Z', kvk_key_fingerprint: 'aa:bb:cc:dd:ee:ff:00:11',
    }))
    renderAt(<LookupSettingsSection />, '/settings/lookups')

    expect(await screen.findByText('No key yet.')).toBeInTheDocument()
    const field = screen.getByLabelText('API key')
    expect(field).toHaveAttribute('type', 'password')
    await userEvent.type(field, KEY)
    await userEvent.click(screen.getByRole('button', { name: 'Save key' }))

    await waitFor(() => expect(api.setKvkKey).toHaveBeenCalledWith('tok', KEY))
    expect(await screen.findByText(/aa:bb:cc:dd:ee:ff:00:11/)).toBeInTheDocument()
    expect(screen.getByLabelText('Replace the key')).toHaveValue('')
    expect(document.body.textContent).not.toContain(KEY)
  })

  it('tests and removes the key', async () => {
    const withKey = settings({ kvk_enabled: true, kvk_ready: true, kvk_key_set_at: '2026-12-05T10:00:00Z', kvk_key_fingerprint: 'aa:bb' })
    vi.mocked(api.getLookupSettings).mockResolvedValue(withKey)
    vi.mocked(api.testKvkKey).mockResolvedValue(null)
    vi.mocked(api.removeKvkKey).mockResolvedValue(settings({ kvk_enabled: true }))
    renderAt(<LookupSettingsSection />, '/settings/lookups')

    await userEvent.click(await screen.findByRole('button', { name: 'Test key' }))
    expect(await screen.findByRole('status')).toHaveTextContent('KVK accepted the key.')

    await userEvent.click(screen.getByRole('button', { name: 'Remove key' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remove key' }))
    await waitFor(() => expect(api.removeKvkKey).toHaveBeenCalledWith('tok'))
    expect(await screen.findByText('No key yet.')).toBeInTheDocument()
  })

  it('shows why KVK refused the key', async () => {
    vi.mocked(api.getLookupSettings).mockResolvedValue(settings({ kvk_key_set_at: '2026-12-05T10:00:00Z', kvk_key_fingerprint: 'aa:bb' }))
    vi.mocked(api.testKvkKey).mockRejectedValue(new CodedApiError('KVK_KEY_REJECTED', 'refused'))
    renderAt(<LookupSettingsSection />, '/settings/lookups')

    await userEvent.click(await screen.findByRole('button', { name: 'Test key' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('KVK refused the API key.')
  })

  it('warns that the KVK website search is unofficial and switches it on and off', async () => {
    vi.mocked(api.getLookupSettings).mockResolvedValue(settings())
    vi.mocked(api.setKvkWebsiteSearch)
      .mockResolvedValueOnce(settings({ kvk_website_enabled: true, kvk_source: 'website' }))
      .mockResolvedValueOnce(settings())
    renderAt(<LookupSettingsSection />, '/settings/lookups')

    const toggle = await screen.findByRole('checkbox', { name: 'Use the KVK website search while no API key is set up' })
    expect(toggle).not.toBeChecked()
    expect(screen.getByRole('heading', { name: 'KVK website search (experimental)' })).toBeInTheDocument()
    expect(toggle).toHaveAccessibleDescription(/not an official KVK service.*may change, stop working or block searches/)

    await userEvent.click(toggle)
    await waitFor(() => expect(api.setKvkWebsiteSearch).toHaveBeenCalledWith('tok', true))
    expect(await screen.findByRole('status')).toHaveTextContent('KVK website search switched on.')
    expect(toggle).toBeChecked()
    expect(api.saveLookupSettings).not.toHaveBeenCalled()

    await userEvent.click(toggle)
    await waitFor(() => expect(api.setKvkWebsiteSearch).toHaveBeenLastCalledWith('tok', false))
    await waitFor(() => expect(toggle).not.toBeChecked())
  })

  it('says the official API takes over once it is set up', async () => {
    vi.mocked(api.getLookupSettings).mockResolvedValue(settings({
      kvk_enabled: true, kvk_ready: true, kvk_key_set_at: '2026-12-05T10:00:00Z', kvk_website_enabled: true, kvk_source: 'api',
    }))
    renderAt(<LookupSettingsSection />, '/settings/lookups')
    expect(await screen.findByTestId('kvk-website-state')).toHaveTextContent('The official KVK API is set up')
  })

  it('checks the KVK website search, also while it is off', async () => {
    vi.mocked(api.getLookupSettings).mockResolvedValue(settings())
    vi.mocked(api.checkKvkWebsiteSearch).mockResolvedValueOnce(null).mockRejectedValueOnce(new CodedApiError('KVK_BLOCKED', 'blocked'))
    renderAt(<LookupSettingsSection />, '/settings/lookups')

    await userEvent.click(await screen.findByRole('button', { name: 'Check website search' }))
    expect(await screen.findByRole('status')).toHaveTextContent('The KVK website search answered from this server.')
    expect(api.checkKvkWebsiteSearch).toHaveBeenCalledWith('tok')

    await userEvent.click(screen.getByRole('button', { name: 'Check website search' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The KVK website refused the search')
  })
})
