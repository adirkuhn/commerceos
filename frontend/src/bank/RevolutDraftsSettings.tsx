import { useEffect, useState } from 'react'
import { Send } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { getRevolutPayOptions, listAccounts, setRevolutDrafts } from './api'
import type { BankAccount, BankConnectionSettings } from './types'

const field = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs text-ink-4 caps-label mb-1.5'
const secondary = 'px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50'

// RevolutDraftsSettings: whether suppliers can be paid through Revolut
// payment drafts, and which account read through Revolut pays unless
// another is chosen. A draft is approved and sent in Revolut itself.
export function RevolutDraftsSettings({ token, saved, busy, onSaved }: {
  token: string
  saved: BankConnectionSettings
  busy: boolean
  onSaved: (s: BankConnectionSettings) => void
}) {
  const { t } = useTranslation('bank')
  const [offered, setOffered] = useState(saved.revolut_drafts)
  const [accountId, setAccountId] = useState(saved.revolut_drafts_account_id)
  const [accounts, setAccounts] = useState<BankAccount[]>([])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    Promise.all([getRevolutPayOptions(token), listAccounts(token)])
      .then(([o, list]) => { if (live) setAccounts(list.filter(a => o.account_ids.includes(a.id))) })
      .catch(() => { if (live) setAccounts([]) })
    return () => { live = false }
  }, [token])

  useEffect(() => {
    setOffered(saved.revolut_drafts)
    setAccountId(saved.revolut_drafts_account_id)
  }, [saved.revolut_drafts, saved.revolut_drafts_account_id])

  async function save() {
    setSaving(true)
    setError('')
    try {
      onSaved(await setRevolutDrafts(token, offered, accountId))
    } catch (e) {
      setError(apiErrorText(e) ?? t('settings.failed'))
    } finally {
      setSaving(false)
    }
  }

  const dirty = offered !== saved.revolut_drafts || accountId !== saved.revolut_drafts_account_id
  return (
    <section className="border-t border-line pt-4 space-y-3" aria-labelledby="bank-settings-drafts">
      <div>
        <h3 id="bank-settings-drafts" className="flex items-center gap-1.5 text-xs font-semibold text-ink"><Send size={13} aria-hidden /> {t('settings.draftsTitle')}</h3>
        <p className="text-xs text-ink-4 mt-1">{t('settings.draftsIntro')}</p>
      </div>
      <label className="flex items-center gap-2 text-xs text-ink-2 cursor-pointer">
        <input type="checkbox" checked={offered} onChange={e => setOffered(e.target.checked)} className="rounded accent-accent-solid w-3.5 h-3.5" />
        {t('settings.draftsOffered')}
      </label>
      <div>
        <label htmlFor="bank-settings-drafts-account" className={label}>{t('settings.draftsAccount')}</label>
        <select id="bank-settings-drafts-account" value={accountId} onChange={e => setAccountId(e.target.value)} className={field}>
          <option value="">{t('settings.draftsAccountNone')}</option>
          {accounts.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
        </select>
        {accounts.length === 0 && <p className="text-2xs text-ink-4 mt-1">{t('settings.draftsNoAccount')}</p>}
      </div>
      <p className="text-2xs text-ink-4">{t('settings.draftsPermissions')}</p>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      <button type="button" onClick={() => { void save() }} disabled={busy || saving || !dirty} className={secondary}>
        {saving ? t('settings.draftsSaving') : t('settings.draftsSave')}
      </button>
    </section>
  )
}
