// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { CodedApiError } from '../../api/codedApiError'
import type { BankConnectionSettings } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../api', () => ({
  getConnectionSettings: vi.fn(), saveConnectionSettings: vi.fn(), setEnableBankingKey: vi.fn(),
  removeEnableBankingKey: vi.fn(), checkEnableBanking: vi.fn(),
  getRevolutPayOptions: vi.fn(), listAccounts: vi.fn(), setRevolutDrafts: vi.fn(),
}))
import * as api from '../api'
import { BankConnectionSettingsSection } from '../BankConnectionSettingsSection'

const APP_ID = '0b1f6c1e-2f0a-4c55-9a7e-3d1c2b4a5e6f'

function settings(over: Partial<BankConnectionSettings> = {}): BankConnectionSettings {
  return {
    enabled: false, enable_banking_app_id: '', key_set_at: null, key_fingerprint: '',
    redirect_url: 'https://app.example.com/bank/connections/callback', enable_banking_offered: true, revolut_offered: true,
    cleanup_after_days: 30, revolut_drafts: false, revolut_drafts_account_id: '', revolut_drafts_offered: false,
    ...over,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('BankConnectionSettingsSection', () => {
  it('offers Revolut payment drafts from a chosen account', async () => {
    vi.mocked(api.getConnectionSettings).mockResolvedValue(settings({ enabled: true, revolut_drafts_offered: true }))
    vi.mocked(api.getRevolutPayOptions).mockResolvedValue({ offered: false, default_account_id: 'acc-rev', account_ids: ['acc-rev'] })
    vi.mocked(api.listAccounts).mockResolvedValue([
      { id: 'acc-main', name: 'Main' }, { id: 'acc-rev', name: 'Revolut EUR' },
    ] as Awaited<ReturnType<typeof api.listAccounts>>)
    vi.mocked(api.setRevolutDrafts).mockResolvedValue(settings({ enabled: true, revolut_drafts_offered: true, revolut_drafts: true, revolut_drafts_account_id: 'acc-rev' }))
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')

    const offer = await screen.findByRole('checkbox', { name: 'Offer Revolut payment drafts when paying suppliers' })
    const save = screen.getByRole('button', { name: 'Save Revolut payments' })
    expect(save).toBeDisabled()
    await userEvent.click(offer)
    const account = screen.getByLabelText('Pay from by default')
    await waitFor(() => expect(within(account).getByRole('option', { name: 'Revolut EUR' })).toBeInTheDocument())
    expect(within(account).queryByRole('option', { name: 'Main' })).not.toBeInTheDocument()
    await userEvent.selectOptions(account, 'acc-rev')
    await userEvent.click(save)

    await waitFor(() => expect(api.setRevolutDrafts).toHaveBeenCalledWith('tok', true, 'acc-rev'))
    expect(await screen.findByRole('status')).toHaveTextContent('Saved.')
    expect(screen.getByRole('checkbox', { name: 'Offer Revolut payment drafts when paying suppliers' })).toBeChecked()
  })

  it('hides Revolut payment drafts where they cannot be made', async () => {
    vi.mocked(api.getConnectionSettings).mockResolvedValue(settings({ enabled: true }))
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')
    await screen.findByRole('checkbox', { name: 'Fetch transactions from banks' })
    expect(screen.queryByText('Pay suppliers through Revolut')).not.toBeInTheDocument()
  })

  it('turns connections on with an Enable Banking application', async () => {
    vi.mocked(api.getConnectionSettings).mockResolvedValue(settings())
    vi.mocked(api.saveConnectionSettings).mockResolvedValue(settings({ enabled: true, enable_banking_app_id: APP_ID }))
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')

    const toggle = await screen.findByRole('checkbox', { name: 'Fetch transactions from banks' })
    expect(toggle).not.toBeChecked()
    expect(screen.getByLabelText('Redirect URL')).toHaveValue('https://app.example.com/bank/connections/callback')
    await userEvent.click(toggle)
    await userEvent.type(screen.getByLabelText('Application ID'), APP_ID)
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.saveConnectionSettings).toHaveBeenCalledWith('tok', { enabled: true, enable_banking_app_id: APP_ID, cleanup_after_days: 30 }))
    expect(await screen.findByRole('status')).toHaveTextContent('Saved.')
  })

  it('sets how long abandoned bank logins stay', async () => {
    vi.mocked(api.getConnectionSettings).mockResolvedValue(settings({ enabled: true }))
    vi.mocked(api.saveConnectionSettings).mockResolvedValue(settings({ enabled: true, cleanup_after_days: 7 }))
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')

    const days = await screen.findByLabelText('Clear away unfinished or ended bank logins after (days)')
    expect(days).toHaveValue(30)
    await userEvent.clear(days)
    await userEvent.type(days, '7')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.saveConnectionSettings).toHaveBeenCalledWith('tok', { enabled: true, enable_banking_app_id: '', cleanup_after_days: 7 }))
  })

  it('uploads the private key and only shows its fingerprint', async () => {
    vi.mocked(api.getConnectionSettings).mockResolvedValue(settings({ enabled: true, enable_banking_app_id: APP_ID }))
    vi.mocked(api.setEnableBankingKey).mockResolvedValue(settings({
      enabled: true, enable_banking_app_id: APP_ID, key_set_at: '2026-12-04T10:00:00Z', key_fingerprint: 'ab:cd:ef',
    }))
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')

    expect(await screen.findByText('No private key uploaded yet.')).toBeInTheDocument()
    const pem = '-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n'
    await userEvent.upload(screen.getByLabelText('Upload private key (.pem)'), new File([pem], 'app.pem', { type: 'application/x-pem-file' }))

    await waitFor(() => expect(api.setEnableBankingKey).toHaveBeenCalledWith('tok', pem))
    expect(await screen.findByText(/ab:cd:ef/)).toBeInTheDocument()
    expect(screen.queryByText(/BEGIN PRIVATE KEY/)).not.toBeInTheDocument()
  })

  it('tests the application and removes the key', async () => {
    const withKey = settings({ enabled: true, enable_banking_app_id: APP_ID, key_set_at: '2026-12-04T10:00:00Z', key_fingerprint: 'ab:cd' })
    vi.mocked(api.getConnectionSettings).mockResolvedValue(withKey)
    vi.mocked(api.checkEnableBanking).mockResolvedValue(undefined)
    vi.mocked(api.removeEnableBankingKey).mockResolvedValue({ ...withKey, key_set_at: null, key_fingerprint: '' })
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')

    await userEvent.click(await screen.findByRole('button', { name: 'Test application' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Enable Banking accepted the application.')

    await userEvent.click(screen.getByRole('button', { name: 'Remove key' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remove key' }))
    await waitFor(() => expect(api.removeEnableBankingKey).toHaveBeenCalledWith('tok'))
    expect(await screen.findByText('No private key uploaded yet.')).toBeInTheDocument()
  })

  it('shows a refusal in words', async () => {
    vi.mocked(api.getConnectionSettings).mockResolvedValue(settings())
    vi.mocked(api.saveConnectionSettings).mockRejectedValue(new CodedApiError('BANK_CONNECTION_INVALID_APP_ID', 'bad'))
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')

    await userEvent.type(await screen.findByLabelText('Application ID'), 'my-app')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Enter the application ID Enable Banking shows for your application.')
  })

  it('tells a member only owners and admins can see it', async () => {
    vi.mocked(api.getConnectionSettings).mockRejectedValue(new CodedApiError('BANK_CONNECTION_FORBIDDEN', 'no'))
    renderAt(<BankConnectionSettingsSection />, '/settings/bank-connections')

    expect(await screen.findByRole('alert')).toHaveTextContent('Only an owner or admin')
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  })
})
