// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import type { ReactElement } from 'react'
import { MemoryRouter } from 'react-router-dom'
import userEvent from '@testing-library/user-event'
import { SupplierRecommendationCard } from '../SupplierRecommendationCard'
import { expectHoverCard } from '../../test/hoverCard'
import type { RecommendationLine, SupplierRecommendation } from '../types'

vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))

const renderCard = (ui: ReactElement) => render(<MemoryRouter>{ui}</MemoryRouter>)

function line(overrides: Partial<RecommendationLine> = {}): RecommendationLine {
  return {
    sku_id: 'sku-1', sku_code: 'PAN-1', product_name: 'Kerststol', variant_name: 'Default', is_weight_pool: false,
    on_hand: 12, on_order: { sent: 50, draft: 8 },
    forecast: { units: 968, method: 'seasonal', growth_factor: 1.18, days: 51, recent_units: 118, last_year_units: 820 },
    daily_demand: 18.98, safety_stock: 133, needed_units: 1031, purchase_quantity: 172, units_per_purchased_item: 6,
    order_units: 1032, unit_cost_minor_units: 450, estimated_cost_minor_units: 77400, currency_code: 'EUR',
    stockout_date: '2026-10-30', order_by_date: '2026-10-09',
    ...overrides,
  }
}

function group(overrides: Partial<SupplierRecommendation> = {}): SupplierRecommendation {
  return {
    supplier_id: 'sup-1', supplier_name: 'Bauducco NL', lead_time_days: 21, lead_time_assumed: false,
    lines: [line()], estimated_cost_minor_units: 77400, currency_code: 'EUR', earliest_order_by_date: '2026-10-09',
    ...overrides,
  }
}

const AS_OF = '2026-10-06'

