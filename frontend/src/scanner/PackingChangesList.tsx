import clsx from 'clsx'
import { ArrowLeftRight, Ban, Gift, Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import type { PackingChanges } from './packLineBreakdown'
import { ReplacementRow, type ChangeAppearance } from './PackLineChanges'

interface PackingChangesListProps {
  token: string
  changes: PackingChanges
  appearance: ChangeAppearance
  // The card each change sits in.
  cardClassName: string
  titleClassName: string
  // The order's currency: an item added with a price shows it (#335).
  currency?: string
}

// Every change a packing session makes to the order -- refunded lines,
// replaced lines, added items -- on the review and done screens. Renders
// nothing without changes.
export function PackingChangesList({ token, changes, appearance, cardClassName, titleClassName, currency }: PackingChangesListProps) {
  const { t } = useTranslation('packing')
  if (changes.count === 0) return null
  return (
    <section aria-label={t('changes.title')} className="space-y-2" data-testid="packing-changes">
      <p className={titleClassName}>{t('changes.title')}</p>
      <ul className="space-y-2">
        {changes.refunded.map(c => (
          <li key={`refund-${c.lineItemId}`} className={cardClassName}>
            <p className={clsx(appearance.text, 'flex items-center gap-1.5')}>
              <Ban size={14} className={clsx(appearance.refund, 'shrink-0')} aria-hidden />
              <span className="line-through">{c.name}</span>
            </p>
            <p className={clsx(appearance.text, appearance.refund)}>{t('changes.refundedDoNotPack', { count: c.quantity })}</p>
            {c.reasons.map(r => <p key={r} className={appearance.muted}>{t('changes.reason', { reason: r })}</p>)}
          </li>
        ))}
        {changes.replaced.map(c => (
          <li key={`replace-${c.lineItemId}`} className={cardClassName}>
            <p className={clsx(appearance.text, 'flex items-center gap-1.5')}>
              <ArrowLeftRight size={14} className={clsx(appearance.replace, 'shrink-0')} aria-hidden />
              <span className="line-through">{c.name}</span>
            </p>
            <p className={clsx(appearance.text, appearance.replace)}>{c.covers >= c.ordered ? t('changes.replacedBy') : t('changes.replacedPartBy', { count: c.covers })}</p>
            <ul className="mt-1 space-y-1">
              {c.replacements.map(r => <ReplacementRow key={r.scanId} token={token} replacement={r} appearance={appearance} />)}
            </ul>
          </li>
        ))}
        {changes.added.map(c => {
          const name = c.name || c.skuCode || t('changes.extraItem')
          return (
            <li key={`added-${c.scanId}`} className={cardClassName}>
              <p className={clsx(appearance.text, 'flex items-center gap-1.5')}>
                {c.kind === 'freebie'
                  ? <Gift size={14} className={clsx(appearance.packed, 'shrink-0')} aria-hidden />
                  : <Plus size={14} className={clsx(appearance.packed, 'shrink-0')} aria-hidden />}
                {c.kind === 'freebie' ? t('changes.addedFree', { quantity: c.quantity, name }) : t('changes.addedCharged', { quantity: c.quantity, name })}
              </p>
              {c.skuCode && c.skuCode !== name && <p className={clsx(appearance.muted, 'font-mono')}>{c.skuCode}</p>}
              {c.kind === 'new_item' && c.unitPriceMinor > 0 && currency && (
                <p className={appearance.muted} data-testid="added-price">
                  <Money minor={c.unitPriceMinor} currency={currency} /> {t('changes.perUnit')}
                </p>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
