// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../orderRulesApi', () => ({ getOrderRuleSettings: vi.fn(), updateOrderRuleSettings: vi.fn() }))
import * as api from '../orderRulesApi'
import { OrderRuleSettings } from '../OrderRuleSettings'

const show = () => render(<MemoryRouter><OrderRuleSettings token="tok" /></MemoryRouter>)

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getOrderRuleSettings).mockResolvedValue({ walk_in_name: '' })
})

describe('order rule settings', () => {
  it('names walk-in sales', async () => {
    vi.mocked(api.updateOrderRuleSettings).mockImplementation((_t, input) => Promise.resolve(input))
    show()

    const name = await screen.findByLabelText('Bill sales without a customer to')
    expect(name).toHaveAttribute('placeholder', 'Private customer')
    const save = screen.getByRole('button', { name: 'Save settings' })
    expect(save).toBeDisabled()

    await userEvent.type(name, ' Kassaverkoop ')
    await userEvent.click(save)

    await waitFor(() => expect(api.updateOrderRuleSettings).toHaveBeenCalledWith('tok', { walk_in_name: 'Kassaverkoop' }))
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
  })

  it('sends to the payment methods for where each method is paid into', async () => {
    show()
    expect(await screen.findByRole('link', { name: 'Payment methods' })).toHaveAttribute('href', '/settings/payment-methods')
  })

  it('shows why the settings were refused', async () => {
    vi.mocked(api.updateOrderRuleSettings).mockRejectedValue(Object.assign(new Error('too long'), { code: 'ORDER_RULE_WALK_IN_NAME_INVALID' }))
    show()

    await userEvent.type(await screen.findByLabelText('Bill sales without a customer to'), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Save settings' }))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
