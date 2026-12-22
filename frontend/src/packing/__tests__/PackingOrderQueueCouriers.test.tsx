// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { PackingOrderQueue } from '../PackingOrderQueue'
import { AmountVisibilityProvider } from '../../format/amountVisibility'
import type { QueueEntry, SalesOrder } from '../../oms/types'
import type { Courier } from '../../deliveries/courierTypes'

vi.mock('../../deliveries/courierApi')
import * as api from '../../deliveries/courierApi'

function booked(id: string, number: string, date: string, slot = '09:00'): QueueEntry {
  return {
    sales_order: {
      id, number, tenant_id: 't', source: 'woocommerce', status: 'processing', currency_code: 'EUR', billing: { first_name: 'Ann', last_name: 'Lee' },
      total_minor_units: 1000, fulfilled: true, packed: false,
      local_delivery: { date, slot_start: slot, slot_end: '22:00' },
    } as SalesOrder,
    lock: null, in_packing: false,
  }
}

const anna = { id: 'c-1', name: 'Anna', active: true } as Courier
const frozen = { tab: 'frozen' as const, view: 'frozen' as const, split: true, withPacked: false, day: null, setTab: vi.fn(), setDay: vi.fn() }
const entries = [booked('a', '2001', '2026-12-12'), booked('b', '2002', '2026-12-12'), booked('c', '2003', '2026-12-13')]

function renderQueue(withCouriers = true) {
  const refresh = vi.fn()
  render(
    <AmountVisibilityProvider>
      <PackingOrderQueue
        entries={entries} loading={false} error="" activeOrderId={null} activeInProgress={false} currentUserId="me" isAdmin={false}
        nameFor={id => id} onSelect={vi.fn()} onOpenPickList={vi.fn()} queueView={frozen}
        couriers={withCouriers ? { token: 'tok', couriers: [anna], names: new Map([['a', 'Anna']]), refresh } : undefined}
      />
    </AmountVisibilityProvider>,
  )
  return { refresh }
}

const row = (number: string) => screen.getByText(`#${number}`).closest('li') as HTMLElement

beforeEach(() => vi.resetAllMocks())

describe('PackingOrderQueue couriers (Frozen tab)', () => {
  it("shows each order's courier, or No courier", () => {
    renderQueue()
    expect(within(row('2001')).getByText('Courier: Anna')).toBeInTheDocument()
    expect(within(row('2002')).getByText('Courier: No courier')).toBeInTheDocument()
  })

  it('ticks a whole day/slot with Assign all and gives it to a courier', async () => {
    vi.mocked(api.assignDeliveries).mockResolvedValue({ assigned: [{} as never, {} as never], skipped: [] })
    const { refresh } = renderQueue()
    expect(screen.queryByTestId('queue-courier-bar')).not.toBeInTheDocument()

    const firstGroup = screen.getAllByTestId('appointment-group')[0]
    await userEvent.click(within(firstGroup).getByRole('button', { name: /Assign all/ }))

    const bar = screen.getByTestId('queue-courier-bar')
    expect(bar).toHaveTextContent('2 orders ticked')
    await userEvent.selectOptions(within(bar).getByLabelText('Courier'), 'c-1')
    await userEvent.click(within(bar).getByRole('button', { name: 'Assign' }))

    expect(within(bar).getByLabelText('Delivery day')).toHaveValue('2026-12-12')
    await waitFor(() => expect(api.assignDeliveries).toHaveBeenCalledWith('tok', ['a', 'b'], 'c-1', '2026-12-12'))
    expect(await within(bar).findByRole('status')).toHaveTextContent('2 orders assigned.')
    expect(refresh).toHaveBeenCalled()
  })

  it('offers the bar for ticked orders, and takes them off their courier', async () => {
    vi.mocked(api.unassignDeliveries).mockResolvedValue({ skipped: [] })
    renderQueue()

    await userEvent.click(screen.getByRole('checkbox', { name: /2003/ }))
    await userEvent.click(within(screen.getByTestId('queue-courier-bar')).getByRole('button', { name: 'Take off courier' }))

    await waitFor(() => expect(api.unassignDeliveries).toHaveBeenCalledWith('tok', ['c']))
  })

  it('shows no couriers off the Frozen tab', () => {
    renderQueue(false)
    expect(screen.queryByText(/Courier:/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Assign all/ })).not.toBeInTheDocument()
  })
})
