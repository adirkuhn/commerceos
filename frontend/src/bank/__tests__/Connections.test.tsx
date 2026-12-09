// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { bankAccount } from './fixtures'
import type { BankConnection } from '../types'

vi.mock('../api', () => ({
  listAccounts: vi.fn(), listConnections: vi.fn(), listConnectableBanks: vi.fn(), startConsent: vi.fn(), completeConsent: vi.fn(),
  connectKey: vi.fn(), replaceKey: vi.fn(), syncConnection: vi.fn(), deleteConnection: vi.fn(), unlinkConnectionAccount: vi.fn(),
  chooseConnectionAccounts: vi.fn(),
}))
import * as api from '../api'
import { BankConnections } from '../BankConnections'
import { ConsentCallback } from '../ConsentCallback'

const OFF = { enabled: false, enable_banking: false, revolut: false }
const ON = { enabled: true, enable_banking: true, revolut: true }

function connection(over: Partial<BankConnection> = {}): BankConnection {
  return {
    id: 'conn-1', provider: 'enablebanking', bank_name: 'Example Bank', country: 'NL', status: 'linked',
    valid_until: '2027-06-01T10:00:00Z', last_synced_at: '2026-12-03T06:00:00Z', last_error_code: '', next_attempt_at: null,
    accounts: [{ account_id: 'acc-1', synced_at: '2026-12-03T06:00:00Z' }], offers: [], created_at: '2026-12-01T10:00:00Z',
    ...over,
  }
}

const assign = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listAccounts).mockResolvedValue([bankAccount()])
  vi.mocked(api.listConnectableBanks).mockResolvedValue([
    { name: 'Example Bank', country: 'NL', logo: '', max_consent_days: 180 },
    { name: 'Voorbeeld Bank', country: 'NL', logo: '', max_consent_days: 90 },
  ])
  vi.stubGlobal('location', { ...window.location, assign })
})

afterEach(() => vi.unstubAllGlobals())

