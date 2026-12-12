// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import Handover from '../../pages/Handover'
import { renderAt } from '../../test/renderAt'
import { CodedApiError } from '../../api/codedApiError'
import type { HandoverPackage } from '../types'

vi.mock('../api')
vi.mock('../../deliveries/courierApi', () => ({ listCouriers: vi.fn() }))
vi.mock('../../shipping/setup/api', () => ({ listCarriers: vi.fn(), listShippingProviders: vi.fn() }))
vi.mock('../../team/api', () => ({ listMembers: vi.fn() }))
vi.mock('../../scanner/errorSound', () => ({ playErrorSound: vi.fn() }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: 'customer_user' } }) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ ready: true, isOn: () => true }) }))

import * as api from '../api'
import * as courierApi from '../../deliveries/courierApi'
import * as setupApi from '../../shipping/setup/api'
import { playErrorSound } from '../../scanner/errorSound'
import * as teamApi from '../../team/api'

const pkg = (n: string, carrier = 1): HandoverPackage => ({
  shipment_id: `sh-${n}`, sales_order_id: `so-${n}`, order_number: n, barcode: `3S${n}`, carrier,
  recipient_name: `Jane ${n}`, postal_code: '1012 LG', city: 'Amsterdam', packed_at: '2026-12-12T09:00:00Z', courier_id: null,
})

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(courierApi.listCouriers).mockResolvedValue([{ id: 'k1', name: 'Jan', active: true } as never])
  vi.mocked(setupApi.listShippingProviders).mockResolvedValue([{ id: 'm', kind: 'myparcel', store_url: '', enabled: true, carriers: ['postnl', 'dpd'] }])
  vi.mocked(setupApi.listCarriers).mockResolvedValue([{ key: 'postnl', name: 'PostNL', built_in: true }, { key: 'dpd', name: 'DPD', built_in: true }])
  vi.mocked(api.listReady).mockResolvedValue({ data: [pkg('1001'), pkg('1002')], meta: { total: 2, page: 1, per_page: 20 } })
  vi.mocked(api.listHandovers).mockResolvedValue([])
  vi.mocked(teamApi.listMembers).mockResolvedValue([])
})

describe('Handover page', () => {
  it('lists couriers and carriers and opens one in the URL', async () => {
    const { router } = renderAt(<Handover />, '/handover')
    const couriers = await screen.findByRole('region', { name: 'Couriers' })
    expect(within(couriers).getByText('Jan')).toBeInTheDocument()
    const carriers = screen.getByRole('region', { name: 'Carriers' })
    expect(within(carriers).getAllByTestId('handover-handler').map(b => b.textContent)).toEqual(['PostNL', 'DPD'])

    await userEvent.click(within(carriers).getByText('PostNL'))
    await waitFor(() => expect(router.state.location.search).toBe('?handler=carrier%3Apostnl'))
    expect(await screen.findByText('Hand over to PostNL')).toBeInTheDocument()
    expect(api.listReady).toHaveBeenCalledWith('tok', { handler: 'carrier:postnl', q: '', page: 1, perPage: 20 })
  })

  it('scans a label into the handover and confirms it', async () => {
    vi.mocked(api.scanPackage).mockResolvedValue(pkg('1001'))
    vi.mocked(api.confirmHandover).mockResolvedValue({ id: 'ho-1', handler: 'carrier:postnl', created_by: 'u', created_at: '2026-12-12T15:00:00Z', items: [pkg('1001')] })
    renderAt(<Handover />, '/handover', '/handover?handler=carrier:postnl')
    const scan = await screen.findByRole('textbox', { name: 'Scan a label' })

    await userEvent.type(scan, '3S1001{Enter}')
    expect(api.scanPackage).toHaveBeenCalledWith('tok', 'carrier:postnl', '3S1001')
    const basket = screen.getByRole('region', { name: 'This handover' })
    await within(basket).findByText('#1001')
    expect(scan).toHaveValue('')

    await userEvent.click(within(basket).getByRole('button', { name: 'Hand 1 package to PostNL' }))
    expect(api.confirmHandover).toHaveBeenCalledWith('tok', 'carrier:postnl', ['sh-1001'])
    expect(await screen.findByText('1 package handed to PostNL.')).toBeInTheDocument()
    expect(within(basket).queryByText('#1001')).not.toBeInTheDocument()
  })

  it('refuses a wrong-carrier scan with a blocking alert and a beep, then returns to the scan box', async () => {
    vi.mocked(api.scanPackage).mockRejectedValue(new CodedApiError('HANDOVER_WRONG_CARRIER', 'other'))
    renderAt(<Handover />, '/handover', '/handover?handler=carrier:postnl')
    const scan = await screen.findByRole('textbox', { name: 'Scan a label' })

    await userEvent.type(scan, 'DPD123{Enter}')
    const alert = await screen.findByRole('dialog')
    expect(within(alert).getByText(/another carrier/)).toBeInTheDocument()
    expect(playErrorSound).toHaveBeenCalledTimes(1)
    expect(scan).toBeDisabled()
    expect(within(screen.getByRole('region', { name: 'This handover' })).queryByTestId('handover-package')).not.toBeInTheDocument()

    await userEvent.click(within(alert).getByRole('button', { name: 'OK' }))
    await waitFor(() => expect(scan).toHaveFocus())
    expect(scan).toHaveValue('DPD123')
  })

  it('adds from the ready list, once', async () => {
    renderAt(<Handover />, '/handover', '/handover?handler=carrier:postnl')
    await userEvent.click(await screen.findByRole('button', { name: 'Add order 1002' }))
    const basket = screen.getByRole('region', { name: 'This handover' })
    expect(within(basket).getByText('#1002')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add order 1002' })).toBeDisabled()
  })

  it('searches the ready list through the URL', async () => {
    const { router } = renderAt(<Handover />, '/handover', '/handover?handler=carrier:postnl&page=2')
    const search = await screen.findByRole('searchbox', { name: 'Order, name, postcode or barcode' })
    await userEvent.type(search, 'Jane{Enter}')
    await waitFor(() => expect(router.state.location.search).toBe('?handler=carrier%3Apostnl&q=Jane'))
    await waitFor(() => expect(api.listReady).toHaveBeenLastCalledWith('tok', { handler: 'carrier:postnl', q: 'Jane', page: 1, perPage: 20 }))
  })

  it('says so when the handler in the URL is unknown', async () => {
    renderAt(<Handover />, '/handover', '/handover?handler=carrier:gls')
    expect(await screen.findByText("This courier or carrier isn't available.")).toBeInTheDocument()
  })
})
