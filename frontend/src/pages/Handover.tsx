import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { ChevronLeft, Forklift } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { useQueryPage, useQueryString } from '../routing/useQueryState'
import { LIST_TOOLBAR, LIST_TOOLBAR_ROW, LIST_TOOLBAR_TITLE } from '../components/common/listToolbar'
import { useMemberNames } from '../team/hooks/useMemberNames'
import { HandlerList } from '../handover/HandlerList'
import { HandoverDesk } from '../handover/HandoverDesk'
import { findHandler } from '../handover/handlers'
import { useHandoverHandlers } from '../handover/useHandoverHandlers'

// Handing packed orders over to whoever takes them out: /handover lists
// the couriers and carriers; ?handler=courier:<id>|carrier:<key> opens one's
// desk (&q= searches its ready list, &page= pages it).
export default function Handover() {
  const { token } = useAuth()
  const { t } = useTranslation('shipping')
  const [handlerParam, setHandler] = useQueryString('handler', { history: 'push', resets: ['q', 'page'] })
  const [search, setSearch] = useQueryString('q', { resets: ['page'] })
  const [page, setPage] = useQueryPage()
  const { handlers, loading, error } = useHandoverHandlers(token ?? '')
  const nameFor = useMemberNames(token ?? '')
  const handler = findHandler(handlers, handlerParam)

  return (
    <div className="flex flex-col h-full">
      {handlerParam && (
        <div className={clsx(LIST_TOOLBAR, 'print:hidden')}>
          <div className={clsx('flex items-center gap-2', LIST_TOOLBAR_TITLE)}>
            <Forklift size={14} className="text-accent" />
            <h1 className="text-sm font-semibold text-ink">{t('handover.title')}</h1>
          </div>
          <div className={clsx('flex items-center gap-2', LIST_TOOLBAR_ROW)}>
            <button type="button" onClick={() => setHandler(null)}
              className="flex items-center gap-1 min-h-11 sm:min-h-8 px-2 rounded-md text-xs font-semibold text-ink-2 hover:bg-hover">
              <ChevronLeft size={13} /> {t('handover.all')}
            </button>
            {handler && <h2 className="text-sm font-semibold text-ink truncate">{t('handover.deskTitle', { name: handler.name })}</h2>}
          </div>
        </div>
      )}
      {handler
        ? <HandoverDesk token={token ?? ''} handler={handler} search={search ?? ''} page={page} onSearch={setSearch} onPage={setPage} nameFor={nameFor} />
        : handlerParam && !loading && !error
          ? <p role="alert" className="p-5 text-xs text-danger">{t('handover.unknownHandler')}</p>
          : <HandlerList handlers={handlers} loading={loading} error={error} onOpen={setHandler} />}
    </div>
  )
}
