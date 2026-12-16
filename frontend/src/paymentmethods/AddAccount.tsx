import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { createAccount } from '../bank/api'
import { useShopCurrency } from '../fx/hooks/useShopCurrency'
import { PROVIDERS, type Provider } from '../bank/types'

const field = 'px-2 py-1 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus disabled:opacity-60'

// Adds a payment provider account from a method's row ("+ Add account"),
// in the shop's currency, and hands it back for the method to be paid into.
export function AddAccount({ suggestedName, onCreated, onCancel }: {
  suggestedName: string
  onCreated: (accountId: string) => void
  onCancel: () => void
}) {
  const { t } = useTranslation(['paymentmethods', 'bank'])
  const { token } = useAuth()
  const currency = useShopCurrency(token ?? '')
  const [name, setName] = useState(suggestedName)
  const [provider, setProvider] = useState<Provider>('other')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim() || !currency) return
    setBusy(true)
    setError('')
    try {
      const a = await createAccount(token ?? '', {
        name: name.trim(), kind: 'payment_provider', provider, iban: '', currency, active: true, opening_balance_minor: 0, opening_date: null,
      })
      onCreated(a.id)
    } catch (err) {
      setError(apiErrorText(err) ?? t('saveFailed'))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={create} aria-label={t('addAccount.title')} className="flex w-full flex-wrap items-center gap-2 rounded-lg bg-sunken px-3 py-2">
      <input autoFocus required maxLength={100} value={name} onChange={e => setName(e.target.value)} aria-label={t('addAccount.name')}
        placeholder={t('addAccount.name')} disabled={busy} className={`${field} w-48`} />
      <select aria-label={t('addAccount.provider')} value={provider} disabled={busy} onChange={e => setProvider(e.target.value as Provider)} className={field}>
        {PROVIDERS.map(p => <option key={p} value={p}>{t(`bank:provider.${p}`)}</option>)}
      </select>
      <button type="submit" disabled={busy || !currency || !name.trim()}
        className="px-3 py-1 rounded-lg bg-accent-solid text-on-accent text-2xs font-semibold hover:opacity-90 disabled:opacity-50">
        {t('addAccount.create')}
      </button>
      <button type="button" onClick={onCancel} disabled={busy} className="text-2xs font-medium text-ink-3 hover:text-ink">{t('addAccount.cancel')}</button>
      {error && <p role="alert" className="w-full text-2xs text-danger">{error}</p>}
    </form>
  )
}
