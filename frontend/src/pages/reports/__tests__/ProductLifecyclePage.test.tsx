// @vitest-environment jsdom
import { screen, within } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import ProductLifecyclePage from '../ProductLifecyclePage'
import { renderAt } from '../../../test/renderAt'
import { expectHoverCard } from '../../../test/hoverCard'
import type { ProductLifecycleReport } from '../../../reports/types'

vi.mock('../../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))

vi.mock('../../../reports/api', () => ({
  getProductLifecycleReport: vi.fn(),
}))

import * as reportsApi from '../../../reports/api'

function productLifecycle(overrides: Partial<ProductLifecycleReport> = {}): ProductLifecycleReport {
  return {
    currency_code: 'EUR',
    rows: [{
      sku_id: 'sku-1', sku_code: 'ACAI-1L', product_name: 'Acai 1L', stage: 'growing',
      current_quantity_sold: 50, previous_quantity_sold: 20,
      current_revenue_minor_units: 25000, previous_revenue_minor_units: 10000,
    }],
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(reportsApi.getProductLifecycleReport).mockResolvedValue(productLifecycle())
})

describe('ProductLifecyclePage', () => {
  it('links each product to its SKU with the SKU’s card', async () => {
    renderAt(<ProductLifecyclePage />, '/reports')

    const link = await screen.findByRole('link', { name: 'Acai 1L' })
    expect(link).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(link, '/skus/sku-1')
  })

  it('places each SKU in its lifecycle stage', async () => {
    renderAt(<ProductLifecyclePage />, '/reports')

    const growing = await screen.findByTestId('lifecycle-growing')
    expect(within(growing).getByText('Acai 1L')).toBeInTheDocument()
    expect(within(screen.getByTestId('lifecycle-dormant')).getByText('None')).toBeInTheDocument()
  })

  it('shows an empty state when there are no sales in either period', async () => {
    vi.mocked(reportsApi.getProductLifecycleReport).mockResolvedValue(productLifecycle({ rows: [] }))

    renderAt(<ProductLifecyclePage />, '/reports')

    expect(await screen.findByText('No sales in this or the previous period')).toBeInTheDocument()
  })
})
