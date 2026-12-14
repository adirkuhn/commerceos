// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { ManualProducts } from '../../collections/ManualProducts'
import { QuoteLineRow } from '../../quotes/QuoteLineRow'
import type { PriceListRow } from '../../pricelist/types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../pms/api', () => ({ listProducts: vi.fn(), getProduct: vi.fn().mockRejectedValue(new Error('offline')) }))

const row: PriceListRow = {
  product_id: 'p-1', product_name: 'Farofa', variant_name: '', sku_id: 's-1', sku_code: 'FAR-1', unit_type: 'unit', currency_code: 'EUR',
  price_minor_units: 500, available_quantity: 10, tax_rate_basis_points: 900, target_markup_basis_points: 3000,
}

describe('catalog editors show the product card', () => {
  it('a collection’s hand-picked products show their cards (no link, the form is unsaved)', async () => {
    renderAt(<ManualProducts ids={['p-1']} names={{ 'p-1': 'Farofa' }} onChange={vi.fn()} />, '/')

    expect(screen.queryByRole('link', { name: 'Farofa' })).toBeNull()
    await expectHoverCard(screen.getByText('Farofa'), '/products/p-1')
  })

  it('a quote line shows its product’s card', async () => {
    renderAt(<QuoteLineRow token="tok" line={{ productId: 'p-1', skuId: 's-1', quantity: 1 }} row={row} discountedPrice={500} pricesIncludeTax
      onQuantity={vi.fn()} onUnitPrice={vi.fn()} onRemove={vi.fn()} onCostSaved={vi.fn()} />, '/')

    await expectHoverCard(screen.getByText('Farofa'), '/products/p-1')
  })
})
