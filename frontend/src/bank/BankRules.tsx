import { useEffect, useState, type FormEvent } from 'react'
import { ArrowLeft, Pencil, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { listLedgerAccounts } from '../bookkeeping/api'
import { offered, type LedgerAccount } from '../bookkeeping/types'
import { parseMinor } from '../invoices/numbers'
import { createRule, deleteRule, listAccounts, listRules, updateRule } from './api'
import type { BankAccount, BankRule, BankRuleInput, RuleDirection } from './types'
import { amountText, backdrop, input, label, overlay, panel, primary, secondary } from './ui'

const EMPTY: BankRuleInput = {
  name: '', active: true, direction: '', counterparty_contains: '', counterparty_iban: '', description_contains: '',
  min_amount_minor: null, max_amount_minor: null, ledger_account_id: null, counter_account_id: null, auto: false, position: null,
}

// Bank rules (/bank/rules): the shop's own rules. A transaction that fits
// a rule's conditions is suggested for its category or account, or booked
// there by itself when the rule says so. Rules are tried top to bottom.
export function BankRules({ token, onBack }: { token: string; onBack: () => void }) {
  const { t } = useTranslation('bank')
  const { confirm, confirmDialog } = useConfirm()
  const [rules, setRules] = useState<BankRule[] | null>(null)
  const [ledger, setLedger] = useState<LedgerAccount[]>([])
  const [accounts, setAccounts] = useState<BankAccount[]>([])
  const [editing, setEditing] = useState<BankRule | 'new' | null>(null)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)

  useEffect(() => {
    let live = true
    listRules(token).then(r => { if (live) setRules(r) }).catch(e => { if (live) setError(apiErrorText(e) ?? t('rules.loadFailed')) })
    return () => { live = false }
  }, [token, reload, t])

  useEffect(() => {
    listLedgerAccounts(token).then(setLedger).catch(() => setLedger([]))
    listAccounts(token).then(setAccounts).catch(() => setAccounts([]))
  }, [token])

  const target = (r: BankRule) => r.counter_account_id
    ? t('match.transferWith', { name: accounts.find(a => a.id === r.counter_account_id)?.name ?? '—' })
    : (() => { const a = ledger.find(l => l.id === r.ledger_account_id); return a ? `${a.code} ${a.name}` : '—' })()

  async function remove(r: BankRule) {
    if (!(await confirm({ title: t('rules.confirmDelete', { name: r.name }), confirmLabel: t('rules.delete'), destructive: true }))) return
    try {
      await deleteRule(token, r.id)
      setReload(n => n + 1)
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  return (
    <div className="flex flex-col h-full overflow-auto">
      {confirmDialog}
      {editing && (
        <RuleForm token={token} rule={editing === 'new' ? undefined : editing} ledger={ledger} accounts={accounts}
          onClose={() => setEditing(null)} onSaved={() => { setEditing(null); setReload(n => n + 1) }} />
      )}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
          <ArrowLeft size={13} /> {t('account.back')}
        </button>
        <div className="min-w-0">
          <h1 className="text-sm font-semibold text-ink">{t('rules.heading')}</h1>
          <p className="text-xs text-ink-4">{t('rules.intro')}</p>
        </div>
        <button type="button" onClick={() => setEditing('new')} className={`${primary} ml-auto`}><Plus size={13} /> {t('rules.add')}</button>
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {rules && rules.length === 0 && <p className="px-5 py-8 text-center text-xs text-ink-3">{t('rules.empty')}</p>}
      <ul className="divide-y divide-line/60">
        {(rules ?? []).map(r => (
          <li key={r.id} className="flex items-center gap-3 px-5 py-2.5 text-xs">
            <div className="min-w-0 flex-1">
              <p className="text-ink font-medium">{r.name}{!r.active && <span className="ml-2 text-ink-4 font-normal">{t('rules.off')}</span>}</p>
              <p className="text-ink-4 truncate">{describe(r, (k, o) => String(t(k as never, o as never)))} → {target(r)}</p>
            </div>
            <span className={r.auto ? 'text-accent' : 'text-ink-4'}>{r.auto ? t('rules.autoOn') : t('rules.suggestOnly')}</span>
            <button type="button" onClick={() => setEditing(r)} aria-label={t('rules.edit', { name: r.name })} className="p-1 text-ink-4 hover:text-ink"><Pencil size={12} /></button>
            <button type="button" onClick={() => { void remove(r) }} aria-label={t('rules.delete')} className="p-1 text-ink-4 hover:text-danger"><Trash2 size={12} /></button>
          </li>
        ))}
      </ul>
    </div>
  )
}

function describe(r: BankRule, t: (k: string, o?: Record<string, unknown>) => string): string {
  const parts: string[] = []
  if (r.direction) parts.push(t(`rules.dir.${r.direction}`))
  if (r.counterparty_contains) parts.push(t('rules.whenParty', { text: r.counterparty_contains }))
  if (r.counterparty_iban) parts.push(r.counterparty_iban)
  if (r.description_contains) parts.push(t('rules.whenText', { text: r.description_contains }))
  if (r.min_amount_minor !== null || r.max_amount_minor !== null) {
    parts.push(`${r.min_amount_minor !== null ? amountText(r.min_amount_minor) : '0'}–${r.max_amount_minor !== null ? amountText(r.max_amount_minor) : '∞'}`)
  }
  return parts.join(' · ')
}

function RuleForm({ token, rule, ledger, accounts, onClose, onSaved }: {
  token: string
  rule?: BankRule
  ledger: LedgerAccount[]
  accounts: BankAccount[]
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation('bank')
  const [v, setV] = useState<BankRuleInput>(() => rule ? { ...rule } : EMPTY)
  const [min, setMin] = useState(rule?.min_amount_minor != null ? amountText(rule.min_amount_minor) : '')
  const [max, setMax] = useState(rule?.max_amount_minor != null ? amountText(rule.max_amount_minor) : '')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const set = <K extends keyof BankRuleInput>(k: K, val: BankRuleInput[K]) => setV(o => ({ ...o, [k]: val }))
  const amount = (s: string) => { const m = parseMinor(s); return s.trim() === '' || m === null ? null : Math.abs(m) }

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    const body = { ...v, min_amount_minor: amount(min), max_amount_minor: amount(max) }
    try {
      if (rule) await updateRule(token, rule.id, body)
      else await createRule(token, body)
      onSaved()
    } catch (err) {
      setError(apiErrorText(err) ?? t('rules.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className={overlay} role="dialog" aria-modal="true" aria-label={rule ? t('rules.editTitle') : t('rules.addTitle')}>
      <div className={backdrop} onClick={onClose} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h2 className="text-sm font-semibold text-ink">{rule ? t('rules.editTitle') : t('rules.addTitle')}</h2>
        <label className={label}>{t('rules.name')}<input value={v.name} onChange={e => set('name', e.target.value)} className={input} /></label>
        <fieldset className="space-y-2">
          <legend className={label}>{t('rules.when')}</legend>
          <label className={label}>{t('rules.direction')}
            <select value={v.direction} onChange={e => set('direction', e.target.value as RuleDirection)} className={input}>
              <option value="">{t('rules.dir.either')}</option>
              <option value="in">{t('rules.dir.in')}</option>
              <option value="out">{t('rules.dir.out')}</option>
            </select>
          </label>
          <label className={label}>{t('rules.counterpartyContains')}<input value={v.counterparty_contains} onChange={e => set('counterparty_contains', e.target.value)} className={input} /></label>
          <label className={label}>{t('rules.counterpartyIban')}<input value={v.counterparty_iban} onChange={e => set('counterparty_iban', e.target.value)} className={`${input} font-mono`} /></label>
          <label className={label}>{t('rules.descriptionContains')}<input value={v.description_contains} onChange={e => set('description_contains', e.target.value)} className={input} /></label>
          <div className="grid grid-cols-2 gap-2">
            <label className={label}>{t('rules.min')}<input value={min} inputMode="decimal" onChange={e => setMin(e.target.value)} className={`${input} text-right`} /></label>
            <label className={label}>{t('rules.max')}<input value={max} inputMode="decimal" onChange={e => setMax(e.target.value)} className={`${input} text-right`} /></label>
          </div>
        </fieldset>
        <fieldset className="space-y-2">
          <legend className={label}>{t('rules.then')}</legend>
          <label className={label}>{t('match.category')}
            <select value={v.ledger_account_id ?? ''} onChange={e => setV(o => ({ ...o, ledger_account_id: e.target.value || null, counter_account_id: e.target.value ? null : o.counter_account_id }))} className={input}>
              <option value="">—</option>
              {offered(ledger, v.ledger_account_id).filter(l => l.type !== 'liquid_assets').map(l => <option key={l.id} value={l.id}>{l.code} {l.name}</option>)}
            </select>
          </label>
          <label className={label}>{t('match.transfer')}
            <select value={v.counter_account_id ?? ''} onChange={e => setV(o => ({ ...o, counter_account_id: e.target.value || null, ledger_account_id: e.target.value ? null : o.ledger_account_id }))} className={input}>
              <option value="">—</option>
              {accounts.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select>
          </label>
        </fieldset>
        <label className="flex items-center gap-2 text-xs text-ink-2">
          <input type="checkbox" checked={v.auto} onChange={e => set('auto', e.target.checked)} /> {t('rules.auto')}
        </label>
        <label className="flex items-center gap-2 text-xs text-ink-2">
          <input type="checkbox" checked={v.active} onChange={e => set('active', e.target.checked)} /> {t('rules.active')}
        </label>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className={secondary}>{t('form.cancel')}</button>
          <button type="submit" disabled={busy} className={primary}>{t('rules.save')}</button>
        </div>
      </form>
    </div>
  )
}
