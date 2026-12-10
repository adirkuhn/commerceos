import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import {
  archiveLedgerAccount, createLedgerAccount, deleteLedgerAccount, restoreLedgerAccount, updateLedgerAccount,
  type LedgerAccountInput,
} from './api'
import { LEDGER_TYPES, type LedgerAccount, type LedgerAccountType } from './types'

const field = 'w-full rounded-md border border-transparent bg-transparent px-2 py-1 text-sm text-ink hover:border-line focus:border-line focus:bg-raised disabled:hover:border-transparent'
const action = 'rounded-md px-2 py-1 text-xs font-medium text-ink-3 hover:bg-hover hover:text-ink disabled:opacity-50'

// Settings > Chart of accounts, for owners and admins: number and name
// save as they are left; the type only while the account has no entries;
// an unused account can be deleted, a used one archived.
export function ChartEditor({ accounts, onChange }: {
  accounts: LedgerAccount[]
  onChange: (accounts: LedgerAccount[]) => void
}) {
  const { t } = useTranslation('settings')
  const { token } = useAuth()
  const { confirm, confirmDialog } = useConfirm()
  const [showArchived, setShowArchived] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')

  const replace = (a: LedgerAccount, usage = accounts.find(x => x.id === a.id)?.usage) =>
    onChange(accounts.map(x => x.id === a.id ? { ...a, usage } : x))

  const run = async (id: string, f: () => Promise<void>, fallback: 'chart.saveFailed' | 'chart.deleteFailed' | 'chart.addFailed') => {
    setBusy(id)
    setError('')
    try {
      await f()
    } catch (e) {
      setError(apiErrorText(e) ?? t(fallback))
    } finally {
      setBusy('')
    }
  }

  const save = (a: LedgerAccount, patch: Partial<LedgerAccountInput>) =>
    run(a.id, async () => replace(await updateLedgerAccount(token ?? '', a.id, patch)), 'chart.saveFailed')

  const archive = (a: LedgerAccount) =>
    run(a.id, async () => replace(await archiveLedgerAccount(token ?? '', a.id)), 'chart.saveFailed')
  const restore = (a: LedgerAccount) =>
    run(a.id, async () => replace(await restoreLedgerAccount(token ?? '', a.id)), 'chart.saveFailed')
  const remove = async (a: LedgerAccount) => {
    const ok = await confirm({
      title: t('chart.deleteTitle', { name: `${a.code} ${a.name}` }),
      message: t('chart.deleteMessage'),
      confirmLabel: t('chart.delete'),
      destructive: true,
    })
    if (!ok) return
    await run(a.id, async () => {
      await deleteLedgerAccount(token ?? '', a.id)
      onChange(accounts.filter(x => x.id !== a.id))
    }, 'chart.deleteFailed')
  }

  const archivedCount = accounts.filter(a => a.archived).length
  const shown = showArchived ? accounts : accounts.filter(a => !a.archived)

  return (
    <div className="space-y-6">
      {confirmDialog}
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {archivedCount > 0 && (
        <label className="flex items-center gap-2 text-sm text-ink-3">
          <input type="checkbox" checked={showArchived} onChange={e => setShowArchived(e.target.checked)} />
          {t('chart.showArchived', { count: archivedCount })}
        </label>
      )}
      {LEDGER_TYPES.map(type => {
        const rows = shown.filter(a => a.type === type)
        if (rows.length === 0) return null
        const caption = t(`chart.type.${type}`)
        return (
          <table key={type} aria-label={caption} className="w-full text-sm bg-raised rounded-xl border border-line overflow-hidden">
            <caption className="text-left text-xs font-semibold caps-label text-ink-4 pb-2">{caption}</caption>
            <thead className="sr-only">
              <tr>
                <th scope="col">{t('chart.code')}</th>
                <th scope="col">{t('chart.name')}</th>
                <th scope="col">{t('chart.typeLabel')}</th>
                <th scope="col">{t('chart.usedFor')}</th>
                <th scope="col">{t('chart.actions')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {rows.map(a => (
                <AccountRow key={`${a.id}-${a.code}-${a.name}-${a.type}`} account={a} busy={busy === a.id}
                  onSave={patch => save(a, patch)} onArchive={() => archive(a)} onRestore={() => restore(a)} onDelete={() => remove(a)} />
              ))}
            </tbody>
          </table>
        )
      })}
      <NewAccountForm onAdd={async input => {
        let added = false
        await run('new', async () => {
          const a = await createLedgerAccount(token ?? '', input)
          onChange([...accounts, { ...a, usage: { booked: false, used: false } }])
          added = true
        }, 'chart.addFailed')
        return added
      }} busy={busy === 'new'} />
    </div>
  )
}

function AccountRow({ account: a, busy, onSave, onArchive, onRestore, onDelete }: {
  account: LedgerAccount
  busy: boolean
  onSave: (patch: Partial<LedgerAccountInput>) => void
  onArchive: () => void
  onRestore: () => void
  onDelete: () => void
}) {
  const { t } = useTranslation('settings')
  const [code, setCode] = useState(a.code)
  const [name, setName] = useState(a.name)
  const booked = a.usage?.booked ?? true
  const used = a.usage?.used ?? true
  const label = `${a.code} ${a.name}`

  const leave = (value: string, current: string, key: 'code' | 'name', reset: (v: string) => void) => {
    const v = value.trim()
    if (v === current) return
    if (v === '') {
      reset(current)
      return
    }
    onSave({ [key]: v })
  }

  return (
    <tr className={a.archived ? 'opacity-60' : undefined}>
      <td className="px-2 py-1.5 w-28">
        <input aria-label={t('chart.codeOf', { name: label })} value={code} disabled={busy} maxLength={20}
          onChange={e => setCode(e.target.value)} onBlur={() => leave(code, a.code, 'code', setCode)}
          className={`${field} tabular-nums text-ink-3`} />
      </td>
      <td className="px-2 py-1.5">
        <input aria-label={t('chart.nameOf', { name: label })} value={name} disabled={busy} maxLength={200}
          onChange={e => setName(e.target.value)} onBlur={() => leave(name, a.name, 'name', setName)}
          className={field} />
      </td>
      <td className="px-2 py-1.5 w-44">
        <select aria-label={t('chart.typeOf', { name: label })} value={a.type} disabled={busy || booked}
          title={booked ? t('chart.typeBooked') : undefined}
          onChange={e => onSave({ type: e.target.value as LedgerAccountType })} className={`${field} text-ink-3`}>
          {LEDGER_TYPES.map(type => <option key={type} value={type}>{t(`chart.type.${type}`)}</option>)}
        </select>
      </td>
      <td className="px-2 py-1.5 w-44 text-right">
        {a.role && <span className="inline-block rounded-full bg-accent/10 text-accent text-2xs font-medium px-2 py-0.5">{t(`chart.role.${a.role}`)}</span>}
        {a.archived && <span className="inline-block rounded-full bg-hover text-ink-3 text-2xs font-medium px-2 py-0.5">{t('chart.archived')}</span>}
      </td>
      <td className="px-2 py-1.5 w-24 text-right">
        {a.role
          ? <span className="sr-only">{t('chart.roleKept')}</span>
          : a.archived
            ? <button type="button" disabled={busy} onClick={onRestore} className={action} aria-label={t('chart.restoreOf', { name: label })}>{t('chart.restore')}</button>
            : used
              ? <button type="button" disabled={busy} onClick={onArchive} className={action} title={t('chart.archiveHint')} aria-label={t('chart.archiveOf', { name: label })}>{t('chart.archive')}</button>
              : <button type="button" disabled={busy} onClick={onDelete} className={`${action} hover:text-danger`} aria-label={t('chart.deleteOf', { name: label })}>{t('chart.delete')}</button>}
      </td>
    </tr>
  )
}

function NewAccountForm({ onAdd, busy }: { onAdd: (input: LedgerAccountInput) => Promise<boolean>; busy: boolean }) {
  const { t } = useTranslation('settings')
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const [type, setType] = useState<LedgerAccountType>('expenses')
  const input = 'rounded-md border border-line bg-raised px-2 py-1 text-sm text-ink'

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!code.trim() || !name.trim()) return
    if (await onAdd({ code: code.trim(), name: name.trim(), type })) {
      setCode('')
      setName('')
    }
  }

  return (
    <form onSubmit={submit} aria-label={t('chart.addTitle')} className="rounded-xl border border-line bg-raised p-3 space-y-2">
      <h3 className="text-xs font-semibold caps-label text-ink-4">{t('chart.addTitle')}</h3>
      <div className="flex flex-wrap items-end gap-2">
        <label className="text-xs text-ink-3">{t('chart.code')}
          <input value={code} onChange={e => setCode(e.target.value)} maxLength={20} className={`${input} block w-24 tabular-nums`} />
        </label>
        <label className="text-xs text-ink-3 flex-1 min-w-40">{t('chart.name')}
          <input value={name} onChange={e => setName(e.target.value)} maxLength={200} className={`${input} block w-full`} />
        </label>
        <label className="text-xs text-ink-3">{t('chart.typeLabel')}
          <select value={type} onChange={e => setType(e.target.value as LedgerAccountType)} className={`${input} block`}>
            {LEDGER_TYPES.map(x => <option key={x} value={x}>{t(`chart.type.${x}`)}</option>)}
          </select>
        </label>
        <button type="submit" disabled={busy || !code.trim() || !name.trim()}
          className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-sm font-medium hover:bg-accent-solid-hover disabled:opacity-50">
          {busy ? t('chart.adding') : t('chart.add')}
        </button>
      </div>
    </form>
  )
}
