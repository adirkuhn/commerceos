import { useTranslation } from 'react-i18next'

// Below a queue list read a page at a time: reads the next page.
export function QueueLoadMore({ shown, total, hasMore, onLoadMore }: { shown: number; total: number; hasMore: boolean; onLoadMore: () => void }) {
  const { t } = useTranslation('orders')
  if (!hasMore) return null
  return (
    <div className="px-3 py-2">
      <button type="button" onClick={onLoadMore}
        className="w-full h-8 rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink">
        {t('queueView.loadMore', { shown, total })}
      </button>
    </div>
  )
}
