import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { CheckCircle2, Plus, Printer, ScanBarcode, Search, X } from 'lucide-react'
import { useDateFormat } from '../format/DateFormatProvider'
import Pagination from '../components/common/Pagination'
import { ScanErrorDialog } from '../packing/PackingDialogs'
import { useFocusScanInputAfterAlert } from '../scanner/scanErrorAlert'
import { PackageRow } from './PackageRow'
import { TodayList } from './TodayList'
import { HandoverPrint } from './HandoverPrint'
import { READY_PER_PAGE, useHandover } from './useHandover'
import type { HandoverHandler } from './handlers'
import type { Handover } from './types'

interface Props {
  token: string
  handler: HandoverHandler
  search: string
  page: number
  onSearch: (q: string | null) => void
  onPage: (page: number) => void
  nameFor: (userId: string) => string
}

const BUTTON = 'flex items-center justify-center gap-1.5 min-h-11 sm:min-h-8 px-3 rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink transition-colors disabled:opacity-50'

// One handler's handover desk: scan labels (or add from the ready list)
// into this handover, confirm it, print the list. A label for another
// carrier or courier is refused with a blocking alert and a beep.
export function HandoverDesk({ token, handler, search, page, onSearch, onPage, nameFor }: Props) {
  const { t } = useTranslation(['shipping', 'common'])
  const dates = useDateFormat()
  const h = useHandover({ token, handler: handler.value, search, page })
  const [code, setCode] = useState('')
  const [query, setQuery] = useState(search)
  const [printing, setPrinting] = useState<Handover | null>(null)
  const codeRef = useRef<HTMLInputElement>(null)
  useFocusScanInputAfterAlert(codeRef, !!h.scanError)

  useEffect(() => { setQuery(search) }, [search])
  useEffect(() => { codeRef.current?.focus() }, [handler.value])
  useEffect(() => {
    if (!printing) return
    const id = window.setTimeout(() => window.print(), 0)
    return () => window.clearTimeout(id)
  }, [printing])

  const submitScan = async () => {
    if (await h.scan(code)) setCode('')
  }

  return (
    <>
      <div className="flex-1 overflow-y-auto print:hidden">
        <div className="grid gap-4 p-4 sm:p-6 lg:grid-cols-2 items-start">
          <div className="flex flex-col gap-4 min-w-0">
            <form className="flex items-center gap-3 px-4 py-3 rounded-xl border-2 border-accent bg-raised"
              onSubmit={e => { e.preventDefault(); void submitScan() }}>
              <ScanBarcode size={20} className="text-accent shrink-0" aria-hidden />
              <input
                ref={codeRef} type="text" value={code} onChange={e => setCode(e.target.value)} disabled={!!h.scanError}
                aria-label={t('handover.scanLabel')} placeholder={t('handover.scanPlaceholder')}
                className="flex-1 min-w-0 bg-transparent text-sm text-ink outline-none placeholder-ink-4 font-mono disabled:opacity-50"
              />
            </form>
            {h.notice && <p role="status" className="text-2xs text-ink-3 -mt-2">{h.notice}</p>}

            <section aria-label={t('handover.thisHandover')} className="rounded-lg border border-line bg-surface">
              <div className="flex items-center justify-between gap-2 px-4 py-2.5 border-b border-line">
                <h2 className="text-xs font-semibold text-ink">{t('handover.thisHandover')}</h2>
                <span className="text-2xs text-ink-4 tabular-nums">{t('handover.packages', { count: h.basket.length })}</span>
              </div>
              {h.basket.length === 0 && <p className="px-4 py-3 text-2xs text-ink-4">{t('handover.basketEmpty')}</p>}
              <ul>
                {h.basket.map(p => (
                  <PackageRow key={p.shipment_id} p={p} action={
                    <button type="button" onClick={() => h.remove(p.shipment_id)} aria-label={t('handover.remove', { number: p.order_number })}
                      className="shrink-0 w-11 h-11 sm:w-8 sm:h-8 flex items-center justify-center rounded-md text-ink-4 hover:bg-hover hover:text-ink">
                      <X size={13} />
                    </button>
                  } />
                ))}
              </ul>
              <div className="px-4 py-3 border-t border-line flex flex-col gap-2">
                {h.confirmError && <p role="alert" className="text-2xs text-danger">{h.confirmError}</p>}
                <button type="button" onClick={() => void h.confirm()} disabled={h.basket.length === 0 || h.busy}
                  className="min-h-11 rounded-lg bg-accent-solid text-white text-sm font-semibold hover:bg-accent-solid-hover disabled:opacity-40">
                  {h.busy ? t('handover.confirming') : t('handover.confirm', { count: h.basket.length, name: handler.name })}
                </button>
              </div>
            </section>

            {h.confirmed && (
              <div role="status" className="flex items-center gap-3 rounded-lg border border-success/40 bg-success/10 px-4 py-3">
                <CheckCircle2 size={16} className="text-success shrink-0" aria-hidden />
                <p className="flex-1 text-xs text-ink">{t('handover.confirmed', { count: h.confirmed.items.length, name: handler.name })}</p>
                <button type="button" className={BUTTON} onClick={() => setPrinting(h.confirmed)}><Printer size={13} /> {t('handover.print')}</button>
              </div>
            )}

            <TodayList handovers={h.today} nameFor={nameFor} onPrint={setPrinting} />
          </div>

          <section aria-label={t('handover.ready')} className="rounded-lg border border-line bg-surface min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 border-b border-line">
              <h2 className="text-xs font-semibold text-ink">{t('handover.ready')}</h2>
              <form className="flex items-center gap-1.5 h-11 sm:h-8 px-2 rounded-md border border-line bg-raised w-full sm:w-72"
                onSubmit={e => { e.preventDefault(); onSearch(query.trim() || null) }}>
                <Search size={12} className="text-ink-4" aria-hidden />
                <input type="search" value={query} onChange={e => setQuery(e.target.value)} aria-label={t('handover.search')} placeholder={t('handover.search')}
                  className="flex-1 min-w-0 bg-transparent text-xs text-ink outline-none placeholder-ink-4" />
              </form>
            </div>
            {h.readyError && <p role="alert" className="px-4 py-3 text-2xs text-danger">{h.readyError}</p>}
            {!h.ready && !h.readyError && <p className="px-4 py-3 text-2xs text-ink-4">{t('common:status.loading')}</p>}
            {h.ready && h.ready.data.length === 0 && <p className="px-4 py-3 text-2xs text-ink-4">{search ? t('handover.readyNoMatch') : t('handover.readyEmpty')}</p>}
            <ul>
              {h.ready?.data.map(p => {
                const added = h.inBasket(p.shipment_id)
                return (
                  <PackageRow key={p.shipment_id} p={p} meta={p.packed_at ? t('handover.packedAt', { time: dates.formatDateTime(p.packed_at) }) : undefined} action={
                    <button type="button" onClick={() => h.add(p)} disabled={added} aria-label={t('handover.add', { number: p.order_number })}
                      className={clsx('shrink-0 w-11 h-11 sm:w-8 sm:h-8 flex items-center justify-center rounded-md border border-line', added ? 'text-success' : 'text-ink-3 hover:bg-hover hover:text-ink')}>
                      {added ? <CheckCircle2 size={13} /> : <Plus size={13} />}
                    </button>
                  } />
                )
              })}
            </ul>
            {h.ready && <Pagination page={page} pageSize={READY_PER_PAGE} totalItems={h.ready.meta.total} onPageChange={onPage} />}
          </section>
        </div>
      </div>
      {printing && <HandoverPrint handover={printing} handlerName={handler.name} byName={nameFor(printing.created_by)} />}
      {h.scanError && <ScanErrorDialog message={h.scanError} onDismiss={h.dismissScanError} />}
    </>
  )
}