describe('SupplierRecommendationCard', () => {
  it('links each line’s product to its SKU with the SKU’s card', async () => {
    renderCard(<SupplierRecommendationCard group={group()} asOf={AS_OF} />)

    const row = screen.getByTestId('recommendation-row')
    expect(within(row).getByRole('link', { name: 'Kerststol' })).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(within(row).getByText('Kerststol'), '/skus/sku-1')
  })

  it('shows the supplier, lead time, order-by date and estimated total', () => {
    renderCard(<SupplierRecommendationCard group={group()} asOf={AS_OF} />)

    expect(screen.getByRole('heading', { name: 'Bauducco NL' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Bauducco NL' })).toHaveAttribute('href', '/suppliers/sup-1')
    expect(screen.getByText('Lead time 21 days')).toBeInTheDocument()
    expect(screen.getByText('Order by 09/10/2026')).toBeInTheDocument()
    expect(screen.getByText(/Est\. €774\.00/)).toBeInTheDocument()
  })

  it('explains a seasonal forecast and what to order', () => {
    renderCard(<SupplierRecommendationCard group={group()} asOf={AS_OF} />)

    const row = screen.getByTestId('recommendation-row')
    expect(within(row).getByText('Kerststol')).toBeInTheDocument()
    expect(within(row).getByText('PAN-1')).toBeInTheDocument()
    expect(within(row).getByText('968')).toBeInTheDocument()
    expect(within(row).getByText('Last year 820 × 1.18')).toBeInTheDocument()
    expect(within(row).getByText('next 51 days')).toBeInTheDocument()
    expect(within(row).getByText('172 × 6')).toBeInTheDocument()
    expect(within(row).getByText('58')).toBeInTheDocument()
    expect(within(row).getByText('8 in draft')).toBeInTheDocument()
    expect(within(row).getByText('This week')).toBeInTheDocument()
  })

  it('shows a weight pool in kg and a recent-velocity forecast', () => {
    renderCard(<SupplierRecommendationCard group={group({
      lines: [line({
        is_weight_pool: true, on_hand: 2000, on_order: { sent: 0, draft: 0 }, purchase_quantity: 42, units_per_purchased_item: 1000,
        forecast: { units: 44000, method: 'recent_velocity', growth_factor: 1, days: 44, recent_units: 56000, last_year_units: 0 },
        order_by_date: '2026-10-01',
      })],
    })} asOf={AS_OF} />)

    const row = screen.getByTestId('recommendation-row')
    expect(within(row).getByText('2 kg')).toBeInTheDocument()
    expect(within(row).getByText('44 kg')).toBeInTheDocument()
    expect(within(row).getByText('Recent sales: 56 kg in 56 days')).toBeInTheDocument()
    expect(within(row).getByText('42 kg')).toBeInTheDocument()
    expect(within(row).getByText('Late')).toBeInTheDocument()
  })

  it('flags SKUs without a supplier and an assumed lead time', () => {
    renderCard(<SupplierRecommendationCard group={group({
      supplier_id: null, supplier_name: '', lead_time_days: 14, lead_time_assumed: true, estimated_cost_minor_units: null,
      lines: [line({ unit_cost_minor_units: null, estimated_cost_minor_units: null })],
    })} asOf={AS_OF} />)

    expect(screen.getByRole('heading', { name: 'No supplier yet' })).toBeInTheDocument()
    expect(screen.getByText(/Never bought on a purchase order/)).toBeInTheDocument()
    expect(screen.getByText('assumed')).toBeInTheDocument()
    expect(screen.queryByText(/^Est\. €/)).not.toBeInTheDocument()
  })

  it('shows a season line\'s pre-season demand and seasonal lift', () => {
    renderCard(<SupplierRecommendationCard group={group({
      lines: [line({ pre_season: { units: 48, method: 'seasonal', growth_factor: 1.18, days: 38 }, seasonal_lift: 18.64 })],
    })} asOf={AS_OF} />)

    const row = screen.getByTestId('recommendation-row')
    expect(within(row).getByText('+48 until the season')).toBeInTheDocument()
    expect(within(row).getByText('18.6× usual sales')).toBeInTheDocument()
  })

  it('is read-only without an order action', () => {
    renderCard(<SupplierRecommendationCard group={group()} asOf={AS_OF} />)
    expect(screen.queryByRole('button', { name: 'Create draft PO' })).not.toBeInTheDocument()
  })
})

describe('SupplierRecommendationCard ordering', () => {
  const suppliers = [{ id: 'sup-2', name: 'Casa Brasil' }]
  const twoLines = group({
    lines: [line(), line({ sku_id: 'sku-2', sku_code: 'COL-1', product_name: 'Colomba', purchase_quantity: 10, units_per_purchased_item: 1, unit_cost_minor_units: 300 })],
  })

  it('creates a draft PO with the edited quantities, skipping zeros', async () => {
    const onCreateOrder = vi.fn().mockResolvedValue(undefined)
    renderCard(<SupplierRecommendationCard group={twoLines} asOf={AS_OF} suppliers={suppliers} onCreateOrder={onCreateOrder} />)

    const pan = screen.getByLabelText('Quantity for Kerststol')
    expect(pan).toHaveValue(172)
    expect(screen.getByText('× 6')).toBeInTheDocument()
    await userEvent.clear(pan)
    await userEvent.type(pan, '150')
    await userEvent.clear(screen.getByLabelText('Quantity for Colomba'))
    await userEvent.type(screen.getByLabelText('Quantity for Colomba'), '0')
    expect(screen.getByText('€675.00')).toBeInTheDocument() // 150 x 4.50
    await userEvent.click(screen.getByRole('button', { name: 'Create draft PO' }))

    expect(onCreateOrder).toHaveBeenCalledWith('sup-1', [{ sku_id: 'sku-1', quantity: 150 }])
  })

  it('needs a supplier picked for products never bought on a PO', async () => {
    const onCreateOrder = vi.fn().mockResolvedValue(undefined)
    renderCard(<SupplierRecommendationCard group={group({ supplier_id: null, supplier_name: '' })} asOf={AS_OF} suppliers={suppliers} onCreateOrder={onCreateOrder} />)

    const create = screen.getByRole('button', { name: 'Create draft PO' })
    expect(create).toBeDisabled()
    await userEvent.selectOptions(screen.getByLabelText('Order from'), 'sup-2')
    await userEvent.click(create)

    expect(onCreateOrder).toHaveBeenCalledWith('sup-2', [{ sku_id: 'sku-1', quantity: 172 }])
  })

  it('shows why creating failed', async () => {
    const onCreateOrder = vi.fn().mockRejectedValue(new Error('insufficient role'))
    renderCard(<SupplierRecommendationCard group={group()} asOf={AS_OF} suppliers={suppliers} onCreateOrder={onCreateOrder} />)

    await userEvent.click(screen.getByRole('button', { name: 'Create draft PO' }))

    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('insufficient role'))
    expect(screen.getByRole('button', { name: 'Create draft PO' })).toBeEnabled()
  })

  it('can\'t create an order with nothing in it', async () => {
    renderCard(<SupplierRecommendationCard group={group()} asOf={AS_OF} suppliers={suppliers} onCreateOrder={vi.fn()} />)

    await userEvent.clear(screen.getByLabelText('Quantity for Kerststol'))

    expect(screen.getByRole('button', { name: 'Create draft PO' })).toBeDisabled()
  })
})
