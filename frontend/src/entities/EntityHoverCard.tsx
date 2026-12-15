import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useSessionToken } from '../auth/useSessionToken'
import { useSessionRole } from '../auth/useSessionRole'
import { useModules } from '../modules/ModulesProvider'
import { useDateFormat } from '../format/DateFormatProvider'
import { formatMoney } from '../format/money'
import { ENTITY_MODULE, ENTITY_ROLE, OPENS_AS, STOCKED_TYPES, entityPath, type EntityType } from './entityTypes'
import { hasPreview, loadPreview, loadSummary, type EntitySummary, type Fact } from './summaries'

// How long the pointer rests on a name before its card opens, how long it
// may be away before the card closes, and how long a finger holds for it.
export const OPEN_DELAY = 300
export const CLOSE_DELAY = 150
export const HOLD_DELAY = 500

const GAP = 6
const EDGE = 8

type Load = { state: 'loading' } | { state: 'ready'; summary: EntitySummary } | { state: 'failed' }
// A record's picture: loading, shown from an object URL, or none (there is
// none, or it failed: the card then goes without).
type Pic = { state: 'loading' } | { state: 'ready'; url: string } | { state: 'none' }

// EntityHoverCard shows a short card about a record (a customer, an order,
// a product...) while the pointer rests on its name or the name has
// keyboard focus, with a link to the record's own page. On touch screens
// a long press opens it, and a plain tap still follows the link.
// block lays the anchor out as a block, for a card on a whole row.
export function EntityHoverCard({ type, id, block, children }: { type: EntityType; id: string | null | undefined; block?: boolean; children: ReactNode }) {
  const { isOn } = useModules()
  const role = useSessionRole()
  const module = ENTITY_MODULE[type]
  const allowed = ENTITY_ROLE[type]
  if (!id || (module && !isOn(module)) || (allowed && !allowed(role))) return <>{children}</>
  return <HoverCard type={type} id={id} block={block}>{children}</HoverCard>
}

function HoverCard({ type, id, block, children }: { type: EntityType; id: string; block?: boolean; children: ReactNode }) {
  const token = useSessionToken()
  const { t } = useTranslation('entities')
  const { isOn } = useModules()
  const stock = STOCKED_TYPES.has(type) && isOn('warehouse')
  const cardId = useId()
  const anchor = useRef<HTMLSpanElement>(null)
  const card = useRef<HTMLDivElement>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>()
  const held = useRef(false)
  const [open, setOpen] = useState(false)
  const [load, setLoad] = useState<Load>({ state: 'loading' })
  const [place, setPlace] = useState<{ top: number; left: number } | null>(null)
  const withPreview = hasPreview(type)
  const [pic, setPic] = useState<Pic>({ state: 'loading' })

  const later = useCallback((fn: () => void, ms: number) => {
    clearTimeout(timer.current)
    timer.current = setTimeout(fn, ms)
  }, [])
  const show = useCallback(() => later(() => setOpen(true), OPEN_DELAY), [later])
  const hide = useCallback(() => later(() => setOpen(false), CLOSE_DELAY), [later])
  const stay = useCallback(() => clearTimeout(timer.current), [])
  useEffect(() => () => clearTimeout(timer.current), [])

  useEffect(() => {
    if (!open) return
    let live = true
    loadSummary(token ?? '', type, id, { stock }).then(
      summary => { if (live) setLoad({ state: 'ready', summary }) },
      () => { if (live) setLoad({ state: 'failed' }) },
    )
    return () => { live = false }
  }, [open, token, type, id, stock])

  // The picture loads next to the facts, never holding them up; its
  // object URL is freed when the card closes.
  useEffect(() => {
    if (!open || !withPreview) return
    let live = true
    let made: string | null = null
    setPic({ state: 'loading' })
    loadPreview(token ?? '', type, id).then(
      blob => {
        if (!live) return
        if (!blob) { setPic({ state: 'none' }); return }
        made = URL.createObjectURL(blob)
        setPic({ state: 'ready', url: made })
      },
      () => { if (live) setPic({ state: 'none' }) },
    )
    return () => {
      live = false
      if (made) URL.revokeObjectURL(made)
    }
  }, [open, withPreview, token, type, id])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') { stay(); setOpen(false) } }
    const onScroll = () => setOpen(false)
    document.addEventListener('keydown', onKey)
    window.addEventListener('scroll', onScroll, true)
    return () => { document.removeEventListener('keydown', onKey); window.removeEventListener('scroll', onScroll, true) }
  }, [open, stay])

  // Below the name, or above it when there is no room; never off screen.
  useLayoutEffect(() => {
    if (!open || !anchor.current || !card.current) { setPlace(null); return }
    const a = anchor.current.getBoundingClientRect()
    const w = card.current.offsetWidth, h = card.current.offsetHeight
    const below = a.bottom + GAP
    const top = below + h > window.innerHeight - EDGE && a.top - GAP - h >= EDGE ? a.top - GAP - h : below
    const left = Math.max(EDGE, Math.min(a.left, window.innerWidth - w - EDGE))
    setPlace({ top, left })
  }, [open, load, pic.state])

  return (
    <span ref={anchor} className={block ? 'block' : 'inline'}
      aria-describedby={open ? cardId : undefined}
      onPointerEnter={e => { if (e.pointerType !== 'touch') show() }}
      onPointerLeave={e => { if (e.pointerType !== 'touch') hide() }}
      onPointerDown={e => {
        if (e.pointerType !== 'touch') return
        held.current = false
        later(() => { held.current = true; setOpen(true) }, HOLD_DELAY)
      }}
      onPointerUp={e => { if (e.pointerType === 'touch' && !held.current) stay() }}
      onClickCapture={e => { if (held.current) { e.preventDefault(); e.stopPropagation(); held.current = false } }}
      onContextMenu={e => { if (held.current) e.preventDefault() }}
      onFocus={show} onBlur={hide}>
      {children}
      {open && createPortal(
        <div ref={card} id={cardId} role="dialog" aria-modal="false" aria-label={cardLabel(t(`types.${type}`), load)}
          onPointerEnter={stay} onPointerLeave={hide} onClick={e => e.stopPropagation()}
          style={{ position: 'fixed', top: place?.top ?? -9999, left: place?.left ?? -9999 }}
          className="z-50 w-72 max-w-[calc(100vw-16px)] rounded-xl border border-line bg-surface p-3 text-left shadow-popover">
          <CardBody type={type} id={id} load={load} pic={withPreview ? pic : undefined} />
        </div>,
        document.body,
      )}
    </span>
  )
}

