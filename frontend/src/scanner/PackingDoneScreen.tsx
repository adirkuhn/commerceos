import type { ReactNode } from 'react'
import { PackageCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { MissingPackItem } from './types'
import { MissingLineCard } from './ScanSessionLines'
import type { PackingChanges } from './packLineBreakdown'
import { PackingChangesList } from './PackingChangesList'
import { SCANNER_CHANGES } from './PackLineChanges'
import { SCANNER_CHANGE_CARD } from './PackingReviewScreen'

interface PackingDoneScreenProps {
  // The order's currency, for the price of an item added with one.
  currency?: string
  token: string
  missingItems?: MissingPackItem[]
  // Refunded, replaced and added items, as the session applied them.
  changes: PackingChanges
  labelButton: ReactNode
  onDone: () => void
  // Overlays: the label modals.
  children?: ReactNode
}

// "Order packed": what wasn't fully packed, every change to the order, the
// label, and Done.
export function PackingDoneScreen({ token, missingItems, changes, labelButton, onDone, children, currency }: PackingDoneScreenProps) {
  const { t } = useTranslation('scanner')
  return (
    <div className="fixed inset-0 flex flex-col bg-night-950 text-gray-100">
      <div className="flex flex-col items-center text-center gap-3 px-6 pt-8 pb-4 shrink-0">
        <div className="w-14 h-14 rounded-2xl bg-green-600/20 flex items-center justify-center">
          <PackageCheck size={26} className="text-green-400" />
        </div>
        <h1 className="text-lg font-semibold">{t('packDone.title')}</h1>
        {!missingItems?.length && changes.count === 0 && <p className="text-sm text-gray-400">{t('packDone.all')}</p>}
      </div>
      {(!!missingItems?.length || changes.count > 0) && (
        <div className="flex-1 overflow-y-auto px-6 pb-4 space-y-2">
          {!!missingItems?.length && (
            <>
              <p className="text-sm text-amber-400">{t('packDone.notFully', { count: missingItems.length })}</p>
              {missingItems.map(m => (
                <MissingLineCard key={m.line_item_id} activity="packing" name={m.name} expectedQty={m.expected_qty} actualQty={m.packed_qty} />
              ))}
            </>
          )}
          <PackingChangesList token={token} changes={changes} appearance={SCANNER_CHANGES} cardClassName={SCANNER_CHANGE_CARD} titleClassName="text-sm text-gray-300 pt-2" currency={currency} />
        </div>
      )}
      <div className="p-6 shrink-0 space-y-2">
        {labelButton}
        <button onClick={onDone} className="w-full py-3 rounded-xl bg-accent-solid text-white font-semibold hover:bg-accent-solid-hover">
          {t('shared.done')}
        </button>
      </div>

      {children}
    </div>
  )
}
