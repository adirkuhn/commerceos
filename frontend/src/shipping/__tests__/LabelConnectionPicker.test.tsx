// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { LabelConnectionPicker } from '../ShippingProviderPicker'
import type { LabelConnection } from '../useLabelConnection'
import { shippingConnectionsOf } from '../../test/shippingConnections'

function labelConnection(over: Partial<LabelConnection>): LabelConnection {
  const { connections } = shippingConnectionsOf([{ id: 'mp', provider: 'myparcel' }])
  return {
    connections, connection: connections[0], routing: 'off', shippingMethod: 'flat_rate',
    insure: false, insureChoice: null, setInsure: vi.fn(), selectConnection: vi.fn(),
    ...over,
  } as unknown as LabelConnection
}

describe('LabelConnectionPicker', () => {
  it('says the shipping method is not mapped and links to map it', () => {
    renderAt(<LabelConnectionPicker shipping={labelConnection({ routing: 'unmapped' })} />, '/')

    expect(screen.getByRole('status')).toHaveTextContent('Shipping method flat_rate has no carrier or provider mapped yet')
    expect(screen.getByRole('link', { name: 'Map it in Shipping' })).toHaveAttribute('href', '/shipping?map=flat_rate')
  })

  it('says nothing about mapping while the Shipping module is off or the method is mapped', () => {
    renderAt(<LabelConnectionPicker shipping={labelConnection({ routing: 'mapped' })} />, '/')
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('switches insurance for this label', async () => {
    const setInsure = vi.fn()
    renderAt(<LabelConnectionPicker shipping={labelConnection({ setInsure })} />, '/')

    await userEvent.click(screen.getByRole('checkbox', { name: 'Insure this parcel' }))
    expect(setInsure).toHaveBeenCalledWith(true)
  })
})
