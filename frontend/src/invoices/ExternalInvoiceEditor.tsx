import { useRevenueAccounts } from '../documents/lines/useRevenueAccounts'
import { useEffect, useMemo, useState } from 'react'
import clsx from 'clsx'
import { ArrowLeft, Paperclip } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { CustomerPicker } from '../customers/CustomerPicker'
import { listVatCodes } from '../bookkeeping/api'
import { useVatCodesVersion } from '../bookkeeping/vatCodesVersion'
import type { VatCode } from '../bookkeeping/types'
import { useTenantSettings } from '../settings/hooks/useTenantSettings'
import { deleteExternalInvoice, recordExternalInvoice, updateExternalInvoice } from './api'
import { draftFrom, toInput, type DraftState } from './draft'
import { InvoiceLinesEditor } from './InvoiceLinesEditor'
import { AddressBlock, SummaryBlock } from '../documents/DocumentBlocks'
import { billingLines, useCustomerBilling } from '../documents/useCustomerBilling'
import { DocumentLayout, MetaRow, RailSection, Sheet, SheetCaption, SheetHead, paperInput } from '../documents/DocumentSheet'
import { parseMinor, parseQuantity, totals } from './numbers'
import type { ExternalInput, Invoice } from './types'
import { showApiError } from '../components/common/errorToast'

const MAX_FILE = 10 * 1024 * 1024
const KINDS = ['application/pdf', 'image/png', 'image/jpeg']

