// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'

const on = vi.hoisted(() => ({ warehouse: true }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: (id: string) => id !== 'warehouse' || on.warehouse }) }))
vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn() }))
vi.mock('../../inventory/api', () => ({ getSKUStockLevel: vi.fn() }))

import * as pms from '../../pms/api'
import * as inventory from '../../inventory/api'
import { EntityLink } from '../EntityLink'
import { forgetSummaries } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
  on.warehouse = true
  vi.mocked(pms.getSKUSummary).mockResolvedValue({
    id: 'sku-1', sku_code: 'FAR-500', product_id: 'p-1', product_name: 'Farofa', variant_id: 'v-1', variant_name: '500 g',
    unit_type: 'unit', price_minor_units: 450, currency_code: 'EUR',
  })
  vi.mocked(inventory.getSKUStockLevel).mockResolvedValue({ sku_id: 'sku-1', total: 7, syncable: 5 } as never)
})

describe('SKU card', () => {
  it('opens on a SKU link, links to the SKU’s short link and adds its stock while the warehouse is on', async () => {
    renderAt(<EntityLink type="sku" id="sku-1">FAR-500</EntityLink>, '/')

    expect(screen.getByRole('link', { name: 'FAR-500' })).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(screen.getByText('FAR-500'), '/skus/sku-1')
    expect(inventory.getSKUStockLevel).toHaveBeenCalledWith('', 'sku-1')
  })

  it('says it opens the product, since a SKU has no page of its own', async () => {
    renderAt(<EntityLink type="sku" id="sku-1">FAR-500</EntityLink>, '/')

    fireEvent.pointerOver(screen.getByText('FAR-500'), { pointerType: 'mouse' })
    expect(await screen.findByRole('link', { name: 'Open product' })).toHaveAttribute('href', '/skus/sku-1')
  })

  it('leaves stock out while the warehouse is off', async () => {
    on.warehouse = false
    renderAt(<EntityLink type="sku" id="sku-1">FAR-500</EntityLink>, '/')

    await expectHoverCard(screen.getByText('FAR-500'), '/skus/sku-1')
    expect(inventory.getSKUStockLevel).not.toHaveBeenCalled()
  })
})

describe('EntityLink without a record', () => {
  it('shows the text alone, with no link and no card', () => {
    renderAt(<EntityLink type="sku" id={null} className="x">Loose line</EntityLink>, '/')

    expect(screen.getByText('Loose line')).toBeInTheDocument()
    expect(screen.queryByRole('link')).toBeNull()
  })
})
