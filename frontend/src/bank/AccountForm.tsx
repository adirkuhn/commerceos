import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../components/common/Dialog'
import { apiErrorText } from '../api/apiErrorText'
import { parseMinor } from '../invoices/numbers'
import { createAccount, updateAccount } from './api'
import { ACCOUNT_KINDS, PROVIDERS, type AccountKind, type BankAccount, type Provider } from './types'
import { amountText, backdrop, input, label, overlay, panel, primary, secondary } from './ui'

// Adds a financial account, or changes one. Kind and currency are fixed
// once the account has transactions.
export function AccountForm({ token, account, defaultCurrency, onSaved, onClose }: {
  token: string
  account?: BankAccount
  defaultCurrency: string
  onSaved: (a: BankAccount) => void
  onClose: () => void
}) {
  const { t } = useTranslation('bank')
  const [name, setName] = useState(account?.name ?? '')
  const [kind, setKind] = useState<AccountKind>(account?.kind ?? 'bank')
  const [provider, setProvider] = useState<Provider>(account?.provider || 'stripe')
  const [iban, setIban] = useState(account?.iban ?? '')
  const [currency, setCurrency] = useState(account?.currency ?? defaultCurrency)
  const [active, setActive] = useState(account?.active ?? true)
  const [opening, setOpening] = useState(account ? amountText(account.opening_balance_minor) : '')
  const [negative, setNegative] = useState((account?.opening_balance_minor ?? 0) < 0)
  const [openingDate, setOpeningDate] = useState(account?.opening_date ?? '')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const locked = (account?.transactions ?? 0) > 0

  async function submit(e: FormEvent) {
    e.preventDefault()
    const minor = opening.trim() === '' ? 0 : parseMinor(opening)
    if (minor === null || minor < 0) {
      setError(t('form.amountInvalid'))
      return
    }
    const body = {
      name, kind, provider: kind === 'payment_provider' ? provider : '' as Provider, iban: kind === 'bank' ? iban : '',
      currency, active, opening_balance_minor: negative ? -minor : minor, opening_date: openingDate || null,
    }
    setSaving(true)
    setError('')
    try {
      onSaved(account ? await updateAccount(token, account.id, body) : await createAccount(token, body))
    } catch (err) {
      setError(apiErrorText(err) ?? '')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving}>
      <div className={backdrop} onClick={onClose} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{account ? t('form.editTitle') : t('form.newTitle')}</h3>
        <div>
          <label htmlFor="acc-name" className={label}>{t('form.name')}</label>
          <input id="acc-name" autoFocus required maxLength={80} value={name} onChange={e => setName(e.target.value)} className={input} />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <div>
            <label htmlFor="acc-kind" className={label}>{t('form.kind')}</label>
            <select id="acc-kind" value={kind} disabled={locked} onChange={e => setKind(e.target.value as AccountKind)} className={input}>
              {ACCOUNT_KINDS.map(k => <option key={k} value={k}>{t(`kind.${k}`)}</option>)}
            </select>
          </div>
          <div>
            <label htmlFor="acc-currency" className={label}>{t('form.currency')}</label>
            <input id="acc-currency" required maxLength={3} value={currency} disabled={locked}
              onChange={e => setCurrency(e.target.value.toUpperCase())} className={input} />
          </div>
        </div>
        {kind === 'bank' && (
          <div>
            <label htmlFor="acc-iban" className={label}>{t('form.iban')}</label>
            <input id="acc-iban" value={iban} onChange={e => setIban(e.target.value)} className={`${input} font-mono`} autoComplete="off" />
          </div>
        )}
        {kind === 'payment_provider' && (
          <div>
            <label htmlFor="acc-provider" className={label}>{t('form.provider')}</label>
            <select id="acc-provider" value={provider} onChange={e => setProvider(e.target.value as Provider)} className={input}>
              {PROVIDERS.map(p => <option key={p} value={p}>{t(`provider.${p}`)}</option>)}
            </select>
          </div>
        )}
        <div className="grid grid-cols-[auto_1fr_1fr] gap-3 items-end">
          <div>
            <label htmlFor="acc-sign" className={label}>{t('tx.direction')}</label>
            <select id="acc-sign" value={negative ? '-' : '+'} onChange={e => setNegative(e.target.value === '-')} className={input}>
              <option value="+">+</option>
              <option value="-">−</option>
            </select>
          </div>
          <div>
            <label htmlFor="acc-opening" className={label}>{t('form.openingBalance')}</label>
            <input id="acc-opening" inputMode="decimal" placeholder="0.00" value={opening} onChange={e => setOpening(e.target.value)} className={input} />
          </div>
          <div>
            <label htmlFor="acc-opening-date" className={label}>{t('form.openingDate')}</label>
            <input id="acc-opening-date" type="date" value={openingDate} onChange={e => setOpeningDate(e.target.value)} className={input} />
          </div>
        </div>
        <p className="text-2xs text-ink-4">{locked ? t('form.lockedHint') : t('form.openingHint')}</p>
        {account && (
          <label className="flex items-center gap-2 text-xs text-ink-2">
            <input type="checkbox" checked={active} onChange={e => setActive(e.target.checked)} /> {t('form.active')}
          </label>
        )}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('form.cancel')}</button>
          <button type="submit" disabled={saving} className={primary}>{t('form.save')}</button>
        </div>
      </form>
    </Dialog>
  )
}
