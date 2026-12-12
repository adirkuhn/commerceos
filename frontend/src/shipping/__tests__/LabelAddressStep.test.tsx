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

const setInsure = vi.fn()
// DPD (4) is insured by default, a mailbox package (2) can't be.
const insuranceFor = (carrier: number, packageType: number) => ({ possible: packageType !== 2, insured: packageType !== 2 && carrier === 4 })

function renderStep(over: Partial<LabelConnection>) {
  const { connections } = shippingConnectionsOf([{ id: 'mp', provider: 'myparcel' }])
  const shipping = {
    connections, connection: connections[0], capabilities: shippingProviderCapabilities('myparcel'), ready: true, routing: 'mapped',
    offersOwnDelivery: true, viaOwnDelivery: false, insuranceFor, setInsure, selectConnection: vi.fn(),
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

  it('own delivery asks to confirm the address, with no carrier fields, and prints it', async () => {
    const { onPrintOwn } = renderStep({ viaOwnDelivery: true, connection: null })

    expect(screen.getByText(/Nothing is sent to MyParcel or another carrier/)).toBeInTheDocument()
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Carrier')).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Package type')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Email')).not.toBeRequired()

    await userEvent.clear(screen.getByLabelText('Number'))
    await userEvent.type(screen.getByLabelText('Number'), '12')
    await userEvent.click(screen.getByRole('button', { name: 'Print label' }))
    expect(onPrintOwn).toHaveBeenCalledWith({
      recipient: expect.objectContaining({ person: 'Jane Doe', street: 'Damrak', number: '12', postal_code: '1012 AB', city: 'Amsterdam', cc: 'NL' }),
      packages: 1,
    })
  })

  it('own delivery prints one label per package', async () => {
    const { onPrintOwn } = renderStep({ viaOwnDelivery: true, connection: null })
    const packages = screen.getByLabelText('Packages')
    expect(packages).toHaveValue(1)

    await userEvent.clear(packages)
    await userEvent.type(packages, '3')
    await userEvent.click(screen.getByRole('button', { name: 'Print label' }))
    expect(onPrintOwn).toHaveBeenCalledWith(expect.objectContaining({ packages: 3 }))
  })

  it('a carrier label asks for no package count', () => {
    renderStep({})
    expect(screen.queryByLabelText('Packages')).not.toBeInTheDocument()
  })

  it('insurance follows the carrier picked and can be switched for this label', async () => {
    renderStep({})
    const insure = screen.getByRole('checkbox', { name: 'Insure this parcel' })
    expect(insure).not.toBeChecked()

    await userEvent.selectOptions(screen.getByLabelText('Carrier'), '4')
    expect(insure).toBeChecked()

    await userEvent.click(insure)
    expect(setInsure).toHaveBeenCalledWith(false)
  })

  it('a mailbox package says why it can not be insured', async () => {
    renderStep({})
    await userEvent.selectOptions(screen.getByLabelText('Package type'), '2')
    expect(screen.getByRole('checkbox', { name: 'Insure this parcel' })).toBeDisabled()
    expect(screen.getByText('A mailbox package can’t be insured.')).toBeInTheDocument()
  })
})
