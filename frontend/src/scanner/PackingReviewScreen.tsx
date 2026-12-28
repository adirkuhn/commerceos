import type { ReactNode } from 'react'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { SalesOrder } from '../oms/types'
import type { MissingPackItem } from './types'
import { ScanSessionOrderBand } from './ScanSessionOrderBand'
import { MissingLineCard } from './ScanSessionLines'
import type { PackingChanges } from './packLineBreakdown'
import { PackingChangesList } from './PackingChangesList'
import { SCANNER_CHANGES } from './PackLineChanges'
import { PackingCustomerMessageBlock, SCANNER_MESSAGE_BLOCK } from '../packing/customerMessage/PackingCustomerMessageBlock'
import { PackingSettlementBlock } from '../packing/customerMessage/PackingSettlementBlock'
import type { PackingCustomerMessage } from '../packing/customerMessage/usePackingCustomerMessage'

export const SCANNER_CHANGE_CARD = 'rounded-lg bg-night-800 border border-night-700 px-3 py-2'

interface PackingReviewScreenProps {
  token: string
  order: SalesOrder
  missing: MissingPackItem[]
  // Refunded, replaced and added items -- listed before finishing.
  changes: PackingChanges
  error: string
  finishing: boolean
  labelButton: ReactNode
  // "Message the customer" about what packing refunds and replaces.
  customerMessage?: PackingCustomerMessage
  onBack: () => void
  onConfirm: () => void
  // Overlays: the stock-shortfall dialog and the label modals.
  children?: ReactNode
}

// "Review before finishing": what isn't fully packed yet, every change to
// the order, the label, and the confirm button.
export function PackingReviewScreen({ token, order, missing, changes, error, finishing, labelButton, customerMessage, onBack, onConfirm, children }: PackingReviewScreenProps) {
  const { t } = useTranslation('scanner')
  return (
    <div className="fixed inset-0 flex flex-col bg-night-950 text-gray-100">
      <div className="flex items-center gap-3 px-4 py-4 border-b border-night-700 shrink-0">
        <button aria-label={t('review.backToPacking')} onClick={onBack} className="w-11 h-11 -ml-3 -my-2 flex items-center justify-center rounded-lg shrink-0" title={t('review.backToPacking')}>
          <ArrowLeft size={18} className="text-gray-400" />
        </button>
        <h1 className="flex-1 text-base font-semibold">{t('review.title')}</h1>
      </div>
      <ScanSessionOrderBand order={order} />
      <div className="flex-1 overflow-y-auto px-4 py-3 space-y-2">
        {missing.length === 0 && changes.count === 0 && (
          <p className="text-center text-sm text-gray-400 py-8">{t('review.allPacked')}</p>
        )}
        {missing.length > 0 && (
          <>
            <p className="text-sm text-amber-400">{t('review.notFullyPacked', { count: missing.length })}</p>
            {missing.map(m => (
              <MissingLineCard key={m.line_item_id} activity="packing" name={m.name} expectedQty={m.expected_qty} actualQty={m.packed_qty} />
            ))}
          </>
        )}
        <PackingChangesList token={token} changes={changes} appearance={SCANNER_CHANGES} cardClassName={SCANNER_CHANGE_CARD} titleClassName="text-sm text-gray-300 pt-2" currency={order.currency_code} />
        <PackingSettlementBlock money={customerMessage?.preview?.money} appearance={SCANNER_MESSAGE_BLOCK} />
        {customerMessage && <PackingCustomerMessageBlock message={customerMessage} appearance={SCANNER_MESSAGE_BLOCK} />}
      </div>
      <div className="p-4 border-t border-night-700 shrink-0 space-y-2">
        {error && <p className="text-sm text-red-400">{error}</p>}
        {labelButton}
        <button
          onClick={onConfirm}
          disabled={finishing}
          className="w-full py-3 rounded-xl bg-green-600 text-white font-semibold hover:bg-green-700 disabled:opacity-50"
        >
          {finishing ? t('review.completing') : t('review.confirm')}
        </button>
        <button onClick={onBack} className="w-full py-2.5 rounded-xl bg-night-800 text-gray-300 text-sm font-medium">
          {t('review.backScanMore')}
        </button>
      </div>
      {children}
    </div>
  )
}
