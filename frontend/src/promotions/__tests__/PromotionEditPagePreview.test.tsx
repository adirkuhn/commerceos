// @vitest-environment jsdom
import { screen, fireEvent, waitFor } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { PromotionEditPage } from '../PromotionEditPage'
import { CodedApiError } from '../../api/codedApiError'
import { resolveBarcode } from '../../pms/api'

vi.mock('../api', () => ({ getPromotion: vi.fn().mockResolvedValue({
  id: 'promo-1', name: 'Acai week', type: 'fixed_amount', status: 'active', starts_at: '2026-12-01T00:00:00Z', ends_at: null,
  lines: [{
    id: 'pl-1', sku_id: 'sku-1', sku_code: 'ACAI-1', discount_type: 'fixed_amount', discount_value: 599,
    regular_price_minor_units: 1199, cost_price_minor_units: 450, currency_code: 'EUR',
  }],
}) }))
vi.mock('../../pms/api', () => ({ resolveBarcode: vi.fn(), getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => false }) }))
vi.mock('../../inventory/api', () => ({ listBatches: vi.fn().mockResolvedValue([]) }))

function renderPage(promotionId: string | null, onUpdate = vi.fn()) {
  return renderAt(<PromotionEditPage token="tok" promotionId={promotionId} onCreate={vi.fn()} onUpdate={onUpdate} onClose={vi.fn()} />, '/promotions')
}

describe('PromotionEditPage price preview', () => {
  it('previews a loaded line and follows the type', async () => {
    renderPage('promo-1')

    expect(await screen.findByTestId('line-price-preview')).toHaveTextContent('€11.99 → €6.00')
    expect(screen.getByText(/How much to take off the regular price/)).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Type'), { target: { value: 'fixed_price' } })
    expect(screen.getByTestId('line-price-preview')).toHaveTextContent('€11.99 → €5.99')
    expect(screen.getByText(/The new sale price/)).toBeInTheDocument()
  })

  it('previews a SKU added by code from its own price', async () => {
    vi.mocked(resolveBarcode).mockResolvedValue({
      sku: { id: 'sku-2', sku_code: 'PQ-1', price_minor_units: 650, cost_price_minor_units: 300, currency_code: 'EUR' },
      product_name: 'Pão de queijo',
    } as Awaited<ReturnType<typeof resolveBarcode>>)
    renderPage(null)

    fireEvent.change(screen.getByLabelText('Type'), { target: { value: 'fixed_price' } })
    fireEvent.change(screen.getByPlaceholderText('SKU code or barcode'), { target: { value: 'PQ-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add SKU' }))
    fireEvent.change(await screen.findByLabelText('Discount value'), { target: { value: '250' } })

    expect(screen.getByTestId('line-price-preview')).toHaveTextContent('€6.50 → €2.50')
    expect(screen.getByText(/Below the cost price/)).toBeInTheDocument()
  })

  it('shows the backend refusing an amount off of the whole price', async () => {
    const onUpdate = vi.fn().mockRejectedValue(new CodedApiError('PROMOTION_DISCOUNT_EXCEEDS_PRICE', 'the amount off is not less than the sku\'s regular price'))
    renderPage('promo-1', onUpdate)
    await screen.findByTestId('line-price-preview')

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(screen.getByText(/The amount off must be less than the SKU’s regular price/)).toBeInTheDocument())
  })
})
