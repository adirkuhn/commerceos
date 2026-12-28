// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi } from 'vitest'
import { PackingReviewView } from '../PackingReviewView'
import { PackingDoneView } from '../PackingDoneView'
import { packingChanges } from '../../scanner/packLineBreakdown'
import type { SalesOrder } from '../../oms/types'
import type { PackingSessionDetail } from '../../scanner/types'
import type { PackingCustomerMessage } from '../customerMessage/usePackingCustomerMessage'

vi.mock('../../pms/api', () => ({ listProductMedia: vi.fn().mockResolvedValue([]) }))

const order = {
  id: 'so-1', number: '1001', external_order_id: 'ext-1', currency_code: 'EUR', total_minor_units: 5000,
  billing: { first_name: 'Jane', last_name: 'Doe' }, shipping: { first_name: 'Jane', last_name: 'Doe', city: 'Amsterdam', country: 'NL' },
} as SalesOrder

function session(overrides: Partial<PackingSessionDetail> = {}): PackingSessionDetail {
  return {
    session: { id: 'pack-1', sales_order_id: 'so-1', status: 'in_progress', started_at: '', completed_by: '' },
    line_items: [{ id: 'li-1', sku_id: 'sku-1', name: 'Widget', sku_code: 'WIDGET-1', barcode: '', quantity: 2, price_minor_units: 1000, total_minor_units: 2000 }],
    scans: [],
    ...overrides,
  }
}

const refunded = session({
  scans: [
    { id: 's1', session_id: 'pack-1', line_item_id: 'li-1', sku_id: 'sku-1', action_type: 'refund', quantity: 2, reason: 'No stock', scanned_at: '', scanned_by: '' },
    { id: 's2', session_id: 'pack-1', line_item_id: null, sku_id: 'sku-4', action_type: 'new_item', quantity: 1, reason: 'Gift box', price_minor_units: 250, scanned_at: '', scanned_by: '' },
  ],
})

function renderReview(s: PackingSessionDetail, customerMessage?: PackingCustomerMessage) {
  render(
    <MemoryRouter>
      <PackingReviewView token="tok" order={order} session={s} error="" completing={false} labelAction={null} customerMessage={customerMessage} onConfirm={vi.fn()} onBack={vi.fn()} />
    </MemoryRouter>,
  )
}

describe('PackingReviewView', () => {
  it('says everything is packed when nothing changed', () => {
    renderReview(session({ scans: [{ id: 's1', session_id: 'pack-1', line_item_id: 'li-1', sku_id: 'sku-1', action_type: 'pack', quantity: 2, scanned_at: '', scanned_by: '' }] }))
    expect(screen.getByText('Every line is fully packed.')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Changes to this order' })).not.toBeInTheDocument()
  })

  it('lists refunds and added items instead of "fully packed"', () => {
    renderReview(refunded)
    expect(screen.queryByText('Every line is fully packed.')).not.toBeInTheDocument()
    const changes = screen.getByRole('region', { name: 'Changes to this order' })
    expect(changes).toHaveTextContent('Refunded × 2 – do not pack')
    expect(changes).toHaveTextContent('Reason: No stock')
    expect(changes).toHaveTextContent('Added: 1 × Gift box')
  })

  it('shows "Message the customer" with the changes', () => {
    renderReview(refunded, {
      preview: { change_kind: 'refund', default_on: true, message: { state: 'no_recipient', template_name: 'Item refunded', channel: 'email', recipient: '', subject: '', body: '' } },
      loading: false, error: '', ready: false, send: false, setSend: vi.fn(), note: '', setNote: vi.fn(),
      language: '', languageChosen: false, setLanguage: vi.fn(), remember: false, setRemember: vi.fn(), choice: () => ({ send: false, note: '' }),
    })
    const block = screen.getByRole('region', { name: 'Message the customer' })
    expect(block).toHaveTextContent("This customer has no email address or WhatsApp number, so they can't be told.")
    expect(screen.getByRole('button', { name: 'Confirm & complete' })).toBeEnabled()
  })

  // #335: the added item comes off the refund; the review shows what goes
  // back -- the same figures finishing records.
  const withMoney = (money: NonNullable<PackingCustomerMessage['preview']>['money']): PackingCustomerMessage => ({
    preview: { change_kind: 'refund', default_on: true, money },
    loading: false, error: '', ready: false, send: false, setSend: vi.fn(), note: '', setNote: vi.fn(),
    language: '', languageChosen: false, setLanguage: vi.fn(), remember: false, setRemember: vi.fn(), choice: () => undefined,
  })

  it('shows the refund less the items added with a price', () => {
    renderReview(refunded, withMoney({ currency_code: 'EUR', refunded_minor_units: 1041, added_minor_units: 799, to_pay_back_minor_units: 242, still_to_pay_minor_units: 0 }))
    const money = screen.getByRole('region', { name: 'Money' })
    expect(money).toHaveTextContent('Refunded items')
    expect(money).toHaveTextContent('10.41')
    expect(money).toHaveTextContent('7.99')
    expect(screen.getByTestId('settlement-pay-back')).toHaveTextContent('2.42')
    expect(screen.queryByTestId('settlement-still-to-pay')).not.toBeInTheDocument()
    expect(screen.getByTestId('added-price')).toHaveTextContent('2.50')
  })

  it('says nothing goes back and what is still to pay when the added items cost more', () => {
    renderReview(refunded, withMoney({ currency_code: 'EUR', refunded_minor_units: 500, added_minor_units: 700, to_pay_back_minor_units: 0, still_to_pay_minor_units: 200 }))
    expect(screen.getByTestId('settlement-pay-back')).toHaveTextContent('0.00')
    expect(screen.getByTestId('settlement-still-to-pay')).toHaveTextContent('2.00')
    expect(screen.getByText('The added items cost as much as the refunded ones or more: nothing is paid back.')).toBeInTheDocument()
    expect(screen.getByText('Nothing is charged automatically: the invoice stays open for this amount.')).toBeInTheDocument()
  })
})

describe('PackingDoneView', () => {
  it('lists the changes the session applied', () => {
    render(
      <PackingDoneView token="tok" order={order} missingItems={[]} changes={packingChanges(refunded.line_items, refunded.scans)} labelAction={null} onBack={vi.fn()} />,
    )
    const changes = screen.getByRole('region', { name: 'Changes to this order' })
    expect(changes).toHaveTextContent('Widget')
    expect(changes).toHaveTextContent('Refunded × 2 – do not pack')
  })

  it('lists no changes when there were none', () => {
    render(<PackingDoneView token="tok" order={order} missingItems={[]} changes={packingChanges([], [])} labelAction={null} onBack={vi.fn()} />)
    expect(screen.queryByRole('region', { name: 'Changes to this order' })).not.toBeInTheDocument()
  })
})
