// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../orderRulesApi', () => ({
  getOrderRuleOptions: vi.fn(), getOrderRuleSettings: vi.fn(), updateOrderRuleSettings: vi.fn(),
}))
vi.mock('../../bank/api', () => ({ listAccounts: vi.fn() }))
import * as api from '../orderRulesApi'
import * as bank from '../../bank/api'
import type { BankAccount } from '../../bank/types'
import { OrderRuleSettings } from '../OrderRuleSettings'

const account = (id: string, name: string, active = true) => ({ id, name, active } as BankAccount)

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getOrderRuleOptions).mockResolvedValue({ sources: [], statuses: [],
    payment_methods: [{ code: 'revolut', title: 'Revolut' }, { code: 'cash', title: 'Cash' }] })
  vi.mocked(api.getOrderRuleSettings).mockResolvedValue({ walk_in_name: '', payment_accounts: [{ payment_method: 'Revolut', account_id: 'fa-revolut' }] })
  vi.mocked(bank.listAccounts).mockResolvedValue([account('fa-revolut', 'Revolut merchant'), account('fa-till', 'Till'), account('fa-old', 'Closed', false)])
})

describe('order rule settings', () => {
  it('names walk-in sales and picks the account each payment method is paid into', async () => {
    vi.mocked(api.updateOrderRuleSettings).mockImplementation((_t, input) => Promise.resolve(input))
    render(<OrderRuleSettings token="tok" />)

    const name = await screen.findByLabelText('Bill sales without a customer to')
    expect(name).toHaveAttribute('placeholder', 'Private customer')
    expect(screen.getByLabelText('Revolut')).toHaveValue('fa-revolut')
    const cash = within(screen.getByLabelText('Cash'))
    expect(cash.getByRole('option', { name: 'Till' })).toBeInTheDocument()
    expect(cash.queryByRole('option', { name: 'Closed' })).not.toBeInTheDocument()
    const save = screen.getByRole('button', { name: 'Save settings' })
    expect(save).toBeDisabled()

    await userEvent.type(name, 'Kassaverkoop')
    await userEvent.selectOptions(screen.getByLabelText('Cash'), 'fa-till')
    await userEvent.click(save)

    await waitFor(() => expect(api.updateOrderRuleSettings).toHaveBeenCalledWith('tok', {
      walk_in_name: 'Kassaverkoop',
      payment_accounts: [{ payment_method: 'revolut', account_id: 'fa-revolut' }, { payment_method: 'cash', account_id: 'fa-till' }],
    }))
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
  })

  it('shows why the settings were refused', async () => {
    vi.mocked(api.updateOrderRuleSettings).mockRejectedValue(Object.assign(new Error('that account does not exist'), { code: 'ORDER_RULE_PAYMENT_ACCOUNT_NOT_FOUND' }))
    render(<OrderRuleSettings token="tok" />)

    await userEvent.selectOptions(await screen.findByLabelText('Cash'), 'fa-till')
    await userEvent.click(screen.getByRole('button', { name: 'Save settings' }))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('says to add a bank account first', async () => {
    vi.mocked(bank.listAccounts).mockResolvedValue([])
    vi.mocked(api.getOrderRuleSettings).mockResolvedValue({ walk_in_name: '', payment_accounts: [] })
    render(<OrderRuleSettings token="tok" />)

    expect(await screen.findByText(/No bank accounts yet/)).toBeInTheDocument()
  })
})
