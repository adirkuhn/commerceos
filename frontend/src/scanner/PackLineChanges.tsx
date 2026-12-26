import type { ReactNode } from 'react'
import clsx from 'clsx'
import { ArrowLeftRight, Ban, Check, CircleAlert, CircleDashed } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { ProductThumb, ADMIN_THUMB, SCANNER_THUMB, type ThumbAppearance } from '../pms/ProductThumb'
import type { LineReplacement, PackLineBreakdown } from './packLineBreakdown'

// ChangeAppearance is the styling a screen family gives the change notes
// -- the dark scanner app and the admin colour them differently. Every
// kind has its own icon and text too, never only a colour.
export interface ChangeAppearance {
  text: string
  muted: string
  packed: string
  refund: string
  replace: string
  open: string
  thumb: ThumbAppearance
}

export const SCANNER_CHANGES: ChangeAppearance = {
  text: 'text-xs text-gray-300', muted: 'text-xs text-gray-400',
  packed: 'text-green-400', refund: 'text-red-300', replace: 'text-sky-300', open: 'text-amber-300', thumb: SCANNER_THUMB,
}

export const ADMIN_CHANGES: ChangeAppearance = {
  text: 'text-xs text-ink-2', muted: 'text-2xs text-ink-4',
  packed: 'text-success', refund: 'text-danger', replace: 'text-accent', open: 'text-warning', thumb: ADMIN_THUMB,
}

// Nothing of the line goes in the box: it is all refunded or replaced.
export function nothingToPack(b: PackLineBreakdown): boolean {
  return b.changed && b.packed === 0 && b.open === 0
}

// The line shows its changes: part of it refunded, replaced, or its
// replacement shipped without.
export function showsChanges(b: PackLineBreakdown): boolean {
  return b.changed || b.shippedWithout > 0
}

function Part({ icon, className, children }: { icon: ReactNode; className: string; children: ReactNode }) {
  return <span className={clsx('inline-flex items-center gap-1', className)}>{icon}{children}</span>
}

// One product that goes in the box instead: photo, "3 × Product C", SKU.
export function ReplacementRow({ token, replacement: r, appearance }: { token: string; replacement: LineReplacement; appearance: ChangeAppearance }) {
  const { t } = useTranslation('packing')
  const name = r.name || t('changes.unknownProduct')
  return (
    <li className="flex items-center gap-2 min-w-0" data-testid="pack-replacement">
      <ProductThumb token={token} productId={r.productId} mediaId={r.mediaId} appearance={appearance.thumb} title={name} />
      <div className="min-w-0">
        <p className={clsx(appearance.text, 'truncate')}>{t('changes.replacement', { quantity: r.quantity, name })}</p>
        {r.skuCode && <p className={clsx(appearance.muted, 'font-mono truncate')}>{r.skuCode}</p>}
      </div>
    </li>
  )
}

interface PackLineChangesProps {
  token: string
  breakdown: PackLineBreakdown
  appearance: ChangeAppearance
}

// What happened to the parts of a changed order line: "1 packed · 1
// refunded", "Refunded × 2 – do not pack" with its reason, "Replaced by"
// with each product that goes in instead.
export function PackLineChanges({ token, breakdown: b, appearance }: PackLineChangesProps) {
  const { t } = useTranslation('packing')
  const allRefunded = b.refunded > 0 && b.refunded >= b.ordered
  const allReplaced = b.replaced > 0 && b.replaced >= b.ordered
  const reasons = [...new Set(b.refunds.map(r => r.reason).filter(Boolean))]
  const parts: ReactNode[] = []
  if (b.packed > 0) {
    parts.push(<Part key="packed" className={appearance.packed} icon={<Check size={12} aria-hidden />}>{t('changes.packed', { count: b.packed })}</Part>)
  }
  if (b.refunded > 0) {
    parts.push(
      <Part key="refunded" className={appearance.refund} icon={<Ban size={12} aria-hidden />}>
        {allRefunded ? t('changes.refundedDoNotPack', { count: b.refunded }) : t('changes.refunded', { count: b.refunded })}
      </Part>,
    )
  }
  if (b.replaced > 0) {
    parts.push(
      <Part key="replaced" className={appearance.replace} icon={<ArrowLeftRight size={12} aria-hidden />}>
        {allReplaced ? t('changes.replacedBy') : t('changes.replacedPartBy', { count: b.replaced })}
      </Part>,
    )
  }
  if (b.shippedWithout > 0) {
    parts.push(<Part key="without" className={appearance.open} icon={<CircleAlert size={12} aria-hidden />}>{t('changes.shippedWithout', { count: b.shippedWithout })}</Part>)
  }
  if (b.open > 0) {
    parts.push(<Part key="open" className={appearance.open} icon={<CircleDashed size={12} aria-hidden />}>{t('changes.toPack', { count: b.open })}</Part>)
  }
  return (
    <div className="mt-1 space-y-1" data-testid="pack-line-changes">
      <p className={clsx(appearance.text, 'flex flex-wrap items-center gap-x-1.5 gap-y-0.5')}>
        {parts.map((p, i) => <span key={i} className="inline-flex items-center gap-1.5">{i > 0 && <span aria-hidden className={appearance.muted}>·</span>}{p}</span>)}
      </p>
      {reasons.map(r => <p key={r} className={appearance.muted}>{t('changes.reason', { reason: r })}</p>)}
      {b.replacements.length > 0 && (
        <ul className="space-y-1">
          {b.replacements.map(r => <ReplacementRow key={r.scanId} token={token} replacement={r} appearance={appearance} />)}
        </ul>
      )}
    </div>
  )
}
