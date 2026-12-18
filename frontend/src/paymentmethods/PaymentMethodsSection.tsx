import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GripVertical } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useDateFormat } from '../format/DateFormatProvider'
import { listPaymentMethods, updatePaymentMethods } from './api'
import { destinationOf, groupMethods, inputOf, keyOf, NOT_PAID, withDestination, withSuggestion } from './grouping'
import type { PaymentAccount, PaymentMethod, PaymentMethodInput, PaymentMethodKind, PaymentMethodRef, PaymentMethods, PaymentMethodsWithout } from './types'
import { useModules } from '../modules/ModulesProvider'
import { AddAccount } from './AddAccount'
import { RecentOrders } from './RecentOrders'

// Settings roles that may change them (the backend's RequireRoleForWrites).
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']
const KINDS: Exclude<PaymentMethodKind, ''>[] = ['card_online', 'cash', 'bank_transfer', 'pay_later', 'voucher']
const UNDO_MS = 8000
// The destination that opens the "+ Add account" form.
const ADD_ACCOUNT = '+add'

const field = 'px-2 py-1 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus disabled:opacity-60'

// Undo puts back the methods as they were: those saved before as saved
// (previous), those never saved unset again, so they stay new.
interface Undo { previous: PaymentMethodInput[]; unset: PaymentMethodRef[]; count: number }

// Drag: rows are dragged onto a group to send their money there; a
// selected row takes the other selected rows along. The destination
// dropdown and the bulk bar do the same without a mouse.
interface Drag {
  // The keys of the rows being dragged; null while none is.
  dragging: string[] | null
  start: (m: PaymentMethod) => void
  end: () => void
  drop: (destination: string) => void
}

