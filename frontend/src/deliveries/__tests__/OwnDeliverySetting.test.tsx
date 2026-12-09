// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { OwnDeliverySetting } from '../OwnDeliverySetting'
import type { Category } from '../../pms/types'

vi.unmock('../useDeliverySettings')
vi.mock('../api', () => ({ getDeliverySettings: vi.fn(), updateDeliverySettings: vi.fn() }))
vi.mock('../../pms/api', () => ({ listCategories: vi.fn() }))
vi.mock('../../oms/api', () => ({ listUsedShippingMethods: vi.fn() }))

import * as deliveriesApi from '../api'
import * as pmsApi from '../../pms/api'
import * as omsApi from '../../oms/api'
import { CodedApiError } from '../../api/codedApiError'

const category = (id: string, name: string, parent_id: string | null = null) =>
  ({ id, name, parent_id, tenant_id: 't', slug: id, position: 0, created_at: '', updated_at: '' }) as Category

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(deliveriesApi.getDeliverySettings).mockResolvedValue({ own_delivery_methods: ['cb_frozen_delivery'], cold_chain_category_ids: ['frozen'] })
  vi.mocked(deliveriesApi.updateDeliverySettings).mockImplementation(async (_t, s) => s)
  vi.mocked(omsApi.listUsedShippingMethods).mockResolvedValue([
    { method: 'cb_frozen_delivery', title: 'Entrega de congelados', orders: 12, last_used_at: '2026-12-05T10:00:00Z' },
    { method: 'own_van', title: 'Own van', orders: 3, last_used_at: '2026-12-04T10:00:00Z' },
  ])
  vi.mocked(pmsApi.listCategories).mockResolvedValue([category('frozen', 'Frozen'), category('ice', 'Ice cream', 'frozen'), category('bread', 'Bread')])
})

describe('OwnDeliverySetting', () => {
  it('shows the saved methods and cold-chain categories', async () => {
    render(<OwnDeliverySetting token="tok" canEdit />)

    expect(await screen.findByText('Entrega de congelados')).toBeInTheDocument()
    expect(screen.getByText('cb_frozen_delivery')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Frozen' })).toBeChecked())
    expect(screen.getByRole('checkbox', { name: 'Ice cream' })).not.toBeChecked()
  })

  it('adds and removes a method and ticks a category, then saves both lists', async () => {
    render(<OwnDeliverySetting token="tok" canEdit />)
    await screen.findByText('Entrega de congelados')

    await userEvent.click(screen.getByRole('combobox', { name: 'Add a shipping method' }))
    await userEvent.click(screen.getByRole('option', { name: 'Own van · own_van' }))
    await userEvent.click(screen.getByRole('button', { name: 'Remove Entrega de congelados' }))
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Bread' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(deliveriesApi.updateDeliverySettings).toHaveBeenCalledWith('tok', {
      own_delivery_methods: ['own_van'], cold_chain_category_ids: ['frozen', 'bread'],
    }))
    expect(await screen.findByRole('status')).toHaveTextContent('Delivery settings saved.')
  })

  it('offers only the methods not chosen yet', async () => {
    render(<OwnDeliverySetting token="tok" canEdit />)
    await screen.findByText('Entrega de congelados')

    await userEvent.click(screen.getByRole('combobox', { name: 'Add a shipping method' }))

    expect(screen.queryByRole('option', { name: /cb_frozen_delivery/ })).not.toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Own van · own_van' })).toBeInTheDocument()
  })

  it('is not shown while the shop has the Deliveries module off', async () => {
    vi.mocked(deliveriesApi.getDeliverySettings).mockRejectedValue(new CodedApiError('MODULE_OFF', 'off'))
    const { container } = render(<OwnDeliverySetting token="tok" canEdit />)

    await waitFor(() => expect(deliveriesApi.getDeliverySettings).toHaveBeenCalled())
    await waitFor(() => expect(container).toBeEmptyDOMElement())
  })

  it('shows why saving failed', async () => {
    vi.mocked(deliveriesApi.updateDeliverySettings).mockRejectedValue(new Error('forbidden'))
    render(<OwnDeliverySetting token="tok" canEdit />)
    await screen.findByText('Entrega de congelados')

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('forbidden')
  })

  it('is read only for someone who may not change it', async () => {
    render(<OwnDeliverySetting token="tok" canEdit={false} />)
    const method = await screen.findByText('Entrega de congelados')

    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Add a shipping method' })).not.toBeInTheDocument()
    expect(within(method.closest('li') as HTMLElement).queryByRole('button')).not.toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Frozen' })).toBeDisabled())
  })
})
