import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { apiErrorText } from '../../api/apiErrorText'
import { secondary } from '../../bank/ui'
import { setUpAssetAccounts } from '../../fixedassets/api'
import { AccountSelect } from '../../journal/AccountSelect'
import { assignLedgerRole } from '../../journal/api'
import { LEDGER_ROLE_GROUPS, type LedgerRoleStatus, type LedgerRoleGroup } from '../../journal/types'
import { PROFIT_AND_LOSS_TYPES, type LedgerAccount } from '../types'

// The uses the books rely on, by group: the account each has, or that it
// is missing and what then cannot be booked. An owner or admin gives a
// use to another free account of the right kind, as long as the account
// that has it has no entries made by hand or brought in; documents posted
// on it are then booked again on the new account.
export function LedgerRolesPanel({ token, accounts, roles, canEdit, onChanged }: {
  token: string
  accounts: LedgerAccount[]
  roles: LedgerRoleStatus[]
  canEdit: boolean
  /** The chart's uses changed: reload accounts and roles. */
  onChanged: () => void
}) {
  const { t } = useTranslation('settings')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function run(fn: () => Promise<unknown>) {
    setBusy(true)
    setError('')
    try {
      await fn()
      onChanged()
    } catch (e) {
      setError(apiErrorText(e) ?? t('bookkeeping.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  const missing = roles.filter(r => !r.account).length
  return (
    <section aria-labelledby="bk-roles-title" className="space-y-4 border-t border-line pt-6" data-testid="ledger-roles">
      <div>
        <h3 id="bk-roles-title" className="text-base font-semibold text-ink">{t('bookkeeping.rolesTitle')}</h3>
        <p className="mt-1 text-sm text-ink-3">{t('bookkeeping.rolesIntro')}</p>
        {missing > 0 && <p className="mt-1 text-sm text-warning">{t('bookkeeping.rolesMissing', { count: missing })}</p>}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {LEDGER_ROLE_GROUPS.map(group => {
        const list = roles.filter(r => r.group === group)
        if (list.length === 0) return null
        return (
          <div key={group} className="rounded-xl border border-line bg-raised">
            <div className="flex flex-wrap items-center gap-2 border-b border-line px-3 py-2">
              <h4 className="mr-auto text-xs font-semibold text-ink">{t(`bookkeeping.group.${group}`)}</h4>
              <GroupAction group={group} list={list} canEdit={canEdit} busy={busy} onAddAssets={() => run(() => setUpAssetAccounts(token, {}))} />
            </div>
            <ul className="divide-y divide-line">
              {list.map(r => (
                <RoleRow key={r.role} role={r} accounts={accounts} canEdit={canEdit} busy={busy}
                  onAssign={id => run(() => assignLedgerRole(token, r.role, id))} />
              ))}
            </ul>
          </div>
        )
      })}
    </section>
  )
}

function GroupAction({ group, list, canEdit, busy, onAddAssets }: {
  group: LedgerRoleGroup
  list: LedgerRoleStatus[]
  canEdit: boolean
  busy: boolean
  onAddAssets: () => void
}) {
  const { t } = useTranslation('settings')
  if (list.every(r => r.account)) return null
  if (group === 'assets' && canEdit) {
    return <button type="button" className={secondary} disabled={busy} onClick={onAddAssets}>{t('bookkeeping.addAssetAccounts')}</button>
  }
  if (group === 'stock') return <span className="text-2xs text-ink-4">{t('bookkeeping.stockAccountsHint')}</span>
  return null
}

function RoleRow({ role, accounts, canEdit, busy, onAssign }: {
  role: LedgerRoleStatus
  accounts: LedgerAccount[]
  canEdit: boolean
  busy: boolean
  onAssign: (accountId: string) => void
}) {
  const { t } = useTranslation('settings')
  const [pick, setPick] = useState('')
  // Free accounts of the kind the use takes, and the one it has.
  const options = accounts.filter(a => PROFIT_AND_LOSS_TYPES.includes(a.type) === role.profit_and_loss && (!a.role || a.role === role.role))
  const name = t(`bookkeeping.role.${role.role}`)
  return (
    <li className="grid gap-2 px-3 py-2.5 sm:grid-cols-[1fr_minmax(0,16rem)] sm:items-center" data-testid={`ledger-role-${role.role}`}>
      <div className="min-w-0">
        <p className="text-sm text-ink">{name}</p>
        <p className={clsx('text-2xs', role.account ? 'text-ink-4' : 'text-warning')}>
          {role.account ? `${role.account.code} ${role.account.name}` : t('bookkeeping.missing')} · {t(`bookkeeping.roleFor.${role.role}`)}
        </p>
        {canEdit && role.rebooks && <p className="text-2xs text-ink-4">{t('bookkeeping.rebooks')}</p>}
      </div>
      {canEdit && !role.in_use ? (
        <div className="flex items-center gap-2">
          <AccountSelect id={`ledger-role-${role.role}-pick`} label={t('bookkeeping.pickFor', { role: name })} accounts={options}
            value={pick || role.account?.id || ''} disabled={busy} onChange={setPick} placeholder={t('bookkeeping.pickAccount')} />
          {pick && pick !== role.account?.id && (
            <button type="button" className={secondary} disabled={busy} onClick={() => { onAssign(pick); setPick('') }}>{t('bookkeeping.use')}</button>
          )}
        </div>
      ) : (
        <p className="text-2xs text-ink-4">{role.in_use ? t('bookkeeping.inUse') : ''}</p>
      )}
    </li>
  )
}