// Settings > Payment methods: each code the shop's orders carry, per
// channel, with the shop's name for it, its kind and where its money goes.
// Recording an order's payment books it on that account. Every change
// saves at once and can be undone.
export function PaymentMethodsSection() {
  const { t } = useTranslation(['paymentmethods', 'settings'])
  const { token, user } = useAuth()
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [data, setData] = useState<PaymentMethods | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [undo, setUndo] = useState<Undo | null>(null)
  const [dragging, setDragging] = useState<string[] | null>(null)
  const undoTimer = useRef<ReturnType<typeof setTimeout>>(undefined)

  useEffect(() => {
    let live = true
    listPaymentMethods(token ?? '')
      .then(d => { if (live) setData(d) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, t])
  useEffect(() => () => clearTimeout(undoTimer.current), [])

  const byKey = useMemo(() => new Map((data?.methods ?? []).map(m => [keyOf(m), m])), [data])

  // save sets next and unsets unset; undoable keeps what they were, to
  // put back.
  const save = useCallback(async (next: PaymentMethodInput[], undoable = true, unset: PaymentMethodRef[] = []) => {
    if (next.length === 0 && unset.length === 0) return
    const before = next.map(n => byKey.get(keyOf(n))).filter((m): m is PaymentMethod => !!m)
    const previous = before.filter(m => m.saved).map(inputOf)
    const neverSaved = before.filter(m => !m.saved).map(m => ({ channel: m.channel, code: m.code }))
    setBusy(true)
    setError('')
    try {
      setData(await (unset.length > 0 ? updatePaymentMethods(token ?? '', next, unset) : updatePaymentMethods(token ?? '', next)))
      clearTimeout(undoTimer.current)
      if (undoable) {
        setUndo({ previous, unset: neverSaved, count: next.length })
        undoTimer.current = setTimeout(() => setUndo(null), UNDO_MS)
      } else {
        setUndo(null)
      }
    } catch (e) {
      setError(apiErrorText(e) ?? t('saveFailed'))
    } finally {
      setBusy(false)
    }
  }, [byKey, token, t])

  if (!data) {
    return (
      <div className="max-w-4xl">
        <Header canEdit={canEdit} />
        {error ? <p role="alert" className="text-sm text-danger">{error}</p> : <p className="text-sm text-ink-4">{t('loading')}</p>}
      </div>
    )
  }

  const groups = groupMethods(data.methods, data.accounts)
  const suggested = groups.needsMapping.filter(m => m.suggestion)
  const chosen = data.methods.filter(m => selected.has(keyOf(m)))
  const toggle = (m: PaymentMethod) => setSelected(s => {
    const next = new Set(s)
    if (!next.delete(keyOf(m))) next.add(keyOf(m))
    return next
  })
  const drag: Drag = {
    dragging,
    start: m => setDragging(selected.has(keyOf(m)) ? [...selected] : [keyOf(m)]),
    end: () => setDragging(null),
    drop: destination => {
      const moved = data.methods.filter(m => dragging?.includes(keyOf(m)) && destinationOf(m) !== destination)
      setDragging(null)
      if (moved.length === 0) return
      setSelected(new Set())
      save(moved.map(m => withDestination(m, destination)))
    },
  }
  const rowProps = { accounts: data.accounts, canEdit, busy, selected, onToggle: toggle, onSave: (m: PaymentMethodInput) => save([m]), drag }
  // While dragging, every place a row can go shows, even an empty one.
  const emptyAccounts = dragging ? data.accounts.filter(a => a.active && !groups.byAccount.some(g => g.account.id === a.id)) : []

  return (
    <div className="max-w-4xl space-y-5 pb-20">
      <Header canEdit={canEdit} />
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}

      {data.methods.length === 0 && data.without_method.length === 0 && (
        <p className="rounded-xl border border-dashed border-line p-6 text-center text-sm text-ink-4">{t('empty')}</p>
      )}

      {(groups.needsMapping.length > 0 || dragging) && (
        <Group id="needs-mapping" title={t('needsMapping.title')} note={t('needsMapping.help')} tone="warn" drag={drag} destination=""
          action={canEdit && suggested.length > 0 && (
            <button type="button" disabled={busy} onClick={() => { save(suggested.map(m => withSuggestion(m, m.suggestion!))) }}
              className="px-3 py-1.5 rounded-lg bg-accent-solid text-on-accent text-2xs font-semibold hover:opacity-90 disabled:opacity-50">
              {t('needsMapping.applyAll', { count: suggested.length })}
            </button>
          )}>
          {groups.needsMapping.map(m => <MethodRow key={keyOf(m)} method={m} {...rowProps} />)}
        </Group>
      )}
      {data.methods.length > 0 && groups.needsMapping.length === 0 && (
        <p role="status" className="text-xs text-ink-3">{t('allMapped')}</p>
      )}

      {groups.byAccount.map(g => (
        <Group key={g.account.id} id={`account-${g.account.id}`} title={g.account.name} drag={drag} destination={g.account.id}
          note={g.account.ledger_code ? t('ledgerCode', { code: g.account.ledger_code }) : t('notBooked')}>
          {g.methods.map(m => <MethodRow key={keyOf(m)} method={m} {...rowProps} />)}
        </Group>
      ))}
      {emptyAccounts.map(a => (
        <Group key={a.id} id={`account-${a.id}`} title={a.name} drag={drag} destination={a.id}
          note={a.ledger_code ? t('ledgerCode', { code: a.ledger_code }) : t('notBooked')}>
          <li className="px-4 py-3 text-2xs text-ink-4">{t('drag.dropHere')}</li>
        </Group>
      ))}

      {data.without_method.length > 0 && <WithoutMethod rows={data.without_method} />}

      {(groups.notPaid.length > 0 || dragging) && (
        <Group id="not-paid" title={t('notPaid.title')} note={t('notPaid.help')} drag={drag} destination={NOT_PAID}>
          {groups.notPaid.map(m => <MethodRow key={keyOf(m)} method={m} {...rowProps} />)}
        </Group>
      )}

      {canEdit && chosen.length > 0 && (
        <BulkBar count={chosen.length} accounts={data.accounts} busy={busy} onClear={() => setSelected(new Set())}
          onMove={d => { save(chosen.map(m => withDestination(m, d))); setSelected(new Set()) }}
          onKind={k => { save(chosen.map(m => ({ ...inputOf(m), kind: k }))); setSelected(new Set()) }} />
      )}

      {undo && (
        <div role="status" className="fixed bottom-4 left-1/2 z-20 flex -translate-x-1/2 items-center gap-3 rounded-lg bg-ink px-4 py-2 text-xs text-surface shadow-lg">
          <span>{t('saved', { count: undo.count })}</span>
          {undo.previous.length + undo.unset.length > 0 && (
            <button type="button" disabled={busy} onClick={() => { save(undo.previous, false, undo.unset) }} className="font-semibold underline">
              {t('undo')}
            </button>
          )}
        </div>
      )}
    </div>
  )
}

function Header({ canEdit }: { canEdit: boolean }) {
  const { t } = useTranslation(['paymentmethods', 'settings'])
  return (
    <div className="mb-4">
      <h2 className="text-base font-semibold text-ink mb-1">{t('settings:sections.paymentMethods')}</h2>
      <p className="text-xs text-ink-4">{t('help')}</p>
      {!canEdit && <p className="mt-2 text-xs text-ink-3">{t('readOnly')}</p>}
    </div>
  )
}

function Group({ id, title, note, tone, action, drag, destination, children }: {
  id: string; title: string; note: string; tone?: 'warn'; action?: React.ReactNode; children: React.ReactNode
  // drag and destination make the group a place rows are dropped on.
  drag?: Drag; destination?: string
}) {
  const [over, setOver] = useState(false)
  const target = drag?.dragging && destination !== undefined
  const dropProps = target ? {
    onDragOver: (e: React.DragEvent) => { e.preventDefault(); e.dataTransfer.dropEffect = 'move'; setOver(true) },
    onDragLeave: () => setOver(false),
    onDrop: (e: React.DragEvent) => { e.preventDefault(); setOver(false); drag.drop(destination) },
  } : {}
  return (
    <section aria-labelledby={`${id}-title`} data-drop={target ? destination : undefined} {...dropProps}
      className={`rounded-xl border bg-surface ${tone === 'warn' ? 'border-warning' : 'border-line'} ${target ? 'border-dashed' : ''} ${over ? 'ring-2 ring-accent' : ''}`}>
      <details open className="group">
        <summary className="cursor-pointer px-4 py-3 marker:text-ink-4">
          <span id={`${id}-title`} className="text-sm font-semibold text-ink">{title}</span>
          <span className="ml-2 text-2xs text-ink-4">{note}</span>
        </summary>
        {action && <div className="px-4 pb-3">{action}</div>}
        <ul className="divide-y divide-line border-t border-line">{children}</ul>
      </details>
    </section>
  )
}

// The orders of each channel that carry no payment method: counted, so
// the shop sees them, but nothing to name or map -- their payment is
// recorded on the invoice by hand.
function WithoutMethod({ rows }: { rows: PaymentMethodsWithout[] }) {
  const { t } = useTranslation('paymentmethods')
  const { formatDate } = useDateFormat()
  return (
    <Group id="without-method" title={t('withoutMethod.title')} note={t('withoutMethod.help')}>
      {rows.map(r => (
        <li key={r.channel} className="flex flex-wrap items-center gap-2 px-4 py-2.5 text-2xs text-ink-4">
          <span className="rounded-full bg-raised px-2 py-0.5 font-medium text-ink-3">{t(`channel.${r.channel}`)}</span>
          <span>{t('orders', { count: r.order_count })}</span>
          {r.last_seen_at && <span>{t('lastSeen', { date: formatDate(r.last_seen_at) })}</span>}
        </li>
      ))}
    </Group>
  )
}

function DestinationOptions({ accounts }: { accounts: PaymentAccount[] }) {
  const { t } = useTranslation('paymentmethods')
  return (
    <>
      {accounts.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
      <option value={NOT_PAID}>{t('notPaid.title')}</option>
    </>
  )
}

function MethodRow({ method: m, accounts, canEdit, busy, selected, onToggle, onSave, drag }: {
  method: PaymentMethod
  drag: Drag
  accounts: PaymentAccount[]
  canEdit: boolean
  busy: boolean
  selected: Set<string>
  onToggle: (m: PaymentMethod) => void
  onSave: (m: PaymentMethodInput) => void
}) {
  const { t } = useTranslation('paymentmethods')
  const { formatDate } = useDateFormat()
  const { isOn } = useModules()
  const canAdd = canEdit && isOn('financial')
  const [adding, setAdding] = useState(false)
  const [name, setName] = useState(m.name)
  useEffect(() => { setName(m.name) }, [m.name])
  const key = keyOf(m)
  const label = m.name || m.title || m.code
  const pickable = accounts.filter(a => a.active || a.id === m.account_id)
  const suggestion = m.suggestion && (m.suggestion.not_paid_at_checkout ? t('notPaid.title') : accounts.find(a => a.id === m.suggestion?.account_id)?.name)
  const saveName = () => { if (name.trim() !== m.name) onSave({ ...inputOf(m), name: name.trim() }) }

  const row = useRef<HTMLLIElement>(null)
  const draggable = canEdit && !busy
  return (
    <li ref={row} className={`flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5 ${drag.dragging?.includes(key) ? 'opacity-50' : ''}`}>
      {draggable && (
        // The handle alone drags, so the name field still selects text;
        // the row is what moves under the pointer.
        <span draggable title={t('drag.handle')} data-testid={`drag-${key}`} className="-ml-2 shrink-0 cursor-grab text-ink-4 hover:text-ink-2"
          onDragStart={e => {
            e.dataTransfer.effectAllowed = 'move'
            e.dataTransfer.setData('text/plain', key)
            if (row.current) e.dataTransfer.setDragImage?.(row.current, 12, 12)
            drag.start(m)
          }}
          onDragEnd={drag.end}>
          <GripVertical size={14} aria-hidden />
        </span>
      )}
      {canEdit && (
        <input type="checkbox" checked={selected.has(key)} onChange={() => onToggle(m)} aria-label={t('select', { name: label })}
          className="h-3.5 w-3.5 accent-accent-solid" />
      )}
      <div className="min-w-48 flex-1">
        {canEdit ? (
          <input value={name} maxLength={100} placeholder={m.title || m.code} aria-label={t('name', { code: m.code })} disabled={busy}
            onChange={e => setName(e.target.value)} onBlur={saveName} onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur() }}
            className={`${field} w-full max-w-64`} />
        ) : <span className="text-xs text-ink">{label}</span>}
        <div className="mt-1 flex flex-wrap items-center gap-2 text-2xs text-ink-4">
          <code className="font-mono text-ink-3">{m.code}</code>
          <span className="rounded-full bg-raised px-2 py-0.5 font-medium text-ink-3">{t(`channel.${m.channel}`)}</span>
          {!m.saved && <span className="rounded-full bg-accent/10 px-2 py-0.5 font-semibold text-accent">{t('new')}</span>}
          <RecentOrders method={m} />
          {m.last_seen_at && <span>{t('lastSeen', { date: formatDate(m.last_seen_at) })}</span>}
        </div>
      </div>
      {canEdit && suggestion && (
        <button type="button" disabled={busy} onClick={() => onSave(withSuggestion(m, m.suggestion!))}
          className="rounded-full border border-accent px-2.5 py-0.5 text-2xs font-medium text-accent hover:bg-accent/10 disabled:opacity-50">
          {t('suggestion', { target: suggestion })}
        </button>
      )}
      <select aria-label={t('kind', { name: label })} value={m.kind} disabled={!canEdit || busy} className={field}
        onChange={e => onSave({ ...inputOf(m), kind: e.target.value as PaymentMethodKind })}>
        <option value="">{t('kinds.none')}</option>
        {KINDS.map(k => <option key={k} value={k}>{t(`kinds.${k}`)}</option>)}
      </select>
      <select aria-label={t('destination', { name: label })} value={destinationOf(m)} disabled={!canEdit || busy} className={field}
        onChange={e => { if (e.target.value === ADD_ACCOUNT) setAdding(true); else onSave(withDestination(m, e.target.value)) }}>
        <option value="">{t('choose')}</option>
        <DestinationOptions accounts={pickable} />
        {canAdd && <option value={ADD_ACCOUNT}>{t('addAccount.option')}</option>}
      </select>
      {adding && (
        <AddAccount suggestedName={label} onCancel={() => setAdding(false)}
          onCreated={id => { setAdding(false); onSave(withDestination(m, id)) }} />
      )}
    </li>
  )
}

