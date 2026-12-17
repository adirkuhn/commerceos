// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { BolOfferLinksPanel } from '../BolOfferLinksPanel'
import type { BolOfferLink, ProductChannelListing } from '../../../integrations/types'

vi.mock('../../../integrations/api', () => ({
  pushProductToBol: vi.fn(),
  unlinkBolOffer: vi.fn(),
  createNewBolOffer: vi.fn(),
  moveBolOffer: vi.fn(),
  linkBolOffer: vi.fn(),
  searchBolOffers: vi.fn(),
  getBolListingOffer: vi.fn(),
}))
import * as integrationsApi from '../../../integrations/api'

beforeEach(() => { vi.clearAllMocks() })

// Made-up EANs.
const EAN_A = '2000000000015'
const EAN_B = '2000000000022'

function listing(fields: Partial<ProductChannelListing> = {}): ProductChannelListing {
  return {
    id: 'l-1', product_id: 'prod-1', connection_id: 'conn-1', provider: 'bol', external_id: 'offer-a',
    external_ean: EAN_A, sync_status: 'synced', created_at: '', updated_at: '', ...fields,
  }
}

function link(fields: Partial<BolOfferLink>): BolOfferLink {
  return { sku_code: 'W-1', ean: EAN_A, state: 'linked', offer_ean_products: [], ...fields }
}

function renderPanel(links: BolOfferLink[], showSkus = false, token: string | null = null, onChanged = vi.fn()) {
  return render(
    <MemoryRouter>
      <BolOfferLinksPanel token={token} connectionId="conn-1" productId="prod-1" links={links} loading={false} error={null}
        showSkus={showSkus} onChanged={onChanged} />
    </MemoryRouter>,
  )
}

