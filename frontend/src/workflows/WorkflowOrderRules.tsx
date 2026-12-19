import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { salesOrderSourceLabel } from '../oms/salesOrderDisplay'
import {
  createOrderRule, deleteOrderRule, getOrderRuleOptions, listOrderRules, updateOrderRule,
  type OrderRule, type OrderRuleInput, type OrderRuleOptions, type OrderRuleStatus,
} from './orderRulesApi'
import { listPaymentMethods } from '../paymentmethods/api'
import { PAYMENT_METHODS_PATH } from '../paymentmethods/paths'
import type { PaymentMethodKind, PaymentMethods } from '../paymentmethods/types'

const label = 'block text-2xs font-medium text-ink-4 mb-1'
const field = 'px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const chip = 'flex items-center gap-1.5 rounded-full border border-line px-2.5 py-1 text-2xs text-ink-2'

const STATUS_KEY: Record<OrderRuleStatus, 'processing' | 'onHold' | 'awaitingPayment' | 'shipped' | 'completed'> = { processing: 'processing', 'on-hold': 'onHold', awaiting_payment: 'awaitingPayment', shipped: 'shipped', completed: 'completed' }

const KINDS: Exclude<PaymentMethodKind, ''>[] = ['card_online', 'cash', 'bank_transfer', 'pay_later', 'voucher']

const blank = (): OrderRuleInput => ({
  name: '', enabled: false, sources: [], payment_methods: [], payment_kinds: [], payment_accounts: [], paid_at_checkout: false, trigger_status: 'completed', action: 'draft', send_email: false, settle: false, hold_zero_vat: true })

interface Row {
  // key is the rule's id, or a local one for a rule not saved yet.
  key: string
  saved: OrderRule | null
  draft: OrderRuleInput
  error: string
  busy: boolean
}

const toInput = (r: OrderRule): OrderRuleInput => ({
  name: r.name, enabled: r.enabled, sources: r.sources, payment_methods: r.payment_methods,
  payment_kinds: r.payment_kinds, payment_accounts: r.payment_accounts, paid_at_checkout: r.paid_at_checkout,
  trigger_status: r.trigger_status, action: r.action, send_email: r.send_email, settle: r.settle,
  hold_zero_vat: r.hold_zero_vat,
})

const toggle = <T,>(list: T[], v: T) => list.includes(v) ? list.filter(x => x !== v) : [...list, v]

