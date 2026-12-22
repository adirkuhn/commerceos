// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { AssignCourierBar, defaultAssignDay } from '../AssignCourierBar'
import type { Courier } from '../../courierTypes'

vi.mock('../../courierApi')
import * as api from '../../courierApi'

const courier = (id: string, name: string, active = true): Courier => ({
  id, name, kind: 'person', email: '', phone: '', currency_code: 'EUR', vat_rate_basis_points: 0,
  default_rate: { fixed_minor: 500, per_km_minor: 0 }, method_rates: [], active, created_at: '', updated_at: '',
})

beforeEach(() => vi.resetAllMocks())

describe('AssignCourierBar', () => {
  it('offers only active couriers and assigns on the chosen day', async () => {
    vi.mocked(api.assignDeliveries).mockResolvedValue({ assigned: [{} as never], skipped: [{ sales_order_id: 'so-2', code: 'DELIVERY_ASSIGNMENT_PAID' }] })
    const onDone = vi.fn()
    render(<AssignCourierBar token="tok" orderIds={['so-1', 'so-2']} couriers={[courier('c-1', 'Jan'), courier('c-2', 'Old', false)]} onDone={onDone} />)

    expect(screen.queryByRole('option', { name: 'Old' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Assign' })).toBeDisabled()
    await userEvent.selectOptions(screen.getByLabelText('Courier'), 'c-1')
    await userEvent.type(screen.getByLabelText('Delivery day'), '2026-12-12')
    await userEvent.click(screen.getByRole('button', { name: 'Assign' }))

    await waitFor(() => expect(api.assignDeliveries).toHaveBeenCalledWith('tok', ['so-1', 'so-2'], 'c-1', '2026-12-12'))
    expect(onDone).toHaveBeenCalledWith(expect.stringMatching(/^1 order assigned\. 1 order skipped: .+/))
  })

  it('takes orders off their courier', async () => {
    vi.mocked(api.unassignDeliveries).mockResolvedValue({ skipped: [] })
    const onDone = vi.fn()
    render(<AssignCourierBar token="tok" orderIds={['so-1', 'so-2']} couriers={[courier('c-1', 'Jan')]} onDone={onDone} />)

    await userEvent.click(screen.getByRole('button', { name: 'Take off courier' }))

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('2 orders taken off their courier.'))
  })

  it('reports a failure', async () => {
    vi.mocked(api.unassignDeliveries).mockRejectedValue(new Error('down'))
    const onDone = vi.fn()
    render(<AssignCourierBar token="tok" orderIds={['so-1']} couriers={[courier('c-1', 'Jan')]} onDone={onDone} />)

    await userEvent.click(screen.getByRole('button', { name: 'Take off courier' }))

    await waitFor(() => expect(onDone).toHaveBeenCalled())
  })

  it("starts on the ticked orders' booked day and sends it", async () => {
    vi.mocked(api.assignDeliveries).mockResolvedValue({ assigned: [{} as never], skipped: [] })
    render(<AssignCourierBar token="tok" orderIds={['so-1']} orderDays={['2026-12-20']} couriers={[courier('c-1', 'Jan')]} onDone={vi.fn()} />)

    expect(screen.getByLabelText('Delivery day')).toHaveValue('2026-12-20')
    await userEvent.selectOptions(screen.getByLabelText('Courier'), 'c-1')
    await userEvent.click(screen.getByRole('button', { name: 'Assign' }))

    await waitFor(() => expect(api.assignDeliveries).toHaveBeenCalledWith('tok', ['so-1'], 'c-1', '2026-12-20'))
  })

  it('shows nothing without an active courier', () => {
    const { container } = render(<AssignCourierBar token="tok" orderIds={['so-1']} couriers={[]} onDone={vi.fn()} />)
    expect(container).toBeEmptyDOMElement()
  })
})

describe('defaultAssignDay', () => {
  it("is the orders' one booked day, else today when none is booked, else empty (each keeps its own)", () => {
    expect(defaultAssignDay(['2026-12-20', '2026-12-20'], '2026-12-21')).toBe('2026-12-20')
    expect(defaultAssignDay([null, undefined], '2026-12-21')).toBe('2026-12-21')
    expect(defaultAssignDay(['2026-12-20', null], '2026-12-21')).toBe('')
    expect(defaultAssignDay(['2026-12-20', '2026-12-22'], '2026-12-21')).toBe('')
    expect(defaultAssignDay(undefined, '2026-12-21')).toBe('')
  })
})
