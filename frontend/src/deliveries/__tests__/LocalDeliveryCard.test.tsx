// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, it, expect } from 'vitest'
import { LocalDeliveryCard } from '../LocalDeliveryCard'
import { OwnDeliveryBadge } from '../OwnDeliveryBadge'

const booked = { date: '2026-12-12', slot_start: '09:00', slot_end: '22:00', presence_confirmed_at: null }

describe('LocalDeliveryCard', () => {
  it('shows the booked day and time range, and that no carrier label is made', () => {
    render(<LocalDeliveryCard delivery={booked} />)

    expect(screen.getByText('Sat, Dec 12')).toBeInTheDocument()
    expect(screen.getByText('09:00–22:00')).toBeInTheDocument()
    expect(screen.getByText(/gets no carrier label/)).toBeInTheDocument()
  })

  it('warns while presence is not confirmed', () => {
    render(<LocalDeliveryCard delivery={booked} />)

    expect(screen.getByText(/Not confirmed yet/)).toBeInTheDocument()
  })

  it('shows when presence was confirmed', () => {
    render(<LocalDeliveryCard delivery={{ ...booked, presence_confirmed_at: '2026-12-08T14:05:00Z' }} />)

    expect(screen.getByText(/^Confirmed /)).toBeInTheDocument()
    expect(screen.queryByText(/Not confirmed yet/)).not.toBeInTheDocument()
  })

  it('says any time when no range was booked', () => {
    render(<LocalDeliveryCard delivery={{ ...booked, slot_start: '', slot_end: '' }} />)

    expect(screen.getByText('Any time that day')).toBeInTheDocument()
  })

  it('still explains the missing label for an own-delivery method without a booked day', () => {
    render(<LocalDeliveryCard delivery={null} />)

    expect(screen.getByText(/gets no carrier label/)).toBeInTheDocument()
    expect(screen.queryByText('Day')).not.toBeInTheDocument()
  })
})

describe('OwnDeliveryBadge', () => {
  it('names the day and range', () => {
    render(<OwnDeliveryBadge delivery={booked} />)

    expect(screen.getByText('Own delivery: Sat, Dec 12, 09:00–22:00')).toBeInTheDocument()
  })

  it('is plain without a booked day', () => {
    render(<OwnDeliveryBadge delivery={null} />)

    expect(screen.getByText('Own delivery')).toBeInTheDocument()
  })
})
