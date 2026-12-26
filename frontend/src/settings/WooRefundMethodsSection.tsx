import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { apiErrorText } from '../api/apiErrorText'
import { listWooRefundMethods, updateWooRefundMethods } from '../oms/api'
import { WOO_REFUND_MODES } from '../oms/types'
import type { WooRefundMethod, WooRefundMethodInput, WooRefundMode } from '../oms/types'

// A row as staff edit it: the numbers as typed, so an empty age (no
// limit) stays empty.
interface Draft {
  mode: WooRefundMode
  maxAge: string
  recheck: string
}

function draftOf(m: WooRefundMethod): Draft {
  return { mode: m.mode, maxAge: m.max_order_age_days == null ? '' : String(m.max_order_age_days), recheck: String(m.recheck_after_hours) }
}

// The row as the API takes it: an empty age is no limit, an empty
// check-again is off. The server checks the ranges.
export function toWooRefundMethodInput(paymentMethod: string, d: Draft): WooRefundMethodInput {
  const age = d.maxAge.trim()
  const recheck = d.recheck.trim()
  return {
    payment_method: paymentMethod,
    mode: d.mode,
    max_order_age_days: age === '' ? null : Number.parseInt(age, 10),
    recheck_after_hours: recheck === '' ? 0 : Number.parseInt(recheck, 10),
  }
}

// Settings > Payment methods: per WooCommerce payment method, how a new
// refund of an order paid with it is paid back -- through the gateway,
// recorded in WooCommerce only, or by hand (every method's default).
// Each row saves on its own and sends only itself.
export function WooRefundMethodsSection() {
  const { t } = useTranslation(['settings', 'common'])
  const { token } = useAuth()
  const canEdit = useCanWrite(actionRules('refunds.wooCommerceMethods'))
  const [methods, setMethods] = useState<WooRefundMethod[] | null>(null)
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [saving, setSaving] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState<string | null>(null)

  function show(list: WooRefundMethod[]) {
    setMethods(list)
    setDrafts(Object.fromEntries(list.map(m => [m.payment_method, draftOf(m)])))
  }

  useEffect(() => {
    if (!token) return
    listWooRefundMethods(token).then(show).catch((err: unknown) => setError(apiErrorText(err) ?? t('wooRefunds.loadFailed')))
  }, [token, t])

  function edit(pm: string, change: Partial<Draft>) {
    setDrafts(d => ({ ...d, [pm]: { ...d[pm], ...change } }))
    setSaved(null)
  }

  async function save(pm: string) {
    setSaving(pm)
    setError('')
    setSaved(null)
    try {
      const list = await updateWooRefundMethods(token ?? '', [toWooRefundMethodInput(pm, drafts[pm])])
      // Only this row takes the answer: other rows keep what is typed.
      setMethods(list)
      setDrafts(d => {
        const next = { ...d }
        for (const m of list) {
          if (m.payment_method === pm || !(m.payment_method in next)) next[m.payment_method] = draftOf(m)
        }
        return next
      })
      setSaved(pm)
    } catch (err) {
      setError(apiErrorText(err) ?? t('wooRefunds.saveFailed'))
    } finally {
      setSaving(null)
    }
  }

  const input = 'w-20 px-2 py-1 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus disabled:opacity-60'

  return (
    <section aria-labelledby="woo-refunds-title" className="mt-6 bg-raised rounded-xl border border-line p-4 space-y-3">
      <div>
        <h3 id="woo-refunds-title" className="text-sm font-semibold text-ink">{t('wooRefunds.title')}</h3>
        <p className="text-2xs text-ink-4 mt-0.5">{t('wooRefunds.subtitle')}</p>
      </div>
      {!methods && !error && <p className="text-2xs text-ink-4">{t('common:status.loading')}</p>}
      {methods && methods.length === 0 && <p className="text-2xs text-ink-4">{t('wooRefunds.empty')}</p>}
      {methods && methods.length > 0 && (
        <div className="overflow-x-auto">
          <table className="w-full text-xs">
            <thead>
              <tr className="text-left text-2xs text-ink-4 caps-label">
                <th className="py-1.5 pr-3 font-medium">{t('wooRefunds.method')}</th>
                <th className="py-1.5 pr-3 font-medium">{t('wooRefunds.mode')}</th>
                <th className="py-1.5 pr-3 font-medium">{t('wooRefunds.maxAge')}</th>
                <th className="py-1.5 pr-3 font-medium">{t('wooRefunds.recheck')}</th>
                <th className="py-1.5" />
              </tr>
            </thead>
            <tbody className="divide-y divide-line/60">
              {methods.map(m => {
                const pm = m.payment_method
                const d = drafts[pm] ?? draftOf(m)
                const name = pm === '' ? t('wooRefunds.noMethod') : pm
                const disabled = !canEdit || saving !== null
                return (
                  <tr key={pm || '(none)'}>
                    <td className="py-2 pr-3 align-top">
                      <span className="block font-mono text-ink">{name}</span>
                      {m.title && <span className="block text-2xs text-ink-3">{m.title}</span>}
                      <span className="block text-2xs text-ink-4">{t('wooRefunds.orders', { count: m.orders })}</span>
                    </td>
                    <td className="py-2 pr-3 align-top">
                      <select value={d.mode} disabled={disabled} aria-label={t('wooRefunds.modeFor', { method: name })}
                        onChange={e => edit(pm, { mode: e.target.value as WooRefundMode })}
                        className="px-2 py-1 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus disabled:opacity-60">
                        {WOO_REFUND_MODES.map(mode => <option key={mode} value={mode}>{t(`wooRefunds.modes.${mode}`)}</option>)}
                      </select>
                    </td>
                    <td className="py-2 pr-3 align-top">
                      <input type="number" min={1} max={3650} value={d.maxAge} disabled={disabled} placeholder={t('wooRefunds.noLimit')}
                        aria-label={t('wooRefunds.maxAgeFor', { method: name })} onChange={e => edit(pm, { maxAge: e.target.value })} className={input} />
                    </td>
                    <td className="py-2 pr-3 align-top">
                      <input type="number" min={0} max={720} value={d.recheck} disabled={disabled}
                        aria-label={t('wooRefunds.recheckFor', { method: name })} onChange={e => edit(pm, { recheck: e.target.value })} className={input} />
                    </td>
                    <td className="py-2 align-top text-right">
                      {canEdit && (
                        <button type="button" onClick={() => { void save(pm) }} disabled={disabled}
                          aria-label={t('wooRefunds.saveFor', { method: name })}
                          className="px-3 py-1 rounded-lg bg-fill text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50 transition-colors">
                          {saving === pm ? t('common:actions.saving') : t('wooRefunds.save')}
                        </button>
                      )}
                      {saved === pm && <span role="status" className="block text-2xs text-success mt-1">{t('common:status.saved')}</span>}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
      <p className="text-2xs text-ink-4">{t('wooRefunds.help')}</p>
      {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
    </section>
  )
}
