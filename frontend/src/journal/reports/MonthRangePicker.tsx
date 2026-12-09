import { useEffect, useId, useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'
import clsx from 'clsx'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatMonthShort } from '../../format/date'
import { monthNumber, monthOf, yearOfMonth, type MonthRange } from './reportFilter'
import { useRangeName } from './periodNames'

type Cell = MonthRange & { key: string; text: string; label: string }
type End = 'start' | 'end'

// A month needs this many pixels to show its short name clear of its
// neighbours and of a handle on its edge; with less room for two years
// the picker shows one.
const MONTH_ROOM = 40

// useYearsShown is how many years fit: two where the panel is wide enough
// (or not measured, as in tests without layout), else one.
function useYearsShown(ref: RefObject<HTMLElement | null>): 1 | 2 {
  const [width, setWidth] = useState<number | null>(null)
  useEffect(() => {
    const el = ref.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(entries => setWidth(entries[0]?.contentRect.width ?? null))
    observer.observe(el)
    return () => observer.disconnect()
  }, [ref])
  return width !== null && width < 24 * MONTH_ROOM ? 1 : 2
}

const clamp = (n: number, min: number, max: number) => Math.min(Math.max(n, min), max)

// MonthRangePicker picks a period over two years by month, quarter or
// year. A first choice picks that span, a second one widens it to a range
// from the one to the other. The period shows as a band with a handle at
// each end, dragged with a pointer or moved a month at a time with the
// arrow keys.
export function MonthRangePicker({ value, onChange, thisYear }: {
  value: MonthRange
  onChange: (r: MonthRange) => void
  // thisYear is the latest year the picker steps to.
  thisYear: number
}) {
  const { t } = useTranslation('journal')
  const names = useRangeName()
  const hint = useId()
  const box = useRef<HTMLFieldSetElement>(null)
  const yearsShown = useYearsShown(box)
  const SHOWN = yearsShown * 12
  // The first year shown: the period's last year is the last one shown.
  const firstFor = (years: number) => Math.min(yearOfMonth(value.to), thisYear) - (years - 1)
  const [first, setFirst] = useState(() => firstFor(yearsShown))
  useEffect(() => { setFirst(firstFor(yearsShown)) }, [yearsShown]) // eslint-disable-line react-hooks/exhaustive-deps
  const [anchor, setAnchor] = useState<MonthRange | null>(null)
  const track = useRef<HTMLDivElement>(null)
  const dragging = useRef<End | null>(null)
  const start = monthOf(first, 1)

  const months: Cell[] = Array.from({ length: SHOWN }, (_, i) => ({
    key: `m${i}`, from: start + i, to: start + i, text: formatMonthShort(monthNumber(start + i)), label: names.range({ from: start + i, to: start + i }),
  }))
  const quarters: Cell[] = Array.from({ length: SHOWN / 3 }, (_, i) => ({
    key: `q${i}`, from: start + 3 * i, to: start + 3 * i + 2,
    text: t('reports.filter.quarterCell', { n: (i % 4) + 1 }),
    label: t('reports.filter.quarterColumn', { n: (i % 4) + 1, year: first + Math.floor(i / 4) }),
  }))
  const years: Cell[] = Array.from({ length: yearsShown }, (_, i) => i).map(i => ({ key: `y${i}`, from: start + 12 * i, to: start + 12 * i + 11, text: String(first + i), label: String(first + i) }))

  const choose = (cell: Cell) => {
    if (anchor) {
      onChange({ from: Math.min(anchor.from, cell.from), to: Math.max(anchor.to, cell.to) })
      setAnchor(null)
    } else {
      onChange({ from: cell.from, to: cell.to })
      setAnchor({ from: cell.from, to: cell.to })
    }
  }
  const chosen = (cell: Cell) => cell.from >= value.from && cell.to <= value.to

  // Where the period lies among the months shown, counted from the first.
  const from = value.from - start
  const to = value.to - start
  const bandFrom = Math.max(from, 0)
  const bandTo = Math.min(to, SHOWN - 1)

  // move puts one end of the period on a month shown, the start before the end.
  const move = (end: End, index: number) => {
    setAnchor(null)
    if (end === 'start') onChange({ from: start + clamp(index, 0, Math.min(to, SHOWN - 1)), to: value.to })
    else onChange({ from: value.from, to: start + clamp(index, Math.max(from, 0), SHOWN - 1) })
  }
  const onKeyDown = (end: End, e: KeyboardEvent) => {
    const at = end === 'start' ? from : to
    const steps: Record<string, number> = { ArrowLeft: at - 1, ArrowDown: at - 1, ArrowRight: at + 1, ArrowUp: at + 1, Home: 0, End: SHOWN - 1 }
    const next = steps[e.key]
    if (next !== undefined) {
      e.preventDefault()
      move(end, next)
    }
  }
  // A handle sits on the edge between two months: the start before its month, the end after it.
  const onPointerDown = (end: End, e: PointerEvent<HTMLElement>) => {
    e.preventDefault()
    e.currentTarget.setPointerCapture?.(e.pointerId)
    e.currentTarget.focus()
    dragging.current = end
  }
  const onPointerMove = (end: End, e: PointerEvent) => {
    const rect = track.current?.getBoundingClientRect()
    if (dragging.current !== end || !rect || rect.width === 0) return
    const edge = Math.round(((e.clientX - rect.left) / rect.width) * SHOWN)
    move(end, end === 'start' ? edge : edge - 1)
  }
  const stop = () => { dragging.current = null }

  const handle = (end: End, at: number, min: number, max: number) => (
    <span
      role="slider"
      tabIndex={0}
      className="absolute top-0 bottom-0 z-10 -ml-[3px] w-1.5 cursor-ew-resize rounded-full bg-accent-solid focus:outline-none focus:ring-2 focus:ring-focus"
      style={{ left: `${((end === 'start' ? at : at + 1) / SHOWN) * 100}%` }}
      aria-label={t(end === 'start' ? 'reports.filter.picker.start' : 'reports.filter.picker.end')}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={at}
      aria-valuetext={names.range({ from: start + at, to: start + at })}
      onKeyDown={e => onKeyDown(end, e)}
      onPointerDown={e => onPointerDown(end, e)}
      onPointerMove={e => onPointerMove(end, e)}
      onPointerUp={stop}
      onPointerCancel={stop}
    />
  )

  const cellButton = (cell: Cell) => (
    <button
      key={cell.key}
      type="button"
      className={clsx('relative z-[1] min-w-0 flex-1 px-0.5 py-1.5 text-2xs whitespace-nowrap rounded-md hover:bg-hover', chosen(cell) ? 'font-semibold text-accent' : 'text-ink-3')}
      aria-label={cell.label}
      aria-pressed={chosen(cell)}
      onClick={() => choose(cell)}
    >
      {cell.text}
    </button>
  )

  return (
    <fieldset ref={box} className="min-w-0" aria-describedby={hint}>
      <legend className="sr-only">{t('reports.filter.picker.period')}</legend>
      <p id={hint} className="sr-only">{t('reports.filter.picker.help')}</p>
      <div className="overflow-x-auto">
        <div className="relative min-w-[18rem]" ref={track}>
          <div className="flex" role="group" aria-label={t('reports.filter.picker.months')}>{months.map(cellButton)}</div>
          <div className="flex border-t border-line/60" role="group" aria-label={t('reports.filter.picker.quarters')}>{quarters.map(cellButton)}</div>
          <div className="flex border-t border-line/60" role="group" aria-label={t('reports.filter.picker.years')}>
            {years.map((cell, i) => (
              <div key={cell.key} className="flex flex-1 items-center">
                {i === 0 && (
                  <button type="button" className="z-[1] p-1 text-ink-4 hover:text-ink" aria-label={t('reports.filter.picker.earlier')}
                    title={t('reports.filter.picker.earlier')} onClick={() => setFirst(first - 1)}>
                    <ChevronLeft size={13} />
                  </button>
                )}
                {cellButton(cell)}
                {i === yearsShown - 1 && (
                  <button type="button" className="z-[1] p-1 text-ink-4 hover:text-ink disabled:opacity-40" aria-label={t('reports.filter.picker.later')}
                    title={t('reports.filter.picker.later')} disabled={first + yearsShown - 1 >= thisYear} onClick={() => setFirst(first + 1)}>
                    <ChevronRight size={13} />
                  </button>
                )}
              </div>
            ))}
          </div>
          {bandFrom <= bandTo && (
            <span className="pointer-events-none absolute top-0 bottom-0 rounded-md bg-accent/10"
              aria-hidden="true" style={{ left: `${(bandFrom / SHOWN) * 100}%`, width: `${((bandTo - bandFrom + 1) / SHOWN) * 100}%` }} />
          )}
          {from >= 0 && from < SHOWN && handle('start', from, 0, Math.min(to, SHOWN - 1))}
          {to >= 0 && to < SHOWN && handle('end', to, Math.max(from, 0), SHOWN - 1)}
        </div>
      </div>
      <p className="sr-only" role="status">{names.range(value)}</p>
    </fieldset>
  )
}
