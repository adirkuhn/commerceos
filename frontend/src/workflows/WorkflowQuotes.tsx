import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MessageCenterNote } from './MessageCenterNote'
import { listWarehouses } from '../inventory/api'
import { WorkflowEmailTexts, type EmailTexts } from './WorkflowEmailTexts'
import { QUOTE_PLACEHOLDERS, type QuoteSettings } from './types'

const label = 'block text-2xs font-medium text-ink-4 mb-1'
const field = 'px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'

export interface QuoteDraft {
  settings: QuoteSettings
  // link_days as typed.
  days: string
  email: EmailTexts
}

/** Whether the link's days as typed are no whole number of 1 to 365. */
export function quoteDaysBad(days: string): boolean {
  const n = Number(days)
  return days.trim() === '' || !Number.isInteger(n) || n < 1 || n > 365
}

// The workflow's quotes: whether customers answer them online (accept
// with a signature, or decline) through a link in their email, how long
// the link works, whether the shop signs first, whether an accepted quote
// becomes a sales order by itself, and that email's words.
export function WorkflowQuotes({ token, value, standard, onChange }: {
  token: string
  value: QuoteDraft
  standard: EmailTexts
  onChange: (v: QuoteDraft) => void
}) {
  const { t } = useTranslation('workflows')
  const [warehouses, setWarehouses] = useState<{ id: string; name: string }[]>([])
  const s = value.settings
  const set = (patch: Partial<QuoteSettings>) => onChange({ ...value, settings: { ...s, ...patch } })

  useEffect(() => {
    if (!s.auto_order) return
    let live = true
    listWarehouses(token).then(list => { if (live) setWarehouses(list.filter(w => w.active)) }).catch(() => { if (live) setWarehouses([]) })
    return () => { live = false }
  }, [token, s.auto_order])

  return (
    <section aria-labelledby="workflow-quotes-title" className="space-y-3 rounded-xl border border-line bg-surface p-4">
      <h3 id="workflow-quotes-title" className="text-xs font-semibold text-ink">{t('quotes.title')}</h3>
      <p className="text-2xs text-ink-4">{t('quotes.help')}</p>
      <label className="flex items-center gap-2 text-xs text-ink-2">
        <input type="checkbox" checked={s.signing} onChange={e => set({ signing: e.target.checked })} /> {t('quotes.signing')}
      </label>
      {s.signing && <>
        <div className="flex flex-wrap items-end gap-4">
          <div>
            <label htmlFor="workflow-quote-days" className={label}>{t('quotes.linkDays')}</label>
            <input id="workflow-quote-days" inputMode="numeric" value={value.days} onChange={e => onChange({ ...value, days: e.target.value })}
              aria-invalid={quoteDaysBad(value.days) || undefined} className={`${field} w-24`} />
          </div>
          <label className="flex items-center gap-2 text-xs text-ink-2 pb-1.5">
            <input type="checkbox" checked={s.shop_signs_first} onChange={e => set({ shop_signs_first: e.target.checked })} /> {t('quotes.shopSignsFirst')}
          </label>
        </div>
        {quoteDaysBad(value.days) && <p role="alert" className="text-2xs text-danger">{t('quotes.daysBad')}</p>}
        <label className="flex items-center gap-2 text-xs text-ink-2">
          <input type="checkbox" checked={s.auto_order} onChange={e => set({ auto_order: e.target.checked })} /> {t('quotes.autoOrder')}
        </label>
        {s.auto_order && (
          <div>
            <label htmlFor="workflow-quote-warehouse" className={label}>{t('quotes.warehouse')}</label>
            <select id="workflow-quote-warehouse" value={s.order_warehouse_id ?? ''} onChange={e => set({ order_warehouse_id: e.target.value || null })} className={field}>
              <option value="">{t('quotes.pickWarehouse')}</option>
              {warehouses.map(w => <option key={w.id} value={w.id}>{w.name}</option>)}
            </select>
            {!s.order_warehouse_id && <p role="alert" className="mt-1 text-2xs text-danger">{t('quotes.warehouseNeeded')}</p>}
          </div>
        )}
        <WorkflowEmailTexts token={token} idPrefix="workflow-quote-email" title={t('quotes.email')} placeholders={QUOTE_PLACEHOLDERS} sampleKind={null}
          labels={{ insert: t('quotes.insert'), subject: t('email.subject'), text: t('email.text'), sample: t('email.sample') }}
          value={value.email} standard={standard} onChange={email => onChange({ ...value, email })} />
        <p className="text-2xs text-ink-4">{t('quotes.linkNote')}</p>
        <MessageCenterNote />
      </>}
    </section>
  )
}
