// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { TopProductsPanel } from '../widgets'

vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))

describe('TopProductsPanel', () => {
  it('links each top product to its SKU with the SKU’s card; one with no SKU is plain text', async () => {
    renderAt(<TopProductsPanel currency="EUR" products={[
      { sku_id: 'sku-1', sku_code: 'FAR-500', product_name: 'Farofa', quantity_sold: 4, revenue_minor_units: 1800 },
      { sku_id: null, sku_code: '', product_name: 'Gift wrap', quantity_sold: 1, revenue_minor_units: 200 },
    ]} />, '/')

    expect(screen.getByRole('link', { name: 'Farofa' })).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(screen.getByText('Farofa'), '/skus/sku-1')
    expect(screen.queryByRole('link', { name: 'Gift wrap' })).toBeNull()
  })
})
