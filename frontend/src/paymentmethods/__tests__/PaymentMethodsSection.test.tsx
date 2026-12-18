// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import type { PaymentAccount, PaymentMethod, PaymentMethodInput, PaymentMethodRef, PaymentMethods } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: auth.role } }) }))
vi.mock('../api', () => ({ listPaymentMethods: vi.fn(), updatePaymentMethods: vi.fn(), getPaymentMethod: vi.fn() }))
const modules = vi.hoisted(() => ({ financial: true }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: (m: string) => m !== 'financial' || modules.financial }) }))
vi.mock('../../bank/api', () => ({ createAccount: vi.fn() }))
vi.mock('../../fx/hooks/useShopCurrency', () => ({ useShopCurrency: () => 'EUR' }))
import * as api from '../api'
import { inputOf } from '../grouping'
import { createAccount } from '../../bank/api'
import type { BankAccount } from '../../bank/types'
import { PaymentMethodsSection } from '../PaymentMethodsSection'

const accounts: PaymentAccount[] = [
  { id: 'fa-revolut', name: 'Revolut merchant', kind: 'payment_provider', provider: 'revolut', active: true, ledger_code: '1110' },
  { id: 'fa-stripe', name: 'Stripe', kind: 'payment_provider', provider: 'stripe', active: true, ledger_code: null },
]
const method = (over: Partial<PaymentMethod>): PaymentMethod => ({
  channel: 'woocommerce', code: 'x', name: '', kind: '', account_id: null, not_paid_at_checkout: false,
  title: '', order_count: 1, last_seen_at: '2026-12-07T10:00:00Z', saved: false, suggestion: null, ...over,
})
const card = method({ channel: 'pos', code: 'Card', name: 'Card terminal', kind: 'card_online', account_id: 'fa-revolut', order_count: 12, saved: true })
const stripe = method({ code: 'stripe_cc', title: 'Credit card', order_count: 3, suggestion: { account_id: 'fa-stripe', not_paid_at_checkout: false } })
const bacs = method({ code: 'bacs', title: 'Bank transfer', suggestion: { account_id: null, not_paid_at_checkout: true } })
const voucher = method({ channel: 'pos', code: 'voucher', title: 'Gift card' })
const shop = (methods: PaymentMethod[]): PaymentMethods => ({ methods, without_method: [], accounts })

// The API answers a save with every method, those sent changed.
function answerSaves() {
  let current = shop([card, stripe, bacs, voucher])
  vi.mocked(api.listPaymentMethods).mockResolvedValue(current)
  const original = new Map([card, stripe, bacs, voucher].map(m => [`${m.channel}:${m.code.toLowerCase()}`, m]))
  vi.mocked(api.updatePaymentMethods).mockImplementation(async (_t, sent: PaymentMethodInput[], unset: PaymentMethodRef[] = []) => {
    current = shop(current.methods.map(m => {
      const s = sent.find(x => x.channel === m.channel && x.code.toLowerCase() === m.code.toLowerCase())
      const u = unset.some(x => x.channel === m.channel && x.code.toLowerCase() === m.code.toLowerCase())
      if (u) return { ...original.get(`${m.channel}:${m.code.toLowerCase()}`)!, saved: false }
      return s ? { ...m, ...s, saved: true, suggestion: s.account_id || s.not_paid_at_checkout ? null : m.suggestion } : m
    }))
    return current
  })
}

function show() {
  render(<MemoryRouter><PaymentMethodsSection /></MemoryRouter>)
}

const group = (name: string) => screen.getByRole('region', { name })

