import type { ReactNode, Ref } from 'react'
import clsx from 'clsx'
import { ArrowLeftRight, Ban, Check } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { ProductThumb, SCANNER_THUMB } from '../pms/ProductThumb'
import { ChannelReferenceNote } from '../oms/ChannelReferenceNote'
import type { PickingSessionLineItem } from './types'
import type { ScanActivity } from './scanSessionActivity'
import type { PackLineBreakdown } from './packLineBreakdown'
import { PackLineChanges, SCANNER_CHANGES, nothingToPack, showsChanges } from './PackLineChanges'

// SoldExpiryNote styling on the scanner's always-dark line rows.
export const SCANNER_SOLD_EXPIRY_CLASS = 'text-xs text-gray-400 truncate'

interface ScanSessionLineRowProps {
  token: string
  lineItem: PickingSessionLineItem
  doneQty: number
  disabled: boolean
  onClick: () => void
  // Extra detail lines under the name/SKU code.
  children?: ReactNode
  rowRef?: Ref<HTMLButtonElement>
  // Classes for a short "a scan just touched this line" effect.
  highlightClass?: string
  // Packing: what happened to each part of the line. A refunded or
  // replaced line never shows the green check -- it says what to do.
  breakdown?: PackLineBreakdown
}

// One order line on a session screen -- tap to open its sheet.
export function ScanSessionLineRow({ token, lineItem: li, doneQty, disabled, onClick, children, rowRef, highlightClass, breakdown }: ScanSessionLineRowProps) {
  if (breakdown && showsChanges(breakdown)) {
    return <ChangedLineRow {...{ token, lineItem: li, disabled, onClick, children, rowRef, highlightClass, breakdown }} />
  }
  const done = doneQty >= li.quantity
  return (
    <button
      ref={rowRef}
      type="button"
      onClick={onClick}
      disabled={disabled}
      className={clsx('w-full flex items-center gap-3 rounded-xl bg-night-800 border border-night-700 px-3.5 py-3 text-left hover:border-accent transition-colors', highlightClass)}
    >
      <ProductThumb token={token} productId={li.product_id} mediaId={li.featured_media_id} appearance={SCANNER_THUMB} title={li.name} />
      {done && <Check size={16} className="text-green-400 shrink-0" />}
      <div className="flex-1 min-w-0">
        <p className="text-sm truncate">{li.name}</p>
        {li.sku_code && <p className="text-xs text-gray-400 truncate">{li.sku_code}</p>}
        <ChannelReferenceNote reference={li.channel_reference} className="text-xs text-gray-400 truncate" />
        {children}
      </div>
      <p className={`text-sm font-medium shrink-0 ${done ? 'text-green-400' : 'text-gray-300'}`}>
        {doneQty} / {li.quantity}
      </p>
    </button>
  )
}

type ChangedLineRowProps = Omit<ScanSessionLineRowProps, 'doneQty' | 'breakdown'> & { breakdown: PackLineBreakdown }

// A packing line with refunded or replaced units: its own icon, the name
// struck through when nothing of it goes in the box, and what to do.
function ChangedLineRow({ token, lineItem: li, disabled, onClick, children, rowRef, highlightClass, breakdown: b }: ChangedLineRowProps) {
  const struck = nothingToPack(b)
  const toBox = b.packed + b.open
  return (
    <button
      ref={rowRef}
      type="button"
      onClick={onClick}
      disabled={disabled}
      data-testid="changed-line"
      className={clsx('w-full flex items-start gap-3 rounded-xl bg-night-800 border border-night-700 px-3.5 py-3 text-left hover:border-accent transition-colors', highlightClass)}
    >
      <ProductThumb token={token} productId={li.product_id} mediaId={li.featured_media_id} appearance={SCANNER_THUMB} title={li.name} />
      {b.refunded > 0
        ? <Ban size={16} className="text-red-300 shrink-0 mt-0.5" aria-hidden />
        : b.replaced > 0 && <ArrowLeftRight size={16} className="text-sky-300 shrink-0 mt-0.5" aria-hidden />}
      <div className="flex-1 min-w-0">
        <p className={clsx('text-sm truncate', struck && 'line-through text-gray-400')}>{li.name}</p>
        {li.sku_code && <p className="text-xs text-gray-400 truncate">{li.sku_code}</p>}
        <ChannelReferenceNote reference={li.channel_reference} className="text-xs text-gray-400 truncate" />
        {children}
        <PackLineChanges token={token} breakdown={b} appearance={SCANNER_CHANGES} />
      </div>
      {toBox > 0 && (
        <p className="text-sm font-medium shrink-0 text-gray-300">
          {b.packed} / {toBox}
        </p>
      )}
    </button>
  )
}

interface MissingLineCardProps {
  activity: ScanActivity
  name: string
  expectedQty: number
  actualQty: number
}

// A line that wasn't fully picked/packed, on the review and done screens.
export function MissingLineCard({ activity, name, expectedQty, actualQty }: MissingLineCardProps) {
  const { t } = useTranslation('scanner')
  const detail = activity === 'picking'
    ? t('session.expectedPicked', { expected: expectedQty, actual: actualQty })
    : t('session.expectedPacked', { expected: expectedQty, actual: actualQty })
  return (
    <div className="rounded-lg bg-night-800 border border-night-700 px-3 py-2">
      <p className="text-sm text-gray-200">{name}</p>
      <p className="text-xs text-gray-400">{detail}</p>
    </div>
  )
}