// A workflow's order -> invoice rules: each turns orders from some
// channels, paid some ways, into invoices under this workflow when they
// reach a status -- a draft, or issued and maybe emailed. Each rule is
// saved on its own; orders made before a rule was turned on are left alone.
export function WorkflowOrderRules({ token, workflowId }: { token: string; workflowId: string }) {
  const { t } = useTranslation(['workflows', 'orders', 'paymentmethods'])
  const { confirm, confirmDialog } = useConfirm()
  const { formatDate } = useDateFormat()
  const [options, setOptions] = useState<OrderRuleOptions | null>(null)
  const [rows, setRows] = useState<Row[]>([])
  const [loadError, setLoadError] = useState('')
  // The shop's payment methods and accounts; null while unknown, and then
  // rules pick by code only.
  const [methods, setMethods] = useState<PaymentMethods | null>(null)

  useEffect(() => {
    let live = true
    Promise.all([getOrderRuleOptions(token), listOrderRules(token, workflowId)])
      .then(([o, list]) => {
        if (!live) return
        setOptions(o)
        setRows(list.map(r => ({ key: r.id, saved: r, draft: toInput(r), error: '', busy: false })))
      })
      .catch(e => { if (live) setLoadError(apiErrorText(e) ?? t('orderRules.loadFailed')) })
    listPaymentMethods(token).then(m => { if (live) setMethods(m) }, () => { /* rules pick by code only */ })
    return () => { live = false }
  }, [token, workflowId, t])

  // Paid at checkout: the methods with an account.
  const paidAtCheckout = methods?.methods.filter(m => m.account_id).length ?? 0
  const accounts = methods?.accounts.filter(a => a.active) ?? []

  const patch = (key: string, p: Partial<Row>) => setRows(rs => rs.map(r => r.key === key ? { ...r, ...p } : r))
  const edit = (row: Row, p: Partial<OrderRuleInput>) => {
    const draft = { ...row.draft, ...p }
    if (draft.action === 'draft') {
      draft.send_email = false
      draft.settle = false
    }
    // An emailed invoice records the payment (#205): without it a paid
    // order's invoice asks the customer to pay again. Settle is locked
    // while the invoice is emailed (#224).
    if (p.send_email) draft.settle = true
    patch(row.key, { draft })
  }

  async function save(row: Row) {
    patch(row.key, { busy: true, error: '' })
    try {
      const saved = row.saved ? await updateOrderRule(token, row.saved.id, row.draft) : await createOrderRule(token, workflowId, row.draft)
      patch(row.key, { saved, draft: toInput(saved), busy: false })
    } catch (e) {
      patch(row.key, { busy: false, error: apiErrorText(e) ?? t('orderRules.saveFailed') })
    }
  }

  async function remove(row: Row) {
    if (!row.saved) {
      setRows(rs => rs.filter(r => r.key !== row.key))
      return
    }
    if (!(await confirm({ title: t('orderRules.deleteConfirm', { name: row.saved.name }), confirmLabel: t('orderRules.delete'), destructive: true }))) return
    patch(row.key, { busy: true, error: '' })
    try {
      await deleteOrderRule(token, row.saved.id)
      setRows(rs => rs.filter(r => r.key !== row.key))
    } catch (e) {
      patch(row.key, { busy: false, error: apiErrorText(e) ?? t('orderRules.saveFailed') })
    }
  }

  return (
    <section aria-labelledby="workflow-rules-title" className="space-y-3 rounded-xl border border-line bg-surface p-4">
      <h3 id="workflow-rules-title" className="text-xs font-semibold text-ink">{t('orderRules.title')}</h3>
      <p className="text-2xs text-ink-4">{t('orderRules.help')}</p>
      {loadError && <p role="alert" className="text-2xs text-danger">{loadError}</p>}
      {options && rows.length === 0 && <p className="text-2xs text-ink-4">{t('orderRules.none')}</p>}
      {options && rows.map((row, i) => {
        const d = row.draft
        const id = `rule-${i}`
        const changed = !row.saved || JSON.stringify(toInput(row.saved)) !== JSON.stringify(d)
        return (
          <fieldset key={row.key} aria-label={row.saved?.name || t('orderRules.newRule')} className="space-y-3 rounded-lg border border-line p-3">
            <div className="flex flex-wrap items-end gap-3">
              <div className="grow">
                <label htmlFor={`${id}-name`} className={label}>{t('orderRules.name')}</label>
                <input id={`${id}-name`} maxLength={80} value={d.name} onChange={e => edit(row, { name: e.target.value })} className={`${field} w-full`} />
              </div>
              <label className="flex items-center gap-2 text-xs text-ink-2 pb-1.5">
                <input type="checkbox" checked={d.enabled} onChange={e => edit(row, { enabled: e.target.checked })} /> {t('orderRules.on')}
              </label>
            </div>
            <div>
              <span className={label}>{t('orderRules.channels')}</span>
              <div role="group" aria-label={t('orderRules.channels')} className="flex flex-wrap gap-1.5">
                {options.sources.map(s => (
                  <label key={s} className={chip}>
                    <input type="checkbox" checked={d.sources.includes(s)} onChange={() => edit(row, { sources: toggle(d.sources, s) })} /> {salesOrderSourceLabel(s)}
                  </label>
                ))}
              </div>
              <p className="mt-1 text-2xs text-ink-4">{t('orderRules.noneIsAny')}</p>
            </div>
            <div className="space-y-2">
              <span className={label}>{t('orderRules.paymentMethods')}</span>
              {methods && (
                <>
                  <label className={`${chip} w-fit`}>
                    <input type="checkbox" checked={d.paid_at_checkout} onChange={e => edit(row, { paid_at_checkout: e.target.checked })} />
                    {t('orderRules.paidAtCheckout', { count: paidAtCheckout })}
                  </label>
                  <div role="group" aria-label={t('orderRules.paymentKinds')} className="flex flex-wrap items-center gap-1.5">
                    <span className="text-2xs text-ink-4">{t('orderRules.paymentKinds')}</span>
                    {KINDS.map(k => (
                      <label key={k} className={chip}>
                        <input type="checkbox" checked={d.payment_kinds.includes(k)} onChange={() => edit(row, { payment_kinds: toggle(d.payment_kinds, k) })} />
                        {t(`paymentmethods:kinds.${k}`)}
                      </label>
                    ))}
                  </div>
                  {accounts.length > 0 && (
                    <div role="group" aria-label={t('orderRules.paymentAccounts')} className="flex flex-wrap items-center gap-1.5">
                      <span className="text-2xs text-ink-4">{t('orderRules.paymentAccounts')}</span>
                      {accounts.map(a => (
                        <label key={a.id} className={chip}>
                          <input type="checkbox" checked={d.payment_accounts.includes(a.id)}
                            onChange={() => edit(row, { payment_accounts: toggle(d.payment_accounts, a.id) })} /> {a.name}
                        </label>
                      ))}
                    </div>
                  )}
                </>
              )}
              {options.payment_methods.length === 0
                ? <p className="text-2xs text-ink-4">{t('orderRules.noPaymentMethods')}</p>
                : (
                  <div role="group" aria-label={t('orderRules.paymentCodes')} className="flex flex-wrap items-center gap-1.5">
                    {methods && <span className="text-2xs text-ink-4">{t('orderRules.paymentCodes')}</span>}
                    {options.payment_methods.map(m => (
                      <label key={m.code} className={chip}>
                        <input type="checkbox" checked={d.payment_methods.includes(m.code)}
                          onChange={() => edit(row, { payment_methods: toggle(d.payment_methods, m.code) })} /> {m.title || m.code}
                      </label>
                    ))}
                  </div>
                )}
              <p className="text-2xs text-ink-4">
                {t('orderRules.paymentHelp')}{' '}
                <Link to={PAYMENT_METHODS_PATH} className="text-accent hover:underline">{t('orderRules.manageMethods')}</Link>
              </p>
            </div>
            <div className="flex flex-wrap items-end gap-4">
              <div>
                <label htmlFor={`${id}-status`} className={label}>{t('orderRules.when')}</label>
                <select id={`${id}-status`} value={d.trigger_status} onChange={e => edit(row, { trigger_status: e.target.value as OrderRuleStatus })} className={field}>
                  {options.statuses.map(s => <option key={s} value={s}>{t(`orders:status.${STATUS_KEY[s]}`)}</option>)}
                </select>
              </div>
              <div>
                <label htmlFor={`${id}-action`} className={label}>{t('orderRules.then')}</label>
                <select id={`${id}-action`} value={d.action} onChange={e => edit(row, { action: e.target.value as OrderRuleInput['action'] })} className={field}>
                  <option value="draft">{t('orderRules.actionDraft')}</option>
                  <option value="issue">{t('orderRules.actionIssue')}</option>
                </select>
              </div>
              {d.action === 'issue' && (
                <label className={`flex items-center gap-2 text-xs pb-1.5 ${d.send_email && d.settle ? 'text-ink-4' : 'text-ink-2'}`}>
                  <input type="checkbox" checked={d.settle} onChange={e => edit(row, { settle: e.target.checked })}
                    disabled={d.send_email && d.settle} aria-describedby={d.send_email ? `${id}-settle-with-email` : undefined} /> {t('orderRules.settle')}
                </label>
              )}
              {d.action === 'issue' && (
                <label className="flex items-center gap-2 text-xs text-ink-2 pb-1.5">
                  <input type="checkbox" checked={d.send_email} onChange={e => edit(row, { send_email: e.target.checked })} /> {t('orderRules.email')}
                </label>
              )}
              {d.action === 'issue' && (
                <label className="flex items-center gap-2 text-xs text-ink-2 pb-1.5">
                  <input type="checkbox" checked={d.hold_zero_vat} onChange={e => edit(row, { hold_zero_vat: e.target.checked })} /> {t('orderRules.holdZeroVat')}
                </label>
              )}
            </div>
            {d.action === 'issue' && d.settle && <p className="text-2xs text-ink-4">{t('orderRules.settleHelp')}</p>}
            {d.action === 'issue' && d.send_email && <p id={`${id}-settle-with-email`} className="text-2xs text-ink-4">{t('orderRules.settleWithEmail')}</p>}
            {d.action === 'issue' && <p className="text-2xs text-ink-4">{t(d.hold_zero_vat ? 'orderRules.holdZeroVatHelp' : 'orderRules.holdZeroVatOffHelp')}</p>}
            {row.saved?.enabled && row.saved.active_from && <p className="text-2xs text-ink-4">{t('orderRules.activeFrom', { date: formatDate(row.saved.active_from) })}</p>}
            {row.error && <p role="alert" className="text-2xs text-danger">{row.error}</p>}
            <div className="flex items-center justify-end gap-2">
              <button type="button" onClick={() => { remove(row) }} disabled={row.busy}
                className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg text-2xs font-medium text-ink-3 hover:text-danger disabled:opacity-50">
                <Trash2 size={12} /> {t('orderRules.delete')}
              </button>
              <button type="button" onClick={() => { save(row) }} disabled={row.busy || !changed || d.name.trim() === ''}
                className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-2xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
                {row.busy ? t('saving') : t('orderRules.saveRule')}
              </button>
            </div>
          </fieldset>
        )
      })}
      {confirmDialog}
      {options && (
        <button type="button" onClick={() => setRows(rs => [...rs, { key: `new-${Date.now()}-${rs.length}`, saved: null, draft: blank(), error: '', busy: false }])}
          className="flex items-center gap-1 text-2xs font-medium text-accent hover:underline">
          <Plus size={12} /> {t('orderRules.add')}
        </button>
      )}
    </section>
  )
}
