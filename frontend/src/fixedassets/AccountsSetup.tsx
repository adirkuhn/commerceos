import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { label, primary } from '../bank/ui'
import type { LedgerAccount } from '../bookkeeping/types'
import { AccountSelect } from '../journal/AccountSelect'
import { ASSET_ROLES, setUpAssetAccounts, type AssetAccounts, type AssetRole } from './api'

// AccountsSetup lists the fixed asset accounts, and -- while some are
// missing -- lets an owner or admin pick existing ones or add the
// standard accounts.
export function AccountsSetup({ token, accounts, setup, canEdit, onDone }: {
  token: string
  accounts: LedgerAccount[]
  setup: AssetAccounts
  canEdit: boolean
  onDone: (a: AssetAccounts) => void
}) {
  const { t } = useTranslation('journal')
  const [picks, setPicks] = useState<Partial<Record<AssetRole, string>>>(() =>
    Object.fromEntries(setup.accounts.filter(a => a.account_id).map(a => [a.role, a.account_id as string])))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function save() {
    setBusy(true)
    setError('')
    try {
      onDone(await setUpAssetAccounts(token, Object.fromEntries(Object.entries(picks).filter(([, id]) => id))))
    } catch (e) {
      setError(apiErrorText(e) ?? t('assets.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  if (setup.complete) {
    return (
      <details className="text-xs" data-testid="asset-accounts">
        <summary className="cursor-pointer text-ink-3">{t('assets.accounts.title')}</summary>
        <dl className="mt-2 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
          {setup.accounts.map(a => (
            <div key={a.role} className="contents">
              <dt className="text-ink-4">{t(`assets.accounts.role.${a.role}`)}</dt>
              <dd className="text-ink">{a.code} {a.name}</dd>
            </div>
          ))}
        </dl>
      </details>
    )
  }
  return (
    <section className="rounded-lg border border-line p-4 space-y-3" data-testid="asset-accounts-setup">
      <h2 className="text-sm font-semibold text-ink">{t('assets.accounts.setUpTitle')}</h2>
      <p className="text-xs text-ink-3">{t('assets.accounts.intro')}</p>
      {canEdit ? (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            {ASSET_ROLES.map(role => (
              <div key={role}>
                <span className={label}>{t(`assets.accounts.role.${role}`)}</span>
                <AccountSelect id={`asset-role-${role}`} label={t(`assets.accounts.role.${role}`)} accounts={accounts}
                  value={picks[role] ?? ''} onChange={id => setPicks(p => ({ ...p, [role]: id }))} placeholder={t('assets.accounts.standard')} />
              </div>
            ))}
          </div>
          <button type="button" className={primary} disabled={busy} onClick={() => void save()}>
            {busy ? t('assets.saving') : t('assets.accounts.setUp')}
          </button>
        </>
      ) : <p className="text-xs text-ink-3">{t('assets.accounts.readOnly')}</p>}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
    </section>
  )
}
