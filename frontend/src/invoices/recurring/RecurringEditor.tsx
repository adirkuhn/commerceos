import { useRevenueAccounts } from '../../documents/lines/useRevenueAccounts'
import { useEffect, useMemo, useState } from 'react'
import clsx from 'clsx'
import { ArrowLeft, Pause, Play, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { useConfirm } from '../../components/common/useConfirm'
import { CustomerPicker } from '../../customers/CustomerPicker'
import { getCustomer } from '../../customers/api'
import { listVatCodes } from '../../bookkeeping/api'
import { useVatCodesVersion } from '../../bookkeeping/vatCodesVersion'
import type { VatCode } from '../../bookkeeping/types'
import { AddressBlock, SummaryBlock } from '../../documents/DocumentBlocks'
import { DocumentLayout, RailSection, Sheet, SheetCaption } from '../../documents/DocumentSheet'
import { WorkflowSelect } from '../../workflows/WorkflowSelect'
import { useDateFormat } from '../../format/DateFormatProvider'
import { Money } from '../../format/amountVisibility'
import { LayoutPicker } from '../../layouts/LayoutPicker'
import { useTenantSettings } from '../../settings/hooks/useTenantSettings'
import { listInvoices } from '../api'
import { InvoiceLinesEditor } from '../InvoiceLinesEditor'
import { parseMinor, parseQuantity, totals } from '../numbers'
import type { Invoice } from '../types'
import { createRecurring, deleteRecurring, setRecurringActive, updateRecurring } from './api'
import { formFrom, toRecurringInput, tomorrow, type RecurringForm } from './form'
import type { RecurringInvoice, RecurringUnit } from './types'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import { EntityLink } from '../../entities/EntityLink'
import { showApiError } from '../../components/common/errorToast'

const UNITS: RecurringUnit[] = ['week', 'month', 'quarter', 'year']
const field = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus'
const label = 'block text-2xs font-medium text-ink-4 mb-1'

// A recurring invoice: who it bills and for what, on its sheet; how often,
// from when to when and whether it is sent by itself, beside it. Each date
// makes a real invoice (issued, numbered); the ones made so far are listed.
export function RecurringEditor({ token, recurring, onSaved, onDeleted, onClose, onOpenInvoice }: {
  token: string
  recurring: RecurringInvoice | null
  onSaved: (r: RecurringInvoice) => void
  onDeleted: () => void
  onClose: () => void
  onOpenInvoice: (id: string) => void
}) {
  const { t, i18n } = useTranslation(['invoices', 'common', 'documents', 'workflows'])
  const { formatDate, today } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const { settings } = useTenantSettings(token)
  const [form, setForm] = useState<RecurringForm>(() => formFrom(recurring, i18n.language, today()))
  const [vatCodes, setVatCodes] = useState<VatCode[]>([])
  const revenue = useRevenueAccounts(token)
  const [made, setMade] = useState<Invoice[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [tried, setTried] = useState(false)
  const set = <K extends keyof RecurringForm>(key: K, value: RecurringForm[K]) => setForm(f => ({ ...f, [key]: value }))
  const currency = recurring?.currency || settings?.default_currency || 'EUR'

  const vatVersion = useVatCodesVersion()
  useEffect(() => {
    let live = true
    listVatCodes(token).then(c => { if (live) setVatCodes(c.filter(x => x.kind === 'sales' && x.active)) }).catch(showApiError)
    return () => { live = false }
  }, [token, vatVersion])

  useEffect(() => {
    let live = true
    if (recurring) listInvoices(token, { recurring_invoice_id: recurring.id }).then(l => { if (live) setMade(l) }).catch(showApiError)
    return () => { live = false }
  }, [token, recurring])

  // The customer's email: where a self-sending invoice goes.
  const customerId = form.customer?.id ?? null
  const [email, setEmail] = useState<string | null>(null)
  useEffect(() => {
    if (!customerId) return
    let live = true
    getCustomer(token, customerId).then(c => { if (live) setEmail(c.billing?.email || c.email || '') }).catch(showApiError)
    return () => { live = false }
  }, [token, customerId])

  const rates = useMemo(() => new Map(vatCodes.map(c => [c.id, c.rate_basis_points])), [vatCodes])
  const sum = useMemo(() => totals(form.lines.flatMap(l => {
    const q = parseQuantity(l.quantity)
    const p = l.unitPrice.trim() === '' ? 0 : parseMinor(l.unitPrice)
    return q === null || p === null ? [] : [{ quantity_milli: q, unit_price_minor: p, vat_rate_basis_points: rates.get(l.vatCodeId ?? '') ?? 0 }]
  }), form.pricesIncludeTax), [form.lines, form.pricesIncludeTax, rates])

  const { input, problem, badLines } = toRecurringInput(form, today())
  const noEmail = form.autoSend && !!form.customer && email === ''

  async function run(action: () => Promise<void>, failed: string) {
    setBusy(true)
    setError('')
    try {
      await action()
    } catch (e) {
      setError(apiErrorText(e) ?? failed)
    } finally {
      setBusy(false)
    }
  }

  const save = () => {
    setTried(true)
    if (!input || noEmail) return
    return run(async () => {
      const r = recurring ? await updateRecurring(token, recurring.id, input) : await createRecurring(token, input)
      onSaved(r)
    }, t('recurring.saveFailed'))
  }

  const toggle = () => recurring && run(async () => onSaved(await setRecurringActive(token, recurring.id, !recurring.active)), t('recurring.saveFailed'))

  const remove = async () => {
    if (!recurring) return onClose()
    if (!(await confirm({ title: t('recurring.deleteTitle'), message: t('recurring.deleteMessage'), confirmLabel: t('recurring.delete'), destructive: true }))) return
    await run(async () => { await deleteRecurring(token, recurring.id); onDeleted() }, t('recurring.deleteFailed'))
  }

  const status = !recurring ? null : recurring.ended ? 'ended' : recurring.active ? 'active' : 'paused'

  return (
    <div className="flex flex-col h-full">
      {confirmDialog}
      <div className="flex flex-wrap items-center justify-between gap-3 px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <button onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('recurring.back')}
          </button>
          <h1 className="text-xl font-semibold text-ink leading-tight flex items-center gap-2">
            {recurring ? t('recurring.title', { name: recurring.customer_name }) : t('recurring.newTitle')}
            {status && <span data-testid="recurring-status" className={clsx('px-1.5 py-0.5 rounded text-2xs font-semibold',
              status === 'active' ? 'bg-success/10 text-success' : 'bg-fill text-ink-3')}>{t(`recurring.status.${status}`)}</span>}
          </h1>
        </div>
        <div className="flex items-center gap-2">
          {recurring && !recurring.ended && (
            <button type="button" onClick={toggle} disabled={busy}
              className="flex items-center gap-1.5 px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-50">
              {recurring.active ? <><Pause size={13} /> {t('recurring.pause')}</> : <><Play size={13} /> {t('recurring.resume')}</>}
            </button>
          )}
          <button type="button" onClick={remove} disabled={busy}
            className="flex items-center gap-1.5 px-3 py-2 rounded-lg text-xs font-semibold text-danger hover:bg-danger/10 disabled:opacity-50">
            <Trash2 size={13} /> {recurring ? t('recurring.delete') : t('common:actions.cancel')}
          </button>
          <button type="button" onClick={save} disabled={busy}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {busy ? t('recurring.saving') : t('recurring.save')}
          </button>
        </div>
      </div>
      <div className="flex-1 overflow-y-auto">
        <DocumentLayout
          notices={<>
            {error && <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
            {tried && problem && <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">{t(`recurring.problem.${problem}`)}</p>}
            <p className="text-xs text-ink-3">{t('recurring.explain')}</p>
          </>}
          sheet={
            <Sheet label={t('recurring.sheet')}>
              <section aria-label={t('editor.billTo')} className="space-y-2">
                <SheetCaption>{t('editor.billTo')}</SheetCaption>
                {form.customer
                  ? <AddressBlock name={form.customer.name} customerId={form.customer.id} lines={[]} onChange={() => set('customer', null)} />
                  : <CustomerPicker token={token} value={null} onChange={c => set('customer', c && { id: c.id, name: c.name, email: c.email })} />}
              </section>
              <div>
                <label htmlFor="recurring-reference" className={label}>{t('editor.reference')}</label>
                <input id="recurring-reference" value={form.reference} maxLength={200} onChange={e => set('reference', e.target.value)} className={field} />
              </div>
              <InvoiceLinesEditor lines={form.lines} onChange={l => set('lines', l)} vatCodes={vatCodes} accounts={revenue.on ? revenue.accounts : []} currency={currency}
                errors={tried ? Object.fromEntries(badLines.map(k => [k, ['quantity' as const]])) : {}} />
              <SummaryBlock currency={currency} net={sum.net_minor} byRate={sum.by_rate} gross={sum.gross_minor}
                inclusive={form.pricesIncludeTax} onInclusive={on => set('pricesIncludeTax', on)} />
              <div>
                <label htmlFor="recurring-notes" className="sr-only">{t('editor.notes')}</label>
                <textarea id="recurring-notes" rows={2} value={form.notes} onChange={e => set('notes', e.target.value)} placeholder={t('editor.notes')} className={field} />
              </div>
            </Sheet>
          }
          rail={<>
            <RailSection title={t('recurring.schedule')}>
              <div className="grid grid-cols-[5rem_1fr] gap-2">
                <div>
                  <label htmlFor="recurring-every" className={label}>{t('recurring.every')}</label>
                  <input id="recurring-every" type="number" min={1} max={52} value={form.every} onChange={e => set('every', e.target.value)} className={field} />
                </div>
                <div>
                  <label htmlFor="recurring-unit" className={label}>{t('recurring.unit')}</label>
                  <select id="recurring-unit" value={form.unit} onChange={e => set('unit', e.target.value as RecurringUnit)} className={field}>
                    {UNITS.map(u => <option key={u} value={u}>{t(`recurring.units.${u}`, { count: Number(form.every) || 1 })}</option>)}
                  </select>
                </div>
              </div>
              <div>
                <label htmlFor="recurring-start" className={label}>{t('recurring.start')}</label>
                <input id="recurring-start" type="date" min={tomorrow(today())} value={form.startDate} onChange={e => set('startDate', e.target.value)} className={field} />
              </div>
              <div>
                <label htmlFor="recurring-end" className={label}>{t('recurring.end')}</label>
                <input id="recurring-end" type="date" min={form.startDate} value={form.endDate} onChange={e => set('endDate', e.target.value)} className={field} />
              </div>
              {recurring && !recurring.ended && (
                <p data-testid="recurring-next" className="text-xs text-ink-2">{t('recurring.next', { date: formatDate(recurring.next_date) })}</p>
              )}
            </RailSection>
            <RailSection title={t('workflows:picker.label')}>
              <label htmlFor="recurring-workflow" className="sr-only">{t('workflows:picker.label')}</label>
              <WorkflowSelect token={token} id="recurring-workflow" value={form.workflowId} onChange={id => set('workflowId', id)}
                describedBy="recurring-workflow-help"
                className="w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus" />
              <p id="recurring-workflow-help" className="mt-1 text-2xs text-ink-4">{t('workflows:picker.help')}</p>
            </RailSection>
            <RailSection title={t('recurring.sending')}>
              <label className="flex items-start gap-2 text-xs text-ink-2">
                <input type="checkbox" checked={form.autoSend} onChange={e => set('autoSend', e.target.checked)} className="mt-0.5" />
                <span>{t('recurring.autoSend')}<br /><span className="text-ink-4">{t('recurring.autoSendHelp')}</span></span>
              </label>
              {noEmail && form.customer && (
                <p role="alert" className="text-2xs text-warning">
                  {t('recurring.noEmail')}{' '}
                  <EntityLink type="customer" id={form.customer.id} className="underline">{t('recurring.addEmail')}</EntityLink>
                </p>
              )}
            </RailSection>
            <RailSection title={t('documents:layoutSection')}>
              <LayoutPicker token={token} kind="invoice" value={form.layoutId} onChange={id => set('layoutId', id)} id="recurring-layout" />
            </RailSection>
            {recurring && (
              <RailSection title={t('recurring.made')}>
                {made.length === 0 && <p className="text-xs text-ink-4">{t('recurring.noneYet')}</p>}
                <ul className="space-y-1">
                  {made.map(inv => (
                    <li key={inv.id} className="flex items-center justify-between text-xs">
                      <EntityHoverCard type="invoice" id={inv.id}><button type="button" onClick={() => onOpenInvoice(inv.id)} className="font-mono text-accent hover:underline">{inv.number}</button></EntityHoverCard>
                      <span className="text-ink-4">{inv.issue_date && formatDate(inv.issue_date)}</span>
                      <span className="tabular-nums"><Money minor={inv.totals.gross_minor} currency={inv.currency} /></span>
                    </li>
                  ))}
                </ul>
              </RailSection>
            )}
          </>}
        />
      </div>
    </div>
  )
}
