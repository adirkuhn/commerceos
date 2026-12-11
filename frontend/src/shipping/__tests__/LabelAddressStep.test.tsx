// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { shippingConnectionsOf } from '../../test/shippingConnections'
import type { Address } from '../../oms/types'
import { LabelAddressStep } from '../LabelAddressStep'
import { shippingProviderCapabilities } from '../shippingProviders'
import type { LabelConnection } from '../useLabelConnection'

const address = { first_name: 'Jane', last_name: 'Doe', address_1: 'Damrak 1', postcode: '1012 AB', city: 'Amsterdam', country: 'NL' } as Address

function renderStep(over: Partial<LabelConnection>) {
  const { connections } = shippingConnectionsOf([{ id: 'mp', provider: 'myparcel' }])
  const shipping = {
    connections, connection: connections[0], capabilities: shippingProviderCapabilities('myparcel'), ready: true, routing: 'mapped',
    offersOwnDelivery: true, viaOwnDelivery: false, insure: false, setInsure: vi.fn(), selectConnection: vi.fn(),
    ...over,
  } as unknown as LabelConnection
  const onPrintOwn = vi.fn()
  const onClose = vi.fn()
  renderAt(<LabelAddressStep token="" shipping={shipping} initialAddress={address} onNext={vi.fn()} onPrintOwn={onPrintOwn} onClose={onClose} />, '/')
  return { onPrintOwn, onClose }
}

describe('LabelAddressStep', () => {
  it('asks a carrier label for its address, carrier and package type', () => {
    renderStep({})
    expect(screen.getByLabelText('Carrier')).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Own delivery' })).toBeInTheDocument()
  })

  it('own delivery shows the order address and prints, with no carrier fields', async () => {
    const { onPrintOwn } = renderStep({ viaOwnDelivery: true, connection: null })

    expect(screen.getByText('Damrak 1')).toBeInTheDocument()
    expect(screen.getByText(/Nothing is sent to MyParcel or another carrier/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Carrier')).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Package type')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Print label' }))
    expect(onPrintOwn).toHaveBeenCalledOnce()
  })
})
