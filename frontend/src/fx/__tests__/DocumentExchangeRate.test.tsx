// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { CodedApiError } from '../../api/codedApiError'
import { DocumentExchangeRate, ExchangeRateMissing, isRateMissing } from '../DocumentExchangeRate'

describe('DocumentExchangeRate', () => {
  it('shows nothing in the shop’s own currency', () => {
    renderAt(<DocumentExchangeRate shopCurrency="EUR" currency="EUR" rate={null} grossInShop={null} action="issued" />, '/x')
    expect(screen.queryByRole('region', { name: 'Exchange rate' })).not.toBeInTheDocument()
  })

  it('shows the fixed rate and the total in the shop’s currency', () => {
    renderAt(<DocumentExchangeRate shopCurrency="EUR" currency="USD" rate="1.1" grossInShop={11000} action="issued" />, '/x')
    expect(screen.getByText('1 EUR = 1.1 USD')).toBeInTheDocument()
    expect(screen.getByText('Total in EUR')).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Exchange rate' })).not.toBeInTheDocument()
  })

  it('lets a draft type in a rate and go back to the rate of its date', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined)
    renderAt(<DocumentExchangeRate shopCurrency="EUR" currency="USD" rate={null} grossInShop={null} action="booked" onSave={onSave} />, '/x')
    expect(screen.getByText('Takes the exchange rate of its date when booked.')).toBeInTheDocument()

    await userEvent.type(screen.getByRole('textbox', { name: 'Exchange rate' }), 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Save rate' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Type a positive rate')
    expect(onSave).not.toHaveBeenCalled()

    await userEvent.clear(screen.getByRole('textbox', { name: 'Exchange rate' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Exchange rate' }), '1,08760')
    await userEvent.click(screen.getByRole('button', { name: 'Save rate' }))
    expect(onSave).toHaveBeenCalledWith('1.0876')

  })

  it('clears a rate typed in', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined)
    renderAt(<DocumentExchangeRate shopCurrency="EUR" currency="USD" rate="1.0876" grossInShop={null} action="booked" onSave={onSave} />, '/x')
    await userEvent.click(screen.getByRole('button', { name: 'Use the rate of the date' }))
    expect(onSave).toHaveBeenCalledWith(null)
  })
})

describe('ExchangeRateMissing', () => {
  it('links to the exchange rate settings', () => {
    renderAt(<ExchangeRateMissing currency="USD" />, '/x')
    expect(screen.getByRole('link', { name: /Add one under Settings/ })).toHaveAttribute('href', '/settings/exchange-rates')
    expect(isRateMissing(new CodedApiError('EXCHANGE_RATE_NOT_FOUND', 'x'))).toBe(true)
    expect(isRateMissing(new Error('x'))).toBe(false)
  })
})
