import { describe, expect, it } from 'vitest'
import { groupByAppointment } from '../queueView'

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
