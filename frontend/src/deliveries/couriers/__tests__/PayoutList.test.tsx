// @vitest-environment jsdom
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi } from 'vitest'
import { PayoutList } from '../PayoutList'
import { payout } from './fixtures'
import { forgetSummaries } from '../../../entities/summaries'
import { OPEN_DELAY } from '../../../entities/EntityHoverCard'

vi.mock('../../courierApi')
// The pages are only reached with the deliveries module on.
vi.mock('../../../modules/ModulesProvider', async importOriginal => ({
  ...await importOriginal<typeof import('../../../modules/ModulesProvider')>(), useModules: () => ({ isOn: () => true }),
}))
import * as api from '../../courierApi'

function renderList(props: Partial<Parameters<typeof PayoutList>[0]> = {}) {
  const onMarkPaid = vi.fn()
  const onPage = vi.fn()
  render(
    <MemoryRouter>
      <PayoutList courierId="c-1" payouts={[payout(), payout({ id: 'p-2', status: 'paid', invoice_reference: 'INV-9', paid_on: '2026-12-20', deliveries: 1 }),
        payout({ id: 'p-3', status: 'voided' })]} total={3} page={1} onPage={onPage} canEdit onMarkPaid={onMarkPaid} {...props} />
    </MemoryRouter>,
  )
  return { onMarkPaid, onPage }
}

describe('PayoutList', () => {
  it('shows each payment with its status, shipments and a link to its page', () => {
    renderList()
    const rows = screen.getAllByTestId('payout')
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent('To pay')
    expect(rows[0]).toHaveTextContent('2 shipments')
    expect(rows[1]).toHaveTextContent('Paid')
    expect(rows[1]).toHaveTextContent('Invoice INV-9')
    expect(rows[2]).toHaveTextContent('Voided')
    expect(within(rows[0]).getAllByRole('link')[0]).toHaveAttribute('href', '/couriers/c-1/payouts/p-1')
  })

  // A list of payments opens each one by its link: no card for the
  // payment itself (the card would offer the same page again).
  it("shows no card for a payment in the payments list", async () => {
    forgetSummaries()
    renderList()
    act(() => within(screen.getAllByTestId('payout')[0]).getAllByRole('link')[0].focus())
    await new Promise(r => setTimeout(r, OPEN_DELAY + 50))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(api.getPayout).not.toHaveBeenCalled()
  })

  it('offers Mark as paid only on a payment still to pay', async () => {
    const { onMarkPaid } = renderList()
    const buttons = screen.getAllByRole('button', { name: 'Mark as paid' })
    expect(buttons).toHaveLength(1)
    await userEvent.click(buttons[0])
    expect(onMarkPaid).toHaveBeenCalledWith(expect.objectContaining({ id: 'p-1' }))
  })

  it('offers nothing to a reader', () => {
    renderList({ canEdit: false })
    expect(screen.queryByRole('button', { name: 'Mark as paid' })).not.toBeInTheDocument()
  })

  it('pages through many payments', async () => {
    const { onPage } = renderList({ total: 25 })
    await userEvent.click(screen.getByRole('button', { name: /next/i }))
    expect(onPage).toHaveBeenCalledWith(2)
  })

  it('says when there are none', () => {
    renderList({ payouts: [], total: 0 })
    expect(screen.getByText('No payments yet.')).toBeInTheDocument()
  })
})
