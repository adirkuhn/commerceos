// @vitest-environment jsdom
import { render, screen, waitFor, fireEvent } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { MemoryRouter } from 'react-router-dom'

vi.mock('../../routeApi')
import * as api from '../../routeApi'
import { CourierRouteSection } from '../CourierRouteSection'
import type { DeliveryStop } from '../../types'
import type { Courier } from '../../courierTypes'
import type { DeliveryRoute } from '../../routeTypes'
import { CodedApiError } from '../../../api/codedApiError'

function stop(id: string, slot: string, postcode: string, country = 'NL'): DeliveryStop {
  return {
    sales_order_id: id, number: id.toUpperCase(), status: 'processing', slot_start: slot, slot_end: slot ? '12:00' : '', customer_note: '', has_cold_chain: false, lines: [],
    recipient: { name: `Name ${id}`, company: '', address_1: `Straat ${id}`, address_2: '', postcode, city: 'Stad', country, phone: '', email: '' },
  }
}

const anna = { id: 'c-1', name: 'Anna', phone: '+31 6 1234 5678' } as Courier
const stops = [stop('b', '', '1000AA'), stop('a', '09:00', '3500BB'), stop('c', '09:00', '1011AA', 'BE')]

const numbers = () => screen.getAllByText(/^#[A-C]$/).map(e => e.textContent)
const mapsHref = () => new URL(screen.getByRole('link', { name: /google maps/i }).getAttribute('href')!).searchParams

beforeEach(() => { vi.resetAllMocks() })

function renderSection(connected = true, courier: Courier | null = anna) {
  return render(<MemoryRouter><CourierRouteSection token="tok" date="2026-12-12" group={{ courier, stops }} start="Shop 1, 1000 AA Amsterdam, NL" connected={connected} /></MemoryRouter>)
}

describe('CourierRouteSection', () => {
  it('lists the stops in slot order then postcode, with a Google Maps link from the shop', () => {
    renderSection(false)

    expect(screen.getByText('Route · Anna')).toBeTruthy()
    expect(numbers()).toEqual(['#C', '#A', '#B'])
    expect(screen.getByRole('link', { name: '#A' })).toHaveAttribute('href', '/sales-orders/a')
    const q = mapsHref()
    expect(q.get('origin')).toBe('Shop 1, 1000 AA Amsterdam, NL')
    expect(q.get('destination')).toBe('Straat b, 1000AA Stad, NL')
    expect(q.get('waypoints')).toBe('Straat c, 1011AA Stad, BE|Straat a, 3500BB Stad, NL')
    expect(screen.getByText(/Connect OpenRouteService on the Integrations page/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: /plan best route/i })).toBeNull()
  })

  it('sends the links on WhatsApp to the courier', () => {
    renderSection(false)
    const href = screen.getByRole('link', { name: /whatsapp/i }).getAttribute('href')!
    expect(href.startsWith('https://wa.me/31612345678?text=')).toBe(true)
    expect(decodeURIComponent(href.split('text=')[1])).toContain('https://www.google.com/maps/dir/')
  })

  it('copies the links', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.assign(navigator, { clipboard: { writeText } })
    renderSection(false)

    fireEvent.click(screen.getByRole('button', { name: /copy links/i }))

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('Links copied.'))
    expect(writeText.mock.calls[0][0]).toContain('https://www.google.com/maps/dir/')
  })

  it('plans the route, showing each drive and the stops not placed', async () => {
    const route: DeliveryRoute = {
      date: '2026-12-12', courier_id: 'c-1', return_km: 4, total_km: 9.5,
      stops: [{ sales_order_id: 'b', order_number: 'B', leg_km: 2.5 }, { sales_order_id: 'a', order_number: 'A', leg_km: 3 }],
      not_placed: [{ sales_order_id: 'c', order_number: 'C' }],
    }
    vi.mocked(api.planDeliveryRoute).mockResolvedValue(route)
    renderSection()

    fireEvent.click(screen.getByRole('button', { name: /plan best route/i }))

    await waitFor(() => expect(numbers()).toEqual(['#B', '#A', '#C']))
    expect(api.planDeliveryRoute).toHaveBeenCalledWith('tok', '2026-12-12', 'c-1')
    expect(screen.getByText('2.5 km')).toBeTruthy()
    expect(screen.getByText(/9.5 km in total/)).toBeTruthy()
    expect(screen.getAllByText('Not placed on the map')).toHaveLength(1)
  })

  it('fills in the route km', async () => {
    const route: DeliveryRoute = { date: '2026-12-12', return_km: 1, total_km: 2, stops: [{ sales_order_id: 'a', order_number: 'A', leg_km: 1 }], not_placed: [] }
    vi.mocked(api.planDeliveryRoute).mockResolvedValue(route)
    vi.mocked(api.fillDeliveryRouteKm).mockResolvedValue({ route, filled: ['a'], kept: ['b'] })
    const onKmFilled = vi.fn()
    render(<MemoryRouter><CourierRouteSection token="tok" date="2026-12-12" group={{ courier: anna, stops }} start="Shop" connected onKmFilled={onKmFilled} /></MemoryRouter>)
    fireEvent.click(screen.getByRole('button', { name: /plan best route/i }))

    fireEvent.click(await screen.findByRole('button', { name: /use route km/i }))

    await waitFor(() => expect(screen.getByRole('status').textContent).toBe("1 got the route's km, 1 kept their own."))
    expect(api.fillDeliveryRouteKm).toHaveBeenCalledWith('tok', '2026-12-12', 'c-1')
    expect(onKmFilled).toHaveBeenCalled()
  })

  it('plans the unassigned stops without km', async () => {
    vi.mocked(api.planDeliveryRoute).mockResolvedValue({ date: '2026-12-12', return_km: 0, total_km: 0, stops: [], not_placed: [] })
    renderSection(true, null)
    expect(screen.getByText('Route · No courier')).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: /plan best route/i }))

    await waitFor(() => expect(api.planDeliveryRoute).toHaveBeenCalledWith('tok', '2026-12-12', null))
    expect(screen.queryByRole('button', { name: /use route km/i })).toBeNull()
  })

  it('shows why planning failed', async () => {
    vi.mocked(api.planDeliveryRoute).mockRejectedValue(new CodedApiError('DELIVERY_ROUTING_KEY_INVALID', 'x'))
    renderSection()
    fireEvent.click(screen.getByRole('button', { name: /plan best route/i }))
    await waitFor(() => expect(screen.getByRole('alert').textContent).toMatch(/refused the key/))
  })
})