// The card's accessible name: the record's title once known, else its
// type's name.
function cardLabel(typeName: string, load: Load): string {
  return load.state === 'ready' && load.summary.title ? load.summary.title : typeName
}

function CardBody({ type, id, load, pic }: { type: EntityType; id: string; load: Load; pic?: Pic }) {
  const { t } = useTranslation('entities')
  const { formatDate } = useDateFormat()
  const typeName = t(`types.${type}`)
  const value = (f: Fact) => {
    switch (f.kind) {
      case 'money': return formatMoney(f.minor, f.currency)
      case 'date': return formatDate(f.value)
      case 'term': return t(`terms.${f.value}`, { defaultValue: f.value })
      case 'period': return `${formatDate(f.from)} – ${formatDate(f.to)}`
      case 'every': return t('every', { count: f.count, unit: t(`units.${f.unit}`, { count: f.count }) })
      case 'text': return f.value
    }
  }

  return (
    <div className="space-y-2">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-2xs font-medium uppercase tracking-wide text-ink-4">{typeName}</p>
          {load.state === 'ready' && (
            <p className="truncate text-sm font-semibold text-ink">{load.summary.title || typeName}</p>
          )}
        </div>
        {load.state === 'ready' && load.summary.status && (
          <span className="shrink-0 rounded-md bg-hover px-1.5 py-0.5 text-2xs font-medium text-ink-3">
            {t(`status.${load.summary.status}`, { defaultValue: load.summary.status })}
          </span>
        )}
      </div>
      {pic && pic.state !== 'none' && (
        // A fixed size, so the card does not jump when the picture comes;
        // the top of the page shows, where the sender's name usually is.
        <div data-testid="entity-preview" aria-busy={pic.state === 'loading'}
          className="h-40 overflow-hidden rounded-lg border border-line bg-raised">
          {pic.state === 'ready' && <img src={pic.url} alt={t('preview')} className="h-full w-full object-cover object-top" />}
        </div>
      )}
      {load.state === 'loading' && <p className="text-xs text-ink-4">{t('loading')}</p>}
      {load.state === 'failed' && <p className="text-xs text-danger">{t('failed')}</p>}
      {load.state === 'ready' && load.summary.facts.length > 0 && (
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
          {load.summary.facts.map(f => (
            <div key={f.label} className="contents">
              <dt className="text-ink-4">{t(`facts.${f.label}`)}</dt>
              <dd className="min-w-0 truncate text-ink-2">{value(f)}</dd>
            </div>
          ))}
        </dl>
      )}
      <Link to={entityPath(type, id)} className="inline-block text-xs font-medium text-accent hover:underline">
        {t('open', { type: t(`types.${OPENS_AS[type] ?? type}`).toLowerCase() })}
      </Link>
    </div>
  )
}