// An invoice made elsewhere, recorded here: who was billed, its own number
// and dates, the lines, and its original. Saved as a whole (it is issued
// at once), and changed or deleted only until a payment is recorded.
export function ExternalInvoiceEditor({ token, invoice, onSaved, onDeleted, onClose }: {
  token: string
  invoice: Invoice | null
  onSaved: (inv: Invoice) => void
  onDeleted: () => void
  onClose: () => void
}) {
  const { t, i18n } = useTranslation(['invoices', 'common', 'documents'])
  const { confirm, confirmDialog } = useConfirm()
  const { settings } = useTenantSettings(token)
  const [draft, setDraft] = useState<DraftState>(() => draftFrom(invoice, i18n.language))
  const [number, setNumber] = useState(invoice?.number ?? '')
  const [date, setDate] = useState(invoice?.issue_date ?? '')
  const [due, setDue] = useState(invoice?.due_date ?? '')
  const [file, setFile] = useState<File | null>(null)
  const [dropFile, setDropFile] = useState(false)
  const [missing, setMissing] = useState<{ number?: true; date?: true }>({})
  const [vatCodes, setVatCodes] = useState<VatCode[]>([])
  const revenue = useRevenueAccounts(token)
  const [busy, setBusy] = useState<'save' | 'delete' | null>(null)
  const [error, setError] = useState('')
  const currency = invoice?.currency || settings?.default_currency || 'EUR'
  const customerFull = useCustomerBilling(token, draft.customer?.id ?? null)
  const fileName = file?.name ?? (dropFile ? null : invoice?.file_name ?? null)

  const vatVersion = useVatCodesVersion()
  useEffect(() => {
    let live = true
    listVatCodes(token).then(codes => { if (live) setVatCodes(codes.filter(c => c.kind === 'sales' && c.active)) }).catch(showApiError)
    return () => { live = false }
  }, [token, vatVersion])

  const rates = useMemo(() => new Map(vatCodes.map(c => [c.id, c.rate_basis_points])), [vatCodes])
  const live = useMemo(() => totals(draft.lines.flatMap(l => {
    const q = parseQuantity(l.quantity)
    const p = l.unitPrice.trim() === '' ? 0 : parseMinor(l.unitPrice)
    return q === null || p === null ? [] : [{ quantity_milli: q, unit_price_minor: p, vat_rate_basis_points: rates.get(l.vatCodeId ?? '') ?? 0 }]
  }), draft.pricesIncludeTax), [draft.lines, draft.pricesIncludeTax, rates])

  const set = <K extends keyof DraftState>(key: K, value: DraftState[K]) => setDraft(d => ({ ...d, [key]: value }))
  const { input, errors } = useMemo(() => toInput(draft), [draft])

  const pick = (f: File | undefined) => {
    setError('')
    if (!f) return
    if (!KINDS.includes(f.type)) return setError(t('external.wrongType'))
    if (f.size > MAX_FILE) return setError(t('external.tooLarge'))
    setFile(f)
    setDropFile(false)
  }

  const onSave = async () => {
    const need = { ...(number.trim() ? {} : { number: true as const }), ...(date ? {} : { date: true as const }) }
    setMissing(need)
    setError('')
    if (input === null) return setError(t('external.fixNumbers'))
    if (need.number || need.date) return
    const ext: ExternalInput = {
      number: number.trim(), date, due_date: due || null,
      customer_id: input.customer_id ?? undefined, reference: input.reference ?? undefined, prices_include_tax: input.prices_include_tax ?? undefined,
      notes: input.notes ?? undefined, lines: input.lines ?? [],
      ...(input.bill_to ? { bill_to: input.bill_to } : {}),
      ...(input.language ? { language: input.language } : {}),
    }
    setBusy('save')
    try {
      onSaved(invoice
        ? await updateExternalInvoice(token, invoice.id, ext, file, dropFile && !file)
        : await recordExternalInvoice(token, ext, file))
    } catch (e) {
      setError(apiErrorText(e) ?? t('external.saveFailed'))
    } finally {
      setBusy(null)
    }
  }

  const onDelete = async () => {
    if (!invoice) return onClose()
    const ok = await confirm({ title: t('external.deleteTitle'), message: t('external.deleteMessage'), confirmLabel: t('external.deleteConfirm'), destructive: true })
    if (!ok) return
    setBusy('delete')
    setError('')
    try {
      await deleteExternalInvoice(token, invoice.id)
      onDeleted()
    } catch (e) {
      setError(apiErrorText(e) ?? t('external.deleteFailed'))
    } finally {
      setBusy(null)
    }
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
            {invoice ? t('external.editTitle', { number: invoice.number }) : t('external.newTitle')}
          </h1>
        </div>
        <div className="flex items-center gap-2">
          {invoice && (
            <button type="button" onClick={onDelete} disabled={busy !== null}
              className="px-3 py-2 rounded-lg text-xs font-semibold text-danger hover:bg-danger/10 disabled:opacity-50">
              {t('external.delete')}
            </button>
          )}
          <button type="button" onClick={onSave} disabled={busy !== null}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {busy === 'save' ? t('external.saving') : t('external.save')}
          </button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto">
        <DocumentLayout
          notices={<>
            {error && <p role="alert" className="text-sm text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
            {!invoice && <p className="rounded-lg bg-accent/10 px-3 py-2 text-sm text-ink-2">{t('external.intro')}</p>}
          </>}
          sheet={
            <Sheet label={t('external.title')}>
              <SheetHead
                title={t('external.title')}
                recipient={
                  <section aria-label={t('editor.customer')} className="space-y-2">
                    <SheetCaption>{t('editor.billTo')}</SheetCaption>
                    {draft.customer ? (
                      <AddressBlock name={draft.customer.name} customerId={draft.customer.id} lines={billingLines(customerFull)} onChange={() => set('customer', null)} />
                    ) : (
                      <>
                        <CustomerPicker token={token} value={null} onChange={c => set('customer', c)} />
                        <label htmlFor="ext-bill-to" className="sr-only">{t('external.billToName')}</label>
                        <input id="ext-bill-to" value={draft.billTo.name} onChange={e => set('billTo', { ...draft.billTo, name: e.target.value })}
                          placeholder={t('external.billToName')} className={clsx(paperInput, 'font-medium')} />
                      </>
                    )}
                  </section>
                }
                meta={<>
                  <MetaRow label={t('external.number')} htmlFor="ext-number">
                    <input id="ext-number" value={number} maxLength={50} onChange={e => setNumber(e.target.value)} placeholder={t('external.numberPlaceholder')}
                      aria-invalid={missing.number || undefined} aria-describedby={missing.number ? 'ext-number-missing' : undefined}
                      className={clsx(paperInput, 'font-mono', missing.number && 'border-danger')} />
                    {missing.number && <p id="ext-number-missing" className="text-2xs text-danger">{t('external.needNumber')}</p>}
                  </MetaRow>
                  <MetaRow label={t('external.date')} htmlFor="ext-date">
                    <input id="ext-date" type="date" value={date} onChange={e => setDate(e.target.value)}
                      aria-invalid={missing.date || undefined} aria-describedby={missing.date ? 'ext-date-missing' : undefined}
                      className={clsx(paperInput, missing.date && 'border-danger')} />
                    {missing.date && <p id="ext-date-missing" className="text-2xs text-danger">{t('external.needDate')}</p>}
                  </MetaRow>
                  <MetaRow label={t('external.due')} htmlFor="ext-due">
                    <input id="ext-due" type="date" min={date || undefined} value={due} onChange={e => setDue(e.target.value)}
                      aria-describedby="ext-due-help" className={paperInput} />
                    <p id="ext-due-help" className="text-2xs text-ink-4">{t('external.duePlaceholder')}</p>
                  </MetaRow>
                  <MetaRow label={t('external.reference')} htmlFor="ext-reference">
                    <input id="ext-reference" value={draft.reference} onChange={e => set('reference', e.target.value)} className={paperInput} />
                  </MetaRow>
                </>}
              />
              <InvoiceLinesEditor lines={draft.lines} onChange={l => set('lines', l)} vatCodes={vatCodes} accounts={revenue.on ? revenue.accounts : []} currency={currency} errors={errors.lines} />
              <SummaryBlock currency={currency} net={live.net_minor} byRate={live.by_rate} gross={live.gross_minor}
                inclusive={draft.pricesIncludeTax} onInclusive={on => set('pricesIncludeTax', on)} />
            </Sheet>
          }
          rail={
            <RailSection title={t('external.original')}>
              <p className="text-2xs text-ink-4">{t('external.originalHelp')}</p>
              {fileName && (
                <p className="flex items-center gap-1.5 text-xs text-ink-2 min-w-0">
                  <Paperclip size={12} className="shrink-0" /> <span className="truncate">{fileName}</span>
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                <label className="cursor-pointer px-3 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover focus-within:ring-1 focus-within:ring-focus">
                  {fileName ? t('external.replace') : t('external.pick')}
                  <input type="file" accept="application/pdf,image/png,image/jpeg" aria-label={t('external.pick')} className="sr-only"
                    onChange={e => { pick(e.target.files?.[0]); e.target.value = '' }} />
                </label>
                {fileName && (
                  <button type="button" onClick={() => { setFile(null); setDropFile(true) }}
                    className="px-3 py-2 rounded-lg text-xs font-semibold text-danger hover:bg-danger/10">
                    {t('external.remove')}
                  </button>
                )}
              </div>
            </RailSection>
          }
        />
      </div>
    </div>
  )
}