describe('BankConnections', () => {
  it('lets the shop choose which of the offered accounts are read', async () => {
    const offered = connection({ status: 'choose_accounts', accounts: [], last_synced_at: null, offers: [
      { external_id: 'ext-1', name: 'Current account', iban: 'NL91ABNA0417164300', currency: 'EUR' },
      { external_id: 'ext-2', name: '', iban: '', currency: 'USD' },
    ] })
    vi.mocked(api.listConnections).mockResolvedValue({ availability: ON, connections: [offered] })
    vi.mocked(api.chooseConnectionAccounts).mockResolvedValue(connection())
    renderAt(<BankConnections token="t" onBack={vi.fn()} />, '/bank/connections')

    expect(await screen.findByText('Choose accounts')).toBeInTheDocument()
    const first = screen.getByRole('checkbox', { name: /Current account/ })
    expect(first).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: /USD account/ })).not.toBeChecked()
    expect(screen.queryByRole('button', { name: 'Fetch now' })).not.toBeInTheDocument()
    await userEvent.click(first)
    await userEvent.click(screen.getByRole('button', { name: 'Fetch the ticked accounts' }))
    await waitFor(() => expect(api.chooseConnectionAccounts).toHaveBeenCalledWith('t', 'conn-1', ['ext-1']))
  })

  it('only says connections are off when the shop has them off, with the way to the settings', async () => {
    vi.mocked(api.listConnections).mockResolvedValue({ availability: OFF, connections: [] })
    renderAt(<BankConnections token="t" onBack={vi.fn()} />, '/bank/connections')

    expect(await screen.findByText('Live bank connections are switched off')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open bank connection settings' })).toHaveAttribute('href', '/settings/bank-connections')
    expect(screen.queryByRole('button', { name: 'Go to the bank' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Paste an API key' })).not.toBeInTheDocument()
    expect(api.listConnectableBanks).not.toHaveBeenCalled()
  })

  it('points to the settings while Enable Banking is not set up', async () => {
    vi.mocked(api.listConnections).mockResolvedValue({ availability: { enabled: true, enable_banking: false, revolut: true }, connections: [] })
    renderAt(<BankConnections token="t" onBack={vi.fn()} />, '/bank/connections')

    expect(await screen.findByText('To connect a bank through Enable Banking, set up the application in Settings first.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open bank connection settings' })).toHaveAttribute('href', '/settings/bank-connections')
    expect(screen.getByRole('button', { name: 'Paste an API key' })).toBeInTheDocument()
    expect(api.listConnectableBanks).not.toHaveBeenCalled()
  })

  it('sends the user to the chosen bank', async () => {
    vi.mocked(api.listConnections).mockResolvedValue({ availability: ON, connections: [] })
    vi.mocked(api.startConsent).mockResolvedValue('https://bank.example.com/auth')
    renderAt(<BankConnections token="t" onBack={vi.fn()} />, '/bank/connections')

    await userEvent.type(await screen.findByRole('textbox', { name: 'Bank' }), 'voorbeeld')
    await userEvent.click(await screen.findByRole('button', { name: 'Voorbeeld Bank' }))
    await userEvent.click(screen.getByRole('button', { name: 'Go to the bank' }))

    expect(api.startConsent).toHaveBeenCalledWith('t', 'NL', 'Voorbeeld Bank')
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://bank.example.com/auth'))
  })

  it('connects Revolut with a key', async () => {
    vi.mocked(api.listConnections).mockResolvedValue({ availability: { ...ON, enable_banking: false }, connections: [] })
    vi.mocked(api.connectKey).mockResolvedValue(connection({ provider: 'revolut', bank_name: 'Revolut Business' }))
    renderAt(<BankConnections token="t" onBack={vi.fn()} />, '/bank/connections')

    expect(screen.queryByRole('button', { name: 'Go to the bank' })).not.toBeInTheDocument()
    await userEvent.click(await screen.findByRole('button', { name: 'Paste an API key' }))
    await userEvent.type(screen.getByLabelText('Read-only API key'), 'read-only-key')
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))

    expect(api.connectKey).toHaveBeenCalledWith('t', 'read-only-key')
    expect(await screen.findByText('Connected.')).toBeInTheDocument()
  })

  it('shows a connection with its accounts, fetches now and disconnects', async () => {
    vi.mocked(api.listConnections).mockResolvedValue({ availability: ON, connections: [connection()] })
    vi.mocked(api.syncConnection).mockResolvedValue({ added: 3, skipped: 1 })
    vi.mocked(api.deleteConnection).mockResolvedValue()
    renderAt(<BankConnections token="t" onBack={vi.fn()} />, '/bank/connections')

    const row = await screen.findByTestId('bank-connection')
    expect(within(row).getByText('Connected')).toBeInTheDocument()
    expect(await within(row).findByText('Main account')).toBeInTheDocument()

    await userEvent.click(within(row).getByRole('button', { name: 'Fetch now' }))
    expect(await screen.findByText('3 new transactions, 1 already there.')).toBeInTheDocument()

    await userEvent.click(within(row).getByRole('button', { name: 'Disconnect' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Disconnect' }))
    await waitFor(() => expect(api.deleteConnection).toHaveBeenCalledWith('t', 'conn-1'))
  })

  it('says why a connection is not read', async () => {
    vi.mocked(api.listConnections).mockResolvedValue({
      availability: ON, connections: [connection({ status: 'expired', last_error_code: 'BANK_CONNECTION_EXPIRED' })],
    })
    renderAt(<BankConnections token="t" onBack={vi.fn()} />, '/bank/connections')

    expect(await screen.findByText('Access ended')).toBeInTheDocument()
    expect(screen.getByText(/The bank no longer gives access/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Fetch now' })).not.toBeInTheDocument()
  })
})

describe('ConsentCallback', () => {
  it('finishes the consent once and reports the accounts', async () => {
    vi.mocked(api.completeConsent).mockResolvedValue(connection({ accounts: [{ account_id: 'a', synced_at: null }, { account_id: 'b', synced_at: null }] }))
    const onDone = vi.fn()
    renderAt(<ConsentCallback token="t" search="?state=s1&code=c1" onDone={onDone} />, '/bank/connections/callback')

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('Example Bank is connected with 2 accounts.'))
    expect(api.completeConsent).toHaveBeenCalledTimes(1)
    expect(api.completeConsent).toHaveBeenCalledWith('t', 's1', 'c1')
  })

  it('asks to choose the accounts the bank gave access to', async () => {
    vi.mocked(api.completeConsent).mockResolvedValue(connection({ status: 'choose_accounts', accounts: [],
      offers: [{ external_id: 'e1', name: 'Main', iban: '', currency: 'EUR' }, { external_id: 'e2', name: 'Savings', iban: '', currency: 'EUR' }] }))
    const onDone = vi.fn()
    renderAt(<ConsentCallback token="t" search="?state=s1&code=c1" onDone={onDone} />, '/bank/connections/callback')

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('Example Bank gave access to 2 accounts. Choose which to fetch.'))
  })

  it('says the bank refused', async () => {
    renderAt(<ConsentCallback token="t" search="?error=access_denied&state=s1" onDone={vi.fn()} />, '/bank/connections/callback')

    expect(await screen.findByText('The bank did not give access.')).toBeInTheDocument()
    expect(api.completeConsent).not.toHaveBeenCalled()
  })
})
