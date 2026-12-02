// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { BolVariantRows } from '../BolVariantRows'
import type { ProductChannelListing } from '../../integrations/types'
import type { VariantWithSKUs } from '../types'

vi.mock('../../integrations/api', () => ({
  listProductChannelListings: vi.fn(),
  listBolVariantOverrides: vi.fn(),
  saveBolVariantOverride: vi.fn(),
}))

import * as integrationsApi from '../../integrations/api'

const variants = [
  { id: 'var-1', name: '250 g', skus: [{ id: 'sku-1', sku_code: 'CARNE-250', barcode: '1111111111116', price_minor_units: 1000 }] },
  { id: 'var-2', name: '500 g', skus: [{ id: 'sku-2', sku_code: 'CARNE-500', barcode: '', price_minor_units: 2000 }] },
] as unknown as VariantWithSKUs[]

const listing = (variantId: string, status: ProductChannelListing['sync_status']): ProductChannelListing => ({
  id: 'l-' + variantId, product_id: 'prod-1', connection_id: 'conn-1', provider: 'bol', external_id: 'offer-' + variantId,
  variant_id: variantId, sync_status: status, created_at: '', updated_at: '',
})

function renderRows(onSaveBarcode = vi.fn().mockResolvedValue(undefined)) {
  render(<BolVariantRows token="t" connectionId="conn-1" productId="prod-1" variants={variants} onSaveBarcode={onSaveBarcode} />)
  return onSaveBarcode
}

describe('BolVariantRows', () => {
  beforeEach(() => {
    vi.mocked(integrationsApi.listProductChannelListings).mockReset().mockResolvedValue([listing('var-1', 'synced')])
    vi.mocked(integrationsApi.listBolVariantOverrides).mockReset().mockResolvedValue([
      { variant_id: 'var-2', connection_id: 'conn-1', ean_override: '4006381333931' },
    ])
    vi.mocked(integrationsApi.saveBolVariantOverride).mockReset()
  })

  it('shows every variant with its own offer and status', async () => {
    renderRows()

    const first = await screen.findByTestId('bol-variant-var-1')
    await waitFor(() => expect(within(first).getByText('Offer offer-var-1')).toBeTruthy())
    expect(within(first).getByText('CARNE-250')).toBeTruthy()
    const second = screen.getByTestId('bol-variant-var-2')
    expect(within(second).getByText('Not on Bol yet')).toBeTruthy()
    await waitFor(() => expect(within(second).getByText('Own values')).toBeTruthy())
  })

  it("saves a variant's barcode", async () => {
    const save = renderRows()
    const second = await screen.findByTestId('bol-variant-var-2')

    await userEvent.type(within(second).getByLabelText('EAN (SKU barcode)'), '2222222222222')
    await userEvent.click(within(second).getByRole('button', { name: 'Save' }))

    expect(save).toHaveBeenCalledWith('sku-2', '2222222222222')
  })

  it("saves a variant's own Bol values; blank fields follow the product", async () => {
    vi.mocked(integrationsApi.saveBolVariantOverride).mockResolvedValue({ variant_id: 'var-2', connection_id: 'conn-1', ean_override: '4006381333931', custom_price_minor_units: 2499 })
    renderRows()
    const second = await screen.findByTestId('bol-variant-var-2')
    await waitFor(() => expect(within(second).getByText('Own values')).toBeTruthy())

    await userEvent.click(within(second).getByRole('button', { name: 'Own Bol values' }))
    expect((within(second).getByLabelText('EAN override') as HTMLInputElement).value).toBe('4006381333931')
    await userEvent.type(within(second).getByLabelText('Bol price'), '24,99')
    await userEvent.click(within(second).getAllByRole('button', { name: 'Save' }).slice(-1)[0])

    expect(integrationsApi.saveBolVariantOverride).toHaveBeenCalledWith('t', 'conn-1', 'prod-1', 'var-2', {
      eanOverride: '4006381333931', nameOverride: null, customPriceMinorUnits: 2499, referenceOverride: null,
    })
  })

  it('shows why saving failed', async () => {
    vi.mocked(integrationsApi.saveBolVariantOverride).mockRejectedValue(new Error('boom'))
    renderRows()
    const first = await screen.findByTestId('bol-variant-var-1')
    await userEvent.click(within(first).getByRole('button', { name: 'Own Bol values' }))
    await userEvent.click(within(first).getAllByRole('button', { name: 'Save' }).slice(-1)[0])
    expect(await within(first).findByRole('alert')).toBeTruthy()
  })
})
