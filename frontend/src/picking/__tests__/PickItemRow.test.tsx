// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { PickItemRow } from '../PickItemRow'
import type { SalesOrderLineItem } from '../../oms/types'

vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))

const line = {
  id: 'li-1', sku_id: 'sku-1', name: 'Caldo de Cana', sku_code: 'CAL-1', barcode: '', quantity: 2, price_minor_units: 458,
} as SalesOrderLineItem

describe('PickItemRow', () => {
  it('shows the SKU’s card on its name, without a link that would leave the picking screen', async () => {
    renderAt(<ul><PickItemRow lineItem={line} /></ul>, '/')

    expect(screen.queryByRole('link', { name: 'Caldo de Cana' })).toBeNull()
    await expectHoverCard(screen.getByText('Caldo de Cana'), '/skus/sku-1')
  })
})
