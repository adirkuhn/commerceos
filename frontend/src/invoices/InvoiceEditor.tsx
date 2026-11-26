import { useEffect, useMemo, useState, type ReactNode } from 'react'
import clsx from 'clsx'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { CustomerPicker } from '../customers/CustomerPicker'
import { listVatCodes } from '../bookkeeping/api'
import type { VatCode } from '../bookkeeping/types'
import { useTenantSettings } from '../settings/hooks/useTenantSettings'
import { createInvoice, deleteInvoice, issueInvoice, updateInvoice } from './api'
import { draftFrom, toInput, type DraftErrors, type DraftState } from './draft'
import { InvoiceLinesEditor } from './InvoiceLinesEditor'
import { InvoiceTotals } from './InvoiceTotals'
import { parseMinor, parseQuantity, totals } from './numbers'
import type { BillTo, Invoice, InvoiceLanguage } from './types'

const LANGUAGES: InvoiceLanguage[] = ['en', 'nl', 'pt-BR']
const label = 'block text-2xs font-medium text-ink-4 caps-label mb-1.5'
const input = 'w-full px-3 py-2 text-sm rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'

// A draft invoice: who it is for, its details and lines, saved as a whole.
// Issuing saves first, then numbers and fixes it.
export function InvoiceEditor({ token, invoice, onSaved, onIssued, onDeleted, onClose }: {
  token: string
  invoice: Invoice | null
  onSaved: (inv: Invoice) => void
  onIssued: (inv: Invoice) => void
  onDeleted: () => void
  onClose: () => void
}) {
  const { t, i18n } = useTranslation(['invoices', 'common'])
  const { confirm, confirmDialog } = useConfirm()
  const { settings } = useTenantSettings(token)
  const [draft, setDraft] = useState<DraftState>(() => draftFrom(invoice, i18n.language))
  const [errors, setErrors] = useState<DraftErrors>({ lines: {} })
  const [vatCodes, setVatCodes] = useState<VatCode[]>([])
  const [busy, setBusy] = useState<'save' | 'issue' | 'delete' | null>(null)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const currency = invoice?.currency || settings?.default_currency || 'EUR'
  // A credit note is addressed as the invoice it credits; only its lines
  // and details change.
  const isCreditNote = !!invoice?.credits_invoice_id

  useEffect(() => {
    let live = true
    listVatCodes(token).then(codes => { if (live) setVatCodes(codes.filter(c => c.kind === 'sales' && c.active)) }).catch(() => {})
    return () => { live = false }
  }, [token])

  const rates = useMemo(() => new Map(vatCodes.map(c => [c.id, c.rate_basis_points])), [vatCodes])
  const live = useMemo(() => totals(draft.lines.flatMap(l => {
    const q = parseQuantity(l.quantity)
    const p = l.unitPrice.trim() === '' ? 0 : parseMinor(l.unitPrice)
    return q === null || p === null ? [] : [{ quantity_milli: q, unit_price_minor: p, vat_rate_basis_points: rates.get(l.vatCodeId ?? '') ?? 0 }]
  }), draft.pricesIncludeTax), [draft.lines, draft.pricesIncludeTax, rates])

  const set = <K extends keyof DraftState>(key: K, value: DraftState[K]) => {
    setDraft(d => ({ ...d, [key]: value }))
    setSaved(false)
  }
  const setBillTo = (key: keyof BillTo, value: string) => set('billTo', { ...draft.billTo, [key]: value })

  async function save(): Promise<Invoice | null> {
    const { input, errors: found } = toInput(draft)
    setErrors(found)
    if (!input) return null
    const inv = invoice ? await updateInvoice(token, invoice.id, input) : await createInvoice(token, input)
    setDraft(draftFrom(inv, i18n.language))
    onSaved(inv)
    return inv
  }

  async function run(kind: 'save' | 'issue' | 'delete', action: () => Promise<void>, failed: string) {
    setBusy(kind)
    setError('')
    try {
      await action()
    } catch (e) {
      setError(apiErrorText(e) ?? failed)
    } finally {
      setBusy(null)
    }
  }

  const onSave = () => run('save', async () => { if (await save()) setSaved(true) }, t('editor.saveFailed'))

  const onIssue = async () => {
    const ok = await confirm(isCreditNote
      ? { title: t('editor.issueCreditTitle'), message: t('editor.issueCreditMessage'), confirmLabel: t('editor.issueCreditNote') }
      : { title: t('editor.issueTitle'), message: t('editor.issueMessage'), confirmLabel: t('editor.issueConfirm') })
    if (!ok) return
    await run('issue', async () => {
      const inv = await save()
      if (inv) onIssued(await issueInvoice(token, inv.id))
    }, t('editor.issueFailed'))
  }

  const onDelete = async () => {
    if (!invoice) return onClose()
    const ok = await confirm({ title: t('editor.deleteTitle'), message: t('editor.deleteMessage'), confirmLabel: t('editor.deleteConfirm'), destructive: true })
    if (!ok) return
    await run('delete', async () => { await deleteInvoice(token, invoice.id); onDeleted() }, t('editor.deleteFailed'))
  }

  return (
    <div className="flex flex-col h-full">
      {confirmDialog}
      <div className="flex flex-wrap items-center justify-between gap-3 px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <button onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('editor.back')}
          </button>
          <h1 className="text-xl font-semibold text-ink leading-tight">
            {isCreditNote ? t('editor.creditNoteTitle') : invoice ? t('editor.draftTitle') : t('editor.newTitle')}
          </h1>
        </div>
        <div className="flex items-center gap-2">
          <span role="status" className="text-xs text-ink-3">{saved && t('editor.saved')}</span>
          {invoice && (
            <button type="button" onClick={onDelete} disabled={busy !== null}
              className="px-3 py-2 rounded-lg text-xs font-semibold text-danger hover:bg-danger/10 disabled:opacity-50">
              {t('editor.delete')}
            </button>
          )}
          <button type="button" onClick={onSave} disabled={busy !== null}
            className="px-4 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover disabled:opacity-50">
            {busy === 'save' ? t('editor.saving') : t('editor.save')}
          </button>
          <button type="button" onClick={onIssue} disabled={busy !== null}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {busy === 'issue' ? t('editor.issuing') : isCreditNote ? t('editor.issueCreditNote') : t('editor.issue')}
          </button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto">
        <div className="max-w-4xl mx-auto p-6 space-y-6">
          {error && <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
          {isCreditNote && (
            <div className="rounded-lg bg-accent/10 px-3 py-2 text-sm text-ink-2">
              <p className="font-medium text-ink">{t('editor.credits', { number: invoice?.credits_invoice_number })}</p>
              <p className="text-xs text-ink-3">{t('editor.creditsHelp')}</p>
            </div>
          )}

          <div className="grid gap-6 lg:grid-cols-2">
            {isCreditNote ? (
              <Section title={t('editor.billTo')}>
                <p className="text-sm text-ink">{draft.billTo.name}</p>
                {(draft.billTo.postcode || draft.billTo.city) && <p className="text-sm text-ink-3">{[draft.billTo.postcode, draft.billTo.city].filter(Boolean).join(' ')}</p>}
              </Section>
            ) : (
            <Section title={t('editor.customer')}>
              <CustomerPicker token={token} value={draft.customer} onChange={c => set('customer', c)} />
              {!draft.customer && (
                <div className="grid gap-3 sm:grid-cols-2 pt-2">
                  <div className="sm:col-span-2">
                    <label htmlFor="bill-to-name" className={label}>{t('editor.billToName')}</label>
                    <input id="bill-to-name" value={draft.billTo.name} onChange={e => setBillTo('name', e.target.value)} className={input} aria-describedby="bill-to-name-help" />
                    <p id="bill-to-name-help" className="mt-1 text-2xs text-ink-4">{t('editor.billToNameHelp')}</p>
                  </div>
                  <Field id="bill-to-address" text={t('editor.address1')} value={draft.billTo.address_1} onChange={v => setBillTo('address_1', v)} span />
                  <Field id="bill-to-postcode" text={t('editor.postcode')} value={draft.billTo.postcode} onChange={v => setBillTo('postcode', v)} />
                  <Field id="bill-to-city" text={t('editor.city')} value={draft.billTo.city} onChange={v => setBillTo('city', v)} />
                  <Field id="bill-to-country" text={t('editor.country')} value={draft.billTo.country} onChange={v => setBillTo('country', v)} />
                  <Field id="bill-to-email" text={t('editor.email')} value={draft.billTo.email} onChange={v => setBillTo('email', v)} />
                </div>
              )}
            </Section>
            )}

            <Section title={t('editor.details')}>
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label htmlFor="invoice-date" className={label}>{t('editor.issueDate')}</label>
                  <input id="invoice-date" type="date" value={draft.issueDate} onChange={e => set('issueDate', e.target.value)} className={input} aria-describedby="invoice-date-help" />
                  <p id="invoice-date-help" className="mt-1 text-2xs text-ink-4">{t('editor.issueDateHelp')}</p>
                </div>
                {!isCreditNote && (
                  <div>
                    <label htmlFor="invoice-term" className={label}>{t('editor.paymentTerm')}</label>
                    <input id="invoice-term" inputMode="numeric" value={draft.paymentTerm} onChange={e => set('paymentTerm', e.target.value)}
                      aria-invalid={errors.paymentTerm || undefined} className={clsx(input, errors.paymentTerm && 'border-danger')} />
                  </div>
                )}
                <Field id="invoice-reference" text={t('editor.reference')} value={draft.reference} onChange={v => set('reference', v)} />
                <div>
                  <label htmlFor="invoice-language" className={label}>{t('editor.language')}</label>
                  <select id="invoice-language" value={draft.language} onChange={e => set('language', e.target.value as InvoiceLanguage | '')} className={input}>
                    {!invoice && <option value="">—</option>}
                    {LANGUAGES.map(l => <option key={l} value={l}>{t(`editor.languages.${l}`)}</option>)}
                  </select>
                </div>
                <label className="sm:col-span-2 flex items-center gap-2 text-sm text-ink-2">
                  <input type="checkbox" checked={draft.pricesIncludeTax} onChange={e => set('pricesIncludeTax', e.target.checked)} />
                  {t('editor.pricesIncludeTax')}
                </label>
              </div>
            </Section>
          </div>

          <Section title={t('editor.lines')}>
            <InvoiceLinesEditor lines={draft.lines} onChange={l => set('lines', l)} vatCodes={vatCodes} currency={currency} errors={errors.lines} />
            <InvoiceTotals totals={live} currency={currency} />
          </Section>

          <div>
            <label htmlFor="invoice-notes" className={label}>{t('editor.notes')}</label>
            <textarea id="invoice-notes" rows={3} value={draft.notes} onChange={e => set('notes', e.target.value)} className={input} />
          </div>
        </div>
      </div>
    </div>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="rounded-xl border border-line p-4 space-y-3">
      <h2 className="text-xs font-semibold text-ink">{title}</h2>
      {children}
    </section>
  )
}

function Field({ id, text, value, onChange, span }: { id: string; text: string; value: string; onChange: (v: string) => void; span?: boolean }) {
  return (
    <div className={span ? 'sm:col-span-2' : undefined}>
      <label htmlFor={id} className={label}>{text}</label>
      <input id={id} value={value} onChange={e => onChange(e.target.value)} className={input} />
    </div>
  )
}
