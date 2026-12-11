import { describe, expect, it } from 'vitest'
import { appointmentDays, groupByAppointment, NOT_SCHEDULED, onAppointmentDay, queueViewSearch } from '../queueView'

const order = (id: string, date?: string, slot_start = '09:00', slot_end = '22:00') => ({
  id, sales_order: { local_delivery: date ? { date, slot_start, slot_end } : null },
})

describe('groupByAppointment', () => {
  it('groups by delivery day and slot in the order given, orders without one last', () => {
    const groups = groupByAppointment([
      order('a', '2026-12-12'), order('none-1'), order('b', '2026-12-12'),
      order('c', '2026-12-12', '14:00', '18:00'), order('d', '2026-12-13'), order('none-2'),
    ])

    expect(groups.map(g => [g.key, g.entries.map(e => e.id)])).toEqual([
      ['2026-12-12|09:00|22:00', ['a', 'b']],
      ['2026-12-12|14:00|18:00', ['c']],
      ['2026-12-13|09:00|22:00', ['d']],
      [null, ['none-1', 'none-2']],
    ])
    expect(groups[0].delivery?.date).toBe('2026-12-12')
  })

  it('is nothing for an empty queue', () => {
    expect(groupByAppointment([])).toEqual([])
  })
})

describe('appointmentDays', () => {
  it('counts the orders per delivery day, earliest first, not scheduled last', () => {
    expect(appointmentDays([order('a', '2026-12-13'), order('n'), order('b', '2026-12-12'), order('c', '2026-12-13', '14:00')])).toEqual([
      { day: '2026-12-12', count: 1 }, { day: '2026-12-13', count: 2 }, { day: NOT_SCHEDULED, count: 1 },
    ])
  })
})

describe('onAppointmentDay', () => {
  const queue = [order('a', '2026-12-12'), order('b', '2026-12-13'), order('n')]

  it('keeps the orders of one day', () => {
    expect(onAppointmentDay(queue, '2026-12-13').map(e => e.id)).toEqual(['b'])
    expect(onAppointmentDay(queue, NOT_SCHEDULED).map(e => e.id)).toEqual(['n'])
  })

  it('keeps everything without a day', () => {
    expect(onAppointmentDay(queue, null)).toHaveLength(3)
  })
})

describe('queueViewSearch', () => {
  it('keeps the tab and its day, nothing else', () => {
    expect(queueViewSearch('?queue=frozen&date=2026-12-12&order=so-1&view=so-2&pick=a')).toBe('?queue=frozen&date=2026-12-12')
    expect(queueViewSearch('?order=so-1')).toBe('')
  })

  it('adds the params given', () => {
    expect(queueViewSearch('?queue=frozen', { order: 'so-1' })).toBe('?queue=frozen&order=so-1')
    expect(queueViewSearch('', { order: 'so-1' })).toBe('?order=so-1')
  })
})
