import type { ReactNode } from 'react'
import { CheckCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { SalesOrder } from '../oms/types'
import type { MissingPackItem } from '../scanner/types'
import type { PackingChanges } from '../scanner/packLineBreakdown'
import { PackingChangesList } from '../scanner/PackingChangesList'
import { ADMIN_CHANGES } from '../scanner/PackLineChanges'
import { ADMIN_CHANGE_CARD } from './PackingReviewView'

interface PackingDoneViewProps {
  token: string
  order: SalesOrder
  missingItems: MissingPackItem[] | undefined
  // Refunded, replaced and added items, as the session applied them.
  changes: PackingChanges
  // The create/print label button, if any.
  labelAction: ReactNode
  onBack: () => void
}

// Shown once packing is complete: what (if anything) went short, every
// change to the order, the label, and the way back to the queue.
export function PackingDoneView({ token, order, missingItems, changes, labelAction, onBack }: PackingDoneViewProps) {
  const { t } = useTranslation('packing')
  return (
    <div className="flex-1 flex flex-col items-center justify-center p-8">
      <CheckCircle size={40} className="text-success mb-3" />
      <p className="text-sm font-semibold text-ink">
        {t('done.packed', { number: order.number || order.external_order_id })}
      </p>
      {!!missingItems?.length && (
        <div className="mt-4 w-full max-w-sm rounded-lg border dark:border-amber-500/30 border-amber-300 dark:bg-amber-500/5 bg-amber-50/40 p-3">
          <p className="text-2xs font-medium text-warning mb-2">{t('done.notFullyPacked')}</p>
          {missingItems.map(m => (
            <p key={m.line_item_id} className="text-2xs text-ink-2">
              {m.name}: {m.packed_qty}/{m.expected_qty}
            </p>
          ))}
        </div>
      )}
      {changes.count > 0 && (
        <div className="mt-4 w-full max-w-sm">
          <PackingChangesList token={token} changes={changes} appearance={ADMIN_CHANGES} cardClassName={ADMIN_CHANGE_CARD} titleClassName="text-2xs font-medium text-ink-2" currency={order.currency_code} />
        </div>
      )}

      {labelAction}

      <button
        type="button" onClick={onBack}
        className="mt-3 px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover"
      >
        {t('done.backToOrders')}
      </button>
    </div>
  )
}