describe('BolOfferLinksPanel', () => {
  it('shows the linked offer, the EAN on Bol and the last push', () => {
    renderPanel([link({
      listing: listing(),
      last_push: {
        id: 'log-1', listing_id: 'l-1', product_id: 'prod-1', connection_id: 'conn-1', provider: 'bol', external_id: 'offer-a',
        direction: 'push', status: 'success', error_message: '', fields: {}, changes: {}, synced_at: '2026-12-01T10:00:00Z',
      },
    })])
    const row = screen.getByTestId('bol-offer-product')
    expect(within(row).getByText('offer-a')).toBeInTheDocument()
    expect(within(row).getAllByText(EAN_A)).toHaveLength(2)
    expect(within(row).getByText('Sent')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('warns when the EAN changed and links the products carrying the offer EAN', () => {
    renderPanel([link({
      ean: EAN_B, state: 'ean_changed', listing: listing({ sync_status: 'error' }),
      offer_ean_products: [{ product_id: 'prod-2', product_name: 'Gadget' }],
    })])
    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent(`The EAN changed from ${EAN_A} to ${EAN_B}. Bol offers cannot change EAN.`)
    expect(within(alert).getByRole('link', { name: 'Gadget' })).toHaveAttribute('href', '/products/prod-2')
  })

  it('shows an offer held by another product as an error with a link to it', () => {
    renderPanel([link({
      state: 'linked_elsewhere',
      held_by: { product_id: 'prod-3', product_name: 'Other widget', listing_id: 'l-3', offer_id: 'offer-a' },
    })])
    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent(`The Bol offer for EAN ${EAN_A} is linked to`)
    expect(within(alert).getByRole('link', { name: 'Other widget' })).toHaveAttribute('href', '/products/prod-3')
  })

  it('names each variant SKU for a product with several variants', () => {
    renderPanel([link({ variant_id: 'v-1', sku_code: 'W-1', state: 'not_linked' }), link({ variant_id: 'v-2', sku_code: 'W-2', ean: EAN_B, state: 'not_linked' })], true)
    expect(screen.getByText('W-1')).toBeInTheDocument()
    expect(screen.getByText('W-2')).toBeInTheDocument()
    expect(screen.getAllByText(/No offer yet/)).toHaveLength(2)
  })

  it('renders nothing without links', () => {
    const { container } = renderPanel([])
    expect(container).toBeEmptyDOMElement()
  })

  it('creates a new offer for the new EAN, zeroing the old offer by default', async () => {
    vi.mocked(integrationsApi.createNewBolOffer).mockResolvedValue({})
    const onChanged = vi.fn()
    renderPanel([link({ ean: EAN_B, state: 'ean_changed', listing: listing({ sync_status: 'error' }) })], false, 'tok', onChanged)

    await userEvent.click(screen.getByRole('button', { name: `Create a new offer for ${EAN_B}` }))
    const dialog = screen.getByRole('alertdialog')
    expect(within(dialog).getByRole('radio', { name: /stock 0/ })).toBeChecked()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create new offer' }))

    await waitFor(() => expect(integrationsApi.createNewBolOffer).toHaveBeenCalledWith('tok', 'conn-1', 'l-1', 'zero_stock'))
    expect(await screen.findByRole('status')).toHaveTextContent('Done.')
    expect(onChanged).toHaveBeenCalled()
  })

  it('moves the offer to the product carrying its EAN after confirming', async () => {
    vi.mocked(integrationsApi.moveBolOffer).mockResolvedValue({})
    renderPanel([link({
      ean: EAN_B, state: 'ean_changed', listing: listing(), offer_ean_products: [{ product_id: 'prod-2', product_name: 'Gadget' }],
    })], false, 'tok')

    await userEvent.click(screen.getByRole('button', { name: 'Move the offer to Gadget' }))
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move offer' }))

    await waitFor(() => expect(integrationsApi.moveBolOffer).toHaveBeenCalledWith('tok', 'conn-1', 'l-1', 'prod-2'))
  })

  it('moves an offer held by another product here, and shows a push that failed afterwards', async () => {
    vi.mocked(integrationsApi.moveBolOffer).mockResolvedValue({ push_error: { code: 'BOL_MISSING_EAN', message: 'x' } })
    renderPanel([link({
      state: 'linked_elsewhere',
      held_by: { product_id: 'prod-3', product_name: 'Other widget', listing_id: 'l-3', offer_id: 'offer-a' },
    })], false, 'tok')

    await userEvent.click(screen.getByRole('button', { name: 'Move the offer here' }))
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Move offer' }))

    await waitFor(() => expect(integrationsApi.moveBolOffer).toHaveBeenCalledWith('tok', 'conn-1', 'l-3', 'prod-1'))
    expect(await screen.findByRole('status')).toHaveTextContent('the push to Bol afterwards failed: The product’s SKU has no barcode (EAN)')
  })

  it('unlinks with the choice made for the offer on Bol', async () => {
    vi.mocked(integrationsApi.unlinkBolOffer).mockResolvedValue(null)
    renderPanel([link({ listing: listing() })], false, 'tok')

    await userEvent.click(screen.getByRole('button', { name: 'Unlink offer' }))
    const dialog = screen.getByRole('alertdialog')
    expect(dialog).toHaveTextContent('The next push links this product again. To stop selling on Bol, turn the product off for the Bol channel.')
    await userEvent.click(within(dialog).getByRole('radio', { name: /deleted/ }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Unlink offer' }))

    await waitFor(() => expect(integrationsApi.unlinkBolOffer).toHaveBeenCalledWith('tok', 'conn-1', 'l-1', 'delete'))
  })

  it('searches Bol for an existing offer by EAN and links one of this EAN', async () => {
    vi.mocked(integrationsApi.searchBolOffers).mockResolvedValue([
      { offer: { offer_id: 'offer-a', ean: EAN_A, reference: '', stock_amount: 2, prices: [{ quantity: 1, unit_price: 9.99 }], on_hold: false } },
    ])
    vi.mocked(integrationsApi.linkBolOffer).mockResolvedValue({})
    renderPanel([link({ state: 'not_linked' })], false, 'tok')

    await userEvent.click(screen.getByRole('button', { name: 'Link an existing offer' }))
    expect(screen.getByLabelText('EAN or reference')).toHaveValue(EAN_A)
    await userEvent.click(screen.getByRole('button', { name: 'Search' }))
    expect(integrationsApi.searchBolOffers).toHaveBeenCalledWith('tok', 'conn-1', { ean: EAN_A })
    await userEvent.click(await screen.findByRole('button', { name: 'Link' }))

    await waitFor(() => expect(integrationsApi.linkBolOffer).toHaveBeenCalledWith('tok', 'conn-1', 'prod-1', 'offer-a', null))
  })

  it('shows the offer stock and price on Bol when asked', async () => {
    vi.mocked(integrationsApi.getBolListingOffer).mockResolvedValue({
      offer_id: 'offer-a', ean: EAN_A, reference: '', stock_amount: 5, prices: [{ quantity: 1, unit_price: 12.49 }], on_hold: false,
    })
    renderPanel([link({ listing: listing() })], false, 'tok')

    await userEvent.click(screen.getByRole('button', { name: 'Show stock and price on Bol' }))

    expect(await screen.findByText('Stock 5, price 12.49')).toBeInTheDocument()
  })

  it('pushes the product now', async () => {
    vi.mocked(integrationsApi.pushProductToBol).mockResolvedValue([])
    renderPanel([link({ listing: listing() })], false, 'tok')
    await userEvent.click(screen.getByRole('button', { name: 'Push now' }))
    await waitFor(() => expect(integrationsApi.pushProductToBol).toHaveBeenCalledWith('tok', 'conn-1', 'prod-1'))
  })
})
