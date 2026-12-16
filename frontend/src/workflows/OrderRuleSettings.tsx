import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../api/apiErrorText'
import { PAYMENT_METHODS_PATH } from '../paymentmethods/paths'
import { getOrderRuleSettings, updateOrderRuleSettings, type OrderRuleSettings as Settings } from './orderRulesApi'

const label = 'block text-2xs font-medium text-ink-4 mb-1'
const field = 'px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'

// The shop's settings for every order -> invoice rule, whatever its
// workflow: who an invoice for a sale without a customer (a till sale) is
// addressed to. Where each payment method's money goes, which a rule that
// records the payment books it on, is set under Payment methods.
export function OrderRuleSettings({ token }: { token: string }) {
  const { t } = useTranslation('workflows')
  const [saved, setSaved] = useState<Settings | null>(null)
  const [walkIn, setWalkIn] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState(false)

  const take = (s: Settings) => {
    setSaved(s)
    setWalkIn(s.walk_in_name)
  }

  useEffect(() => {
    let live = true
    getOrderRuleSettings(token)
      .then(s => { if (live) take(s) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('ruleSettings.loadFailed')) })
    return () => { live = false }
  }, [token, t])

  const changed = saved !== null && walkIn.trim() !== saved.walk_in_name

  async function save() {
    setBusy(true)
    setError('')
    setDone(false)
    try {
      take(await updateOrderRuleSettings(token, { walk_in_name: walkIn.trim() }))
      setDone(true)
    } catch (e) {
      setError(apiErrorText(e) ?? t('ruleSettings.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section aria-labelledby="order-rule-settings-title" className="space-y-3 rounded-xl border border-line bg-surface p-4">
      <h3 id="order-rule-settings-title" className="text-xs font-semibold text-ink">{t('ruleSettings.title')}</h3>
      <p className="text-2xs text-ink-4">{t('ruleSettings.help')}</p>
      {saved && (
        <>
          <div>
            <label htmlFor="order-rule-walk-in" className={label}>{t('ruleSettings.walkIn')}</label>
            <input id="order-rule-walk-in" maxLength={100} value={walkIn} placeholder={t('ruleSettings.walkInStandard')}
              onChange={e => { setWalkIn(e.target.value); setDone(false) }} className={`${field} w-full max-w-sm`} />
            <p className="mt-1 text-2xs text-ink-4">{t('ruleSettings.walkInHelp')}</p>
          </div>
          <div>
            <span className={label}>{t('ruleSettings.accounts')}</span>
            <p className="text-2xs text-ink-4">
              {t('ruleSettings.accountsHelp')}{' '}
              <Link to={PAYMENT_METHODS_PATH} className="font-medium text-accent hover:underline">{t('ruleSettings.accountsLink')}</Link>
            </p>
          </div>
        </>
      )}
      {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
      {saved && (
        <div className="flex items-center justify-end gap-2">
          {done && <span role="status" className="text-2xs text-ink-4">{t('ruleSettings.saved')}</span>}
          <button type="button" onClick={() => { save() }} disabled={busy || !changed}
            className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-2xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {busy ? t('saving') : t('ruleSettings.save')}
          </button>
        </div>
      )}
    </section>
  )
}
