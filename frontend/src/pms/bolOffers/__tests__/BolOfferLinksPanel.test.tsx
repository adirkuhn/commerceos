// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect } from 'vitest'
import { BolOfferLinksPanel } from '../BolOfferLinksPanel'
import type { BolOfferLink, ProductChannelListing } from '../../../integrations/types'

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

function renderPanel(links: BolOfferLink[], showSkus = false) {
  return render(
    <MemoryRouter>
      <BolOfferLinksPanel links={links} loading={false} error={null} showSkus={showSkus} />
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
})
