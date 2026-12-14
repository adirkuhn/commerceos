import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { listAccounts } from '../bank/api'
import type { BankAccount } from '../bank/types'
import { getOrderRuleOptions, getOrderRuleSettings, updateOrderRuleSettings, type OrderRuleSettings as Settings } from './orderRulesApi'

const label = 'block text-2xs font-medium text-ink-4 mb-1'
const field = 'px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'

interface Method { code: string; title: string }

// accountsOf keys the accounts of saved settings by payment method, in
// lower case: a method matches whatever its case.
const accountsOf = (s: Settings) => Object.fromEntries(s.payment_accounts.map(a => [a.payment_method.toLowerCase(), a.account_id]))

// The shop's settings for every order -> invoice rule, whatever its
// workflow: who an invoice for a sale without a customer (a till sale) is
// addressed to, and the account each payment method is paid into, where
// a rule that records the payment books it. Saved on its own.
export function OrderRuleSettings({ token }: { token: string }) {
  const { t } = useTranslation('workflows')
  const [saved, setSaved] = useState<Settings | null>(null)
  const [walkIn, setWalkIn] = useState('')
  const [accountOf, setAccountOf] = useState<Record<string, string>>({})
  const [methods, setMethods] = useState<Method[]>([])
  const [accounts, setAccounts] = useState<BankAccount[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState(false)

  const take = (s: Settings) => {
    setSaved(s)
    setWalkIn(s.walk_in_name)
    setAccountOf(accountsOf(s))
  }

  useEffect(() => {
    let live = true
    Promise.all([getOrderRuleSettings(token), getOrderRuleOptions(token), listAccounts(token)])
      .then(([s, o, list]) => {
        if (!live) return
        take(s)
        // Every method orders carry, and any set before that no order carries now.
        const known = new Set(o.payment_methods.map(m => m.code.toLowerCase()))
        setMethods([...o.payment_methods, ...s.payment_accounts.filter(a => !known.has(a.payment_method.toLowerCase())).map(a => ({ code: a.payment_method, title: '' }))])
        setAccounts(list.filter(a => a.active || s.payment_accounts.some(p => p.account_id === a.id)))
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('ruleSettings.loadFailed')) })
    return () => { live = false }
  }, [token, t])

  const settings = (name: string, of: Record<string, string>): Settings => ({
    walk_in_name: name.trim(),
    payment_accounts: methods.filter(m => of[m.code.toLowerCase()]).map(m => ({ payment_method: m.code, account_id: of[m.code.toLowerCase()] })),
  })
  const next = () => settings(walkIn, accountOf)
  const changed = saved !== null && JSON.stringify(next()) !== JSON.stringify(settings(saved.walk_in_name, accountsOf(saved)))

  async function save() {
    setBusy(true)
    setError('')
    setDone(false)
    try {
      take(await updateOrderRuleSettings(token, next()))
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
            <p className="mb-2 text-2xs text-ink-4">{t('ruleSettings.accountsHelp')}</p>
            {methods.length === 0 && <p className="text-2xs text-ink-4">{t('orderRules.noPaymentMethods')}</p>}
            {methods.length > 0 && accounts.length === 0 && <p className="text-2xs text-ink-4">{t('ruleSettings.noAccounts')}</p>}
            {methods.length > 0 && accounts.length > 0 && (
              <ul className="space-y-1.5">
                {methods.map((m, i) => (
                  <li key={m.code} className="flex flex-wrap items-center gap-3">
                    <label htmlFor={`order-rule-account-${i}`} className="min-w-40 text-xs text-ink-2">{m.title || m.code}</label>
                    <select id={`order-rule-account-${i}`} value={accountOf[m.code.toLowerCase()] ?? ''} className={field}
                      onChange={e => { setAccountOf(a => ({ ...a, [m.code.toLowerCase()]: e.target.value })); setDone(false) }}>
                      <option value="">{t('ruleSettings.noAccount')}</option>
                      {accounts.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
                    </select>
                  </li>
                ))}
              </ul>
            )}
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
