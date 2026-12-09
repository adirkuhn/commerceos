import { addDays } from '../../format/calendarDay'

// The calendar month around day ("YYYY-MM-DD"): its first and last day.
export function monthOf(day: string): { from: string; to: string } {
  const [y, m] = day.split('-').map(Number)
  const from = `${y}-${String(m).padStart(2, '0')}-01`
  const next = m === 12 ? `${y + 1}-01-01` : `${y}-${String(m + 1).padStart(2, '0')}-01`
  return { from, to: addDays(next, -1) }
}