function BulkBar({ count, accounts, busy, onClear, onMove, onKind }: {
  count: number
  accounts: PaymentAccount[]
  busy: boolean
  onClear: () => void
  onMove: (destination: string) => void
  onKind: (kind: PaymentMethodKind) => void
}) {
  const { t } = useTranslation('paymentmethods')
  return (
    <div role="region" aria-label={t('bulk.label')}
      className="sticky bottom-0 z-10 flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface px-4 py-3 shadow-lg">
      <span className="text-xs font-semibold text-ink">{t('bulk.selected', { count })}</span>
      <select aria-label={t('bulk.moveTo')} value="" disabled={busy} className={field} onChange={e => { if (e.target.value) onMove(e.target.value) }}>
        <option value="" disabled>{t('bulk.moveTo')}</option>
        <DestinationOptions accounts={accounts.filter(a => a.active)} />
      </select>
      <select aria-label={t('bulk.setKind')} value="-" disabled={busy} className={field} onChange={e => onKind(e.target.value as PaymentMethodKind)}>
        <option value="-" disabled>{t('bulk.setKind')}</option>
        <option value="">{t('kinds.none')}</option>
        {KINDS.map(k => <option key={k} value={k}>{t(`kinds.${k}`)}</option>)}
      </select>
      <button type="button" onClick={onClear} className="ml-auto text-2xs font-medium text-ink-3 hover:text-ink">{t('bulk.clear')}</button>
    </div>
  )
}
