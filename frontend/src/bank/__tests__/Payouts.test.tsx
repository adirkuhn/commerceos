// @vitest-environment jsdom
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { bankAccount } from './fixtures'
import { payoutLine, providerPayout, providerPayoutDetail } from './fixtures.payouts'

vi.mock('../api', () => ({
  previewStatement: vi.fn(), importStatement: vi.fn(), saveMapping: vi.fn(), importPayouts: vi.fn(),
  listPayouts: vi.fn(), getProviderPayout: vi.fn(), getAccount: vi.fn(),
}))
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { OPEN_DELAY } from '../../entities/EntityHoverCard'
import { ImportDialog } from '../ImportDialog'
import { PayoutsSection } from '../PayoutsSection'
import { ProviderPayoutPage } from '../ProviderPayoutPage'

beforeEach(() => vi.clearAllMocks())

const stripe = bankAccount({ id: 'acc-s', name: 'Stripe', kind: 'payment_provider', provider: 'stripe', iban: '' })

describe('PayoutsSection', () => {
  it('lists each payout with its payments, refunds, fees and net, linked to its page', async () => {
    vi.mocked(api.listPayouts).mockResolvedValue({ data: [providerPayout(), providerPayout({ id: 'po-2', external_id: 'po_TEST2', bank_transaction_id: null })],
      meta: { total: 2, page: 1, per_page: 20 } })
    renderAt(<PayoutsSection token="t" accountId="acc-s" currency="EUR" reload={0} />, '/bank/acc-s')

    const table = await screen.findByRole('table')
    expect(api.listPayouts).toHaveBeenCalledWith('t', 'acc-s', { page: 1, per_page: 20 })
    const row = within(table).getByRole('link', { name: 'po_TEST1' }).closest('tr')!
    expect(row).toHaveTextContent('100.00')
    expect(row).toHaveTextContent('-€50.00')
    expect(row).toHaveTextContent('-€16.65')
    expect(row).toHaveTextContent('33.35')
    expect(row).toHaveTextContent('Matched')
    expect(within(table).getByRole('link', { name: 'po_TEST1' })).toHaveAttribute('href', '/bank/payouts/po-1')
    expect(within(table).getByRole('link', { name: 'po_TEST2' }).closest('tr')).toHaveTextContent('Not matched yet')
  })

  // The list of payouts opens each by its link: no card for the payout
  // itself (it would offer the same page again).
  it('shows no hover card for its own payouts', async () => {
    vi.mocked(api.listPayouts).mockResolvedValue({ data: [providerPayout()], meta: { total: 1, page: 1, per_page: 20 } })
    renderAt(<PayoutsSection token="t" accountId="acc-s" currency="EUR" reload={0} />, '/bank/acc-s')
    const link = await screen.findByRole('link', { name: 'po_TEST1' })
    act(() => link.focus())
    await new Promise(r => setTimeout(r, OPEN_DELAY + 50))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(link.closest('[aria-describedby]')).toBeNull()
  })

  it('keeps its page in the URL, so Back and a reload come back to it', async () => {
    vi.mocked(api.listPayouts).mockResolvedValue({ data: [providerPayout()], meta: { total: 45, page: 1, per_page: 20 } })
    const { router } = renderAt(<PayoutsSection token="t" accountId="acc-s" currency="EUR" reload={0} />, '/bank/acc-s', '/bank/acc-s?payouts_page=2')
    await screen.findByRole('table')
    expect(api.listPayouts).toHaveBeenLastCalledWith('t', 'acc-s', { page: 2, per_page: 20 })

    await userEvent.click(screen.getByRole('button', { name: /next/i }))
    await waitFor(() => expect(router.state.location.search).toContain('payouts_page=3'))
    expect(api.listPayouts).toHaveBeenLastCalledWith('t', 'acc-s', { page: 3, per_page: 20 })
  })

  it('shows nothing for an account without payouts, and the API error when the list fails', async () => {
    vi.mocked(api.listPayouts).mockResolvedValue({ data: [], meta: { total: 0, page: 1, per_page: 20 } })
    const { unmount } = renderAt(<PayoutsSection token="t" accountId="acc-s" currency="EUR" reload={0} />, '/bank/acc-s')
    await waitFor(() => expect(api.listPayouts).toHaveBeenCalled())
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    unmount()

    vi.mocked(api.listPayouts).mockRejectedValue(new CodedApiError('BANK_PAYOUTS_NOT_PROVIDER', 'x'))
    renderAt(<PayoutsSection token="t" accountId="acc-s" currency="EUR" reload={0} />, '/bank/acc-s')
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})

describe('ProviderPayoutPage', () => {
  it('shows the totals, the bank and fee rows, and each movement with the invoice it paid', async () => {
    vi.mocked(api.getProviderPayout).mockResolvedValue(providerPayoutDetail([
      payoutLine(),
      payoutLine({ id: 'l-2', external_id: 'txn_2', kind: 'refund', gross_minor: -2000, fee_minor: 0, net_minor: -2000, payment_ref: '',
        description: 'Refund', invoice_payment_id: null, invoice_id: null, invoice_number: '' }),
      payoutLine({ id: 'l-3', external_id: 'txn_3', kind: 'dispute', gross_minor: -3000, fee_minor: 1500, net_minor: -4500, payment_ref: '',
        description: 'Chargeback', invoice_payment_id: null, invoice_id: null, invoice_number: '', transaction_id: 'tx-cb' }),
    ]))
    vi.mocked(api.getAccount).mockResolvedValue(stripe)
    const onBack = vi.fn()
    renderAt(<ProviderPayoutPage token="t" id="po-1" onBack={onBack} />, '/bank/payouts/po-1')

    expect(await screen.findByRole('heading', { name: 'po_TEST1' })).toBeInTheDocument()
    expect(api.getProviderPayout).toHaveBeenCalledWith('t', 'po-1')
    expect(screen.getByRole('link', { name: 'Received in the bank' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Fees booked' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '2026-0001' })).toHaveAttribute('href', '/invoices/inv-1')
    expect(screen.getByText('No payment found')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Row to match' })).toBeInTheDocument()
    expect(screen.getByText('Chargeback', { selector: 'td' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: /Stripe/ }))
    expect(onBack).toHaveBeenCalledWith('acc-s')
  })

  it('says so when the payout is not there', async () => {
    vi.mocked(api.getProviderPayout).mockRejectedValue(new CodedApiError('BANK_PROVIDER_PAYOUT_NOT_FOUND', 'x'))
    renderAt(<ProviderPayoutPage token="t" id="po-x" onBack={vi.fn()} />, '/bank/payouts/po-x')
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})

describe('ImportDialog for payouts', () => {
  it("reads Stripe's report straight in and says what booking it did", async () => {
    vi.mocked(api.previewStatement).mockResolvedValue({ format: 'stripe_payouts', delimiter: 'comma', rows: [], mapped: false })
    vi.mocked(api.importPayouts).mockResolvedValue({
      import: { id: 'imp-1', account_id: 'acc-s', format: 'stripe_payouts', file_name: 'r.csv', added: 2, skipped: 0, adopted: 0, created_at: '' },
      added: 2, known: 1, payouts: [providerPayout()],
      booking: { fees_booked: 2, rows_matched: 1, rows_adopted: 1, lines_linked: 5, unlinked: 1, rows_added: 1, locked: ['po_OLD'] },
      skipped: [{ external_id: 'po_USD', currency: 'USD', reason: 'currency' }, { external_id: 'po_PART', currency: 'EUR', reason: 'incomplete' }],
    })
    const onImported = vi.fn()
    renderAt(<ImportDialog token="t" accounts={[stripe]} accountId="acc-s" payouts onImported={onImported} onClose={vi.fn()} />, '/bank/acc-s')

    expect(screen.getByRole('heading', { name: 'Import a payout report' })).toBeInTheDocument()
    const file = new File(['x'], 'r.csv', { type: 'text/csv' })
    await userEvent.upload(screen.getByLabelText('Statement file'), file)
    await userEvent.click(await screen.findByRole('button', { name: 'Import' }))

    await waitFor(() => expect(api.importPayouts).toHaveBeenCalledWith('t', file, 'acc-s'))
    expect(api.importStatement).not.toHaveBeenCalled()
    expect(await screen.findByText('2 payouts added, 1 already there.')).toBeInTheDocument()
    expect(screen.getByText('Fees booked for 2, 2 matched to the bank, 5 payments linked.')).toBeInTheDocument()
    expect(screen.getByText(/1 payment or refund has no matching payment/)).toBeInTheDocument()
    expect(screen.getByText(/1 chargeback or other movement added/)).toBeInTheDocument()
    expect(screen.getByText(/kept but not booked: po_OLD/)).toBeInTheDocument()
    expect(screen.getByText(/another currency than the account's, not read: po_USD \(USD\)\.$/)).toBeInTheDocument()
    expect(screen.getByText(/Only partly in this statement, not read: po_PART\./)).toBeInTheDocument()
    expect(onImported).toHaveBeenCalled()
  })

  it("maps another provider's CSV with its payout, fee and type columns", async () => {
    vi.mocked(api.previewStatement).mockResolvedValue({ format: 'csv', delimiter: 'comma', mapped: false,
      rows: [['Date', 'Payout', 'Amount', 'Fee', 'Type'], ['01-11-2026', 'P1', '10.00', '0.20', 'PAYMENT']] })
    vi.mocked(api.saveMapping).mockImplementation(async (_t, _a, m) => m)
    vi.mocked(api.importPayouts).mockResolvedValue({
      import: { id: 'imp-1', account_id: 'acc-s', format: 'payouts_csv', file_name: 'r.csv', added: 0, skipped: 0, adopted: 0, created_at: '' },
      added: 1, known: 0, payouts: [], booking: null, skipped: [],
    })
    renderAt(<ImportDialog token="t" accounts={[stripe]} accountId="acc-s" payouts onImported={vi.fn()} onClose={vi.fn()} />, '/bank/acc-s')

    await userEvent.upload(screen.getByLabelText('Statement file'), new File(['x'], 'r.csv', { type: 'text/csv' }))
    const map = await screen.findByRole('region', { name: 'Which column holds what?' })
    const save = screen.getByRole('button', { name: 'Save columns and import' })
    await userEvent.selectOptions(within(map).getByLabelText('Column 1'), 'date')
    await userEvent.selectOptions(within(map).getByLabelText('Column 3'), 'amount')
    expect(save).toBeDisabled()
    await userEvent.selectOptions(within(map).getByLabelText('Column 2'), 'payout')
    await userEvent.selectOptions(within(map).getByLabelText('Column 4'), 'fee')
    await userEvent.selectOptions(within(map).getByLabelText('Column 5'), 'type')
    expect(save).toBeEnabled()
    await userEvent.click(save)

    await waitFor(() => expect(api.saveMapping).toHaveBeenCalledWith('t', 'acc-s', expect.objectContaining({
      date_column: 0, payout_column: 1, amount_column: 2, fee_column: 3, type_column: 4, debit_column: null, credit_column: null,
    })))
    expect(await screen.findByText('1 payouts added, 0 already there.')).toBeInTheDocument()
  })
})