describe('PaymentMethodsSection', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    auth.role = 'customer_owner'
    modules.financial = true
  })

  it('shows what still needs mapping on top, then each account with its ledger code', async () => {
    answerSaves()
    show()

    const needs = await screen.findByRole('region', { name: 'Needs mapping' })
    expect(within(needs).getAllByRole('listitem')).toHaveLength(3)
    expect(within(needs).getByText('stripe_cc')).toBeInTheDocument()
    expect(within(needs).getByRole('button', { name: 'Suggested: Stripe' })).toBeInTheDocument()
    expect(within(needs).getByRole('button', { name: 'Suggested: Not paid at checkout' })).toBeInTheDocument()

    const revolut = group('Revolut merchant')
    expect(within(revolut).getByText('Ledger 1110')).toBeInTheDocument()
    expect(within(revolut).getByDisplayValue('Card terminal')).toBeInTheDocument()
    expect(within(revolut).getByText('Till')).toBeInTheDocument()
    expect(within(revolut).getByText('12 orders')).toBeInTheDocument()
  })

  it('sets where a method goes, and undoes it', async () => {
    answerSaves()
    show()
    await screen.findByRole('region', { name: 'Needs mapping' })

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Where the money of Gift card goes' }), 'fa-stripe')

    expect(api.updatePaymentMethods).toHaveBeenLastCalledWith('t', [
      { channel: 'pos', code: 'voucher', name: '', kind: '', account_id: 'fa-stripe', not_paid_at_checkout: false }])
    expect(await within(group('Stripe')).findByText('voucher')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Saved.')

    await userEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(api.updatePaymentMethods).toHaveBeenLastCalledWith('t', [], [{ channel: 'pos', code: 'voucher' }])
    await waitFor(() => expect(within(group('Needs mapping')).getByText('voucher')).toBeInTheDocument())
    expect(within(group('Needs mapping')).getAllByText('New')).toHaveLength(3)
  })

  it('undoes a saved method by putting back what it was', async () => {
    answerSaves()
    show()
    await screen.findByRole('region', { name: 'Needs mapping' })

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Where the money of Card terminal goes' }), 'fa-stripe')
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))

    expect(api.updatePaymentMethods).toHaveBeenLastCalledWith('t', [inputOf(card)])
  })

  it('counts the orders of each channel without a payment method, which nothing maps', async () => {
    vi.mocked(api.listPaymentMethods).mockResolvedValue({ ...shop([card]), without_method: [{ channel: 'manual', order_count: 4, last_seen_at: '2026-12-07T10:00:00Z' }] })
    show()

    const none = await screen.findByRole('region', { name: 'Orders without a payment method' })
    expect(within(none).getByText('By hand')).toBeInTheDocument()
    expect(within(none).getByText('4 orders')).toBeInTheDocument()
    expect(within(none).queryByRole('combobox')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Every payment method has a place for its money.')
    expect(screen.queryByText(/No payment methods yet/)).not.toBeInTheDocument()
  })

  it('applies every suggestion at once', async () => {
    answerSaves()
    show()

    await userEvent.click(await screen.findByRole('button', { name: 'Apply all 2 suggestions' }))

    expect(api.updatePaymentMethods).toHaveBeenCalledWith('t', [
      { channel: 'woocommerce', code: 'stripe_cc', name: '', kind: '', account_id: 'fa-stripe', not_paid_at_checkout: false },
      { channel: 'woocommerce', code: 'bacs', name: '', kind: '', account_id: null, not_paid_at_checkout: true },
    ])
    expect(await within(group('Not paid at checkout')).findByText('bacs')).toBeInTheDocument()
  })

  it('names a method when leaving its field', async () => {
    answerSaves()
    show()
    const name = await screen.findByRole('textbox', { name: 'Name for stripe_cc' })
    expect(name).toHaveAttribute('placeholder', 'Credit card')

    await userEvent.type(name, ' Stripe cards {enter}')

    expect(api.updatePaymentMethods).toHaveBeenCalledWith('t', [expect.objectContaining({ code: 'stripe_cc', name: 'Stripe cards' })])
  })

  it('moves and sets the kind of the selected methods together', async () => {
    answerSaves()
    show()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Gift card' }))
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Credit card' }))

    const bar = screen.getByRole('region', { name: 'Selected payment methods' })
    expect(within(bar).getByText('2 selected')).toBeInTheDocument()
    await userEvent.selectOptions(within(bar).getByRole('combobox', { name: 'Set kind…' }), 'voucher')

    expect(api.updatePaymentMethods).toHaveBeenCalledWith('t', [
      expect.objectContaining({ code: 'stripe_cc', kind: 'voucher' }), expect.objectContaining({ code: 'voucher', kind: 'voucher' })])
    expect(screen.queryByRole('region', { name: 'Selected payment methods' })).not.toBeInTheDocument()
  })

  it('says so when every method is mapped, and when there are none yet', async () => {
    vi.mocked(api.listPaymentMethods).mockResolvedValue(shop([card]))
    show()
    expect(await screen.findByText('Every payment method has a place for its money.')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Needs mapping' })).not.toBeInTheDocument()
  })

  it('shows the empty state for a new shop', async () => {
    vi.mocked(api.listPaymentMethods).mockResolvedValue(shop([]))
    show()
    expect(await screen.findByText(/No payment methods yet/)).toBeInTheDocument()
  })

  it('lets others read without changing', async () => {
    auth.role = 'customer_staff'
    answerSaves()
    show()
    expect(await screen.findByText('Only owners and admins can change payment methods.')).toBeInTheDocument()
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Suggested/ })).not.toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Where the money of Card terminal goes' })).toBeDisabled()
  })

  it('shows why a save failed', async () => {
    answerSaves()
    vi.mocked(api.updatePaymentMethods).mockRejectedValue(new CodedApiError('PAYMENT_METHOD_ACCOUNT_NOT_FOUND', 'gone'))
    show()
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Where the money of Gift card goes' }), 'fa-stripe')
    expect(await screen.findByRole('alert')).toHaveTextContent('That account no longer exists. Reload and pick another.')
  })

  it('marks a method the shop never saved as new', async () => {
    answerSaves()
    show()

    const needs = await screen.findByRole('region', { name: 'Needs mapping' })
    expect(within(needs).getAllByText('New')).toHaveLength(3)
    expect(within(group('Revolut merchant')).queryByText('New')).not.toBeInTheDocument()
  })

  it('shows a method\'s last orders, each linked', async () => {
    answerSaves()
    vi.mocked(api.getPaymentMethod).mockResolvedValue({ ...inputOf(card), saved: true, recent_orders: [
      { id: 'o-2', number: 'POS-12', occurred_at: '2026-12-07T10:00:00Z', total_minor: 2450, currency: 'EUR' },
      { id: 'o-1', number: 'POS-11', occurred_at: '2026-12-06T10:00:00Z', total_minor: 990, currency: 'EUR' },
    ] })
    show()

    await userEvent.click(await within(await screen.findByRole('region', { name: 'Revolut merchant' })).findByRole('button', { name: '12 orders' }))
    const card_ = await screen.findByRole('dialog', { name: 'Last orders' })
    expect(await within(card_).findByRole('link', { name: 'POS-12' })).toHaveAttribute('href', '/sales-orders/o-2')
    expect(within(card_).getAllByRole('link')).toHaveLength(2)
    expect(api.getPaymentMethod).toHaveBeenCalledWith('t', 'pos', 'Card')
  })

  it('adds an account from a method\'s row and sends its money there', async () => {
    answerSaves()
    vi.mocked(createAccount).mockResolvedValue({ id: 'fa-new' } as BankAccount)
    show()

    const needs = await screen.findByRole('region', { name: 'Needs mapping' })
    await userEvent.selectOptions(within(needs).getByLabelText('Where the money of Credit card goes'), '+ Add account')
    const form = screen.getByRole('form', { name: 'Add an account' })
    expect(within(form).getByLabelText('Account name')).toHaveValue('Credit card')
    await userEvent.clear(within(form).getByLabelText('Account name'))
    await userEvent.type(within(form).getByLabelText('Account name'), 'Example Pay')
    await userEvent.click(within(form).getByRole('button', { name: 'Add' }))

    await waitFor(() => expect(createAccount).toHaveBeenCalledWith('t', expect.objectContaining({
      name: 'Example Pay', kind: 'payment_provider', provider: 'other', currency: 'EUR', active: true,
    })))
    await waitFor(() => expect(api.updatePaymentMethods).toHaveBeenCalledWith('t', [expect.objectContaining({
      channel: 'woocommerce', code: 'stripe_cc', account_id: 'fa-new', not_paid_at_checkout: false,
    })]))
  })

  it('offers no new account without the financial module', async () => {
    modules.financial = false
    answerSaves()
    show()

    const needs = await screen.findByRole('region', { name: 'Needs mapping' })
    expect(within(needs).queryAllByRole('option', { name: '+ Add account' })).toHaveLength(0)
  })

  describe('dragging', () => {
    const dataTransfer = () => ({ setData: vi.fn(), setDragImage: vi.fn(), effectAllowed: '', dropEffect: '' })
    const dragOnto = (key: string, name: string) => {
      fireEvent.dragStart(screen.getByTestId(`drag-${key}`), { dataTransfer: dataTransfer() })
      const region = screen.getByRole('region', { name })
      fireEvent.dragOver(region, { dataTransfer: dataTransfer() })
      fireEvent.drop(region, { dataTransfer: dataTransfer() })
    }

    it('sends a method\'s money to the account it is dropped on, even one without methods yet', async () => {
      answerSaves()
      show()
      await screen.findByRole('region', { name: 'Needs mapping' })
      expect(screen.queryByRole('region', { name: 'Stripe' })).not.toBeInTheDocument()

      fireEvent.dragStart(screen.getByTestId('drag-pos:voucher'), { dataTransfer: dataTransfer() })
      const stripe = screen.getByRole('region', { name: 'Stripe' })
      expect(within(stripe).getByText('Drop here to send their money to this account')).toBeInTheDocument()
      fireEvent.dragOver(stripe, { dataTransfer: dataTransfer() })
      fireEvent.drop(stripe, { dataTransfer: dataTransfer() })

      await waitFor(() => expect(api.updatePaymentMethods).toHaveBeenCalledWith('t', [
        { channel: 'pos', code: 'voucher', name: '', kind: '', account_id: 'fa-stripe', not_paid_at_checkout: false }]))
      expect(await within(group('Stripe')).findByText('voucher')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Undo' })).toBeInTheDocument()
    })

    it('takes the other selected methods along', async () => {
      answerSaves()
      show()
      await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Gift card' }))
      await userEvent.click(screen.getByRole('checkbox', { name: 'Select Credit card' }))

      dragOnto('pos:voucher', 'Not paid at checkout')

      await waitFor(() => expect(api.updatePaymentMethods).toHaveBeenCalledWith('t', expect.arrayContaining([
        expect.objectContaining({ code: 'voucher', account_id: null, not_paid_at_checkout: true }),
        expect.objectContaining({ code: 'stripe_cc', account_id: null, not_paid_at_checkout: true }),
      ])))
      expect(vi.mocked(api.updatePaymentMethods).mock.calls[0][1]).toHaveLength(2)
      expect(screen.queryByRole('region', { name: 'Selected payment methods' })).not.toBeInTheDocument()
    })

    it('saves nothing when dropped where it already is', async () => {
      answerSaves()
      show()
      await screen.findByRole('region', { name: 'Revolut merchant' })

      dragOnto('pos:card', 'Revolut merchant')

      expect(api.updatePaymentMethods).not.toHaveBeenCalled()
      expect(screen.queryByRole('region', { name: 'Stripe' })).not.toBeInTheDocument()
    })

    it('has no handles for those who only read', async () => {
      auth.role = 'customer_staff'
      answerSaves()
      show()
      await screen.findByRole('region', { name: 'Needs mapping' })

      expect(screen.queryByTestId('drag-pos:voucher')).not.toBeInTheDocument()
    })
  })
})
