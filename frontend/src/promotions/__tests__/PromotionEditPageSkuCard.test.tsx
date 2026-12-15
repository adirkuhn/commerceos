// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { PromotionEditPage } from '../PromotionEditPage'

vi.mock('../api', () => ({ getPromotion: vi.fn().mockResolvedValue({
  id: 'promo-1', name: 'Clearance', type: 'percentage', status: 'draft', starts_at: '2026-12-01T00:00:00Z', ends_at: null,
  lines: [{ id: 'pl-1', sku_id: 'sku-1', sku_code: 'FAR-500', discount_type: 'percentage', discount_value: 1000 }],
}) }))
vi.mock('../../pms/api', () => ({ resolveBarcode: vi.fn(), getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: (id: string) => id !== 'reports' }) }))
vi.mock('../../inventory/api', () => ({ listBatches: vi.fn().mockResolvedValue([]) }))

describe('PromotionEditPage', () => {
  it('shows a line’s SKU card without a link that would leave the unsaved form', async () => {
    renderAt(<PromotionEditPage token="tok" promotionId="promo-1" onCreate={vi.fn()} onUpdate={vi.fn()} onClose={vi.fn()} />, '/promotions')

    const name = (await screen.findAllByText('FAR-500'))[0]
    expect(screen.queryByRole('link', { name: 'FAR-500' })).toBeNull()
    await expectHoverCard(name, '/skus/sku-1')
  })
})
