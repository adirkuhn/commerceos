import { DocumentExchangeRate, ExchangeRateMissing, isRateMissing } from '../fx/DocumentExchangeRate'
import { useShopCurrency } from '../fx/hooks/useShopCurrency'
import { useShopCurrencies } from '../fx/hooks/useShopCurrencies'
import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ArrowLeft, Copy, FileUp, RotateCw, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { listLedgerAccounts, listVatCodes } from '../bookkeeping/api'
import type { LedgerAccount, VatCode } from '../bookkeeping/types'
import { SearchSelect } from '../components/common/SearchSelect'
import { useConfirm } from '../components/common/useConfirm'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { useDateFormat } from '../format/DateFormatProvider'
import { parseQuantity } from '../invoices/numbers'
import { lineAmountE4, parseUnitPrice, unitPriceFields } from './unitPrice'
import { incomingTotals, selfAssessed } from './totals'
import { listSuppliers } from '../suppliers/api'
import type { Supplier } from '../suppliers/types'
import {
  addIncomingFile, bookIncoming, chooseReadLines, setIncomingExchangeRate, deleteIncoming, deleteIncomingFile, getIncoming, ignoreIncomingSender, listIncomingDuplicates, readIncomingAgain, reopenIncoming,
  supplierFromReading, supplierHints, supplierSuggestions, updateIncoming,
} from './api'
import { IncomingDuplicates } from './IncomingDuplicates'
import { FieldLabel, FieldRemarks, unsureRing } from './Remarks'
import { IncomingReadingPanel } from './IncomingReadingPanel'
import { IncomingLineChoice } from './IncomingLineChoice'
import { ReceivedEmail } from './ReceivedEmail'
import { applyHints, dueFromTerm, isReading, lineOriginsOf, markOf, mergeReading, readingField, FORM_FIELDS } from './reading'
import { IncomingFilePreview } from './IncomingFilePreview'
import { IncomingDetails } from './IncomingDetails'
import { IncomingLines, lineDraftFrom, type LineDraft } from './IncomingLines'
import { TotalsList } from './TotalsList'
import { IncomingPayments } from './IncomingPayments'
import { IncomingDelivery } from './IncomingDelivery'
import { CustomFieldsPanel } from '../customfields/CustomFieldsPanel'
import { BookedAs } from '../journal/BookedAs'
import { CreditNoteBadge, IncomingStateBadge } from './IncomingStateBadge'
import { KINDS, type IncomingDocument, type IncomingDuplicate, type IncomingInput, type IncomingKind, type ReadingMark, type SupplierSuggestion } from './types'
import { showApiError } from '../components/common/errorToast'

const COST_TYPES = new Set(['expenses', 'cost_of_sales', 'fixed_assets'])

interface Form {
  kind: IncomingKind
  supplier_id: string | null
  reference: string
  corrects_reference: string
  document_date: string
  due_date: string
  currency: string
  prices_include_tax: boolean
  notes: string
  lines: LineDraft[]
}

function formOf(d: IncomingDocument, language: string): Form {
  return {
    kind: d.kind, supplier_id: d.supplier_id ?? null, reference: d.reference, corrects_reference: d.corrects_reference ?? '',
    document_date: d.document_date ?? '', due_date: d.due_date ?? '',
    currency: d.currency, prices_include_tax: d.prices_include_tax, notes: d.notes, lines: d.lines.map(l => lineDraftFrom(l, language)),
  }
}

// The input a form saves as, or null while a number does not read.
function inputOf(f: Form): IncomingInput | null {
  const lines = []
  for (const l of f.lines) {
    const q = parseQuantity(l.quantity)
    const p = parseUnitPrice(l.price)
    if (q === null || p === null) return null
    lines.push({ description: l.description, quantity_milli: q, ...unitPriceFields(p), vat_code_id: l.vat_code_id, ledger_account_id: l.ledger_account_id })
  }
  return {
    kind: f.kind, supplier_id: f.supplier_id, reference: f.reference, corrects_reference: f.kind === 'credit_note' ? f.corrects_reference : '',
    document_date: f.document_date || null, due_date: f.due_date || null,
    currency: f.currency, prices_include_tax: f.prices_include_tax, notes: f.notes, lines: f.kind === 'general' ? [] : lines,
  }
}

type SaveState = 'idle' | 'saving' | 'saved' | { error: string }

type FormField = typeof FORM_FIELDS[number]

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

// makeAssetPath opens a new fixed asset for a booked line: its
// description, its amount before VAT and the document's date.
export function makeAssetPath(doc: IncomingDocument, line: LineDraft, index: number, codes: VatCode[], pricesIncludeTax: boolean): string {
  const qty = parseQuantity(line.quantity) ?? 0
  const price = parseUnitPrice(line.price) ?? 0
  let net = lineAmountE4(qty, price)
  const rate = codes.find(c => c.id === line.vat_code_id)?.rate_basis_points ?? 0
  if (pricesIncludeTax && rate > 0) net = Math.round((net * 10000) / (10000 + rate))
  const q = new URLSearchParams({ document: doc.id, position: String(index), name: line.description, cost: String(net),
    ...(doc.document_date ? { date: doc.document_date } : {}) })
  return `/assets/new?${q}`
}

// How often a page asks whether a file has been read yet.
const READING_POLL_MS = 2500

// An incoming document (/incoming/<id>): its file next to its details.
// A draft saves itself as it is typed in; booking fixes it, and a booked
// purchase invoice or receipt takes the payments made for it.
export function IncomingDocumentPage({ token, id, onBack, onOpen, canMakeAssets = false, canIgnoreSender = false }: {
  token: string
  id: string
  onBack: () => void
  onOpen: (id: string) => void
  /** Owners and admins make fixed assets of a booked document's lines. */
  canMakeAssets?: boolean
  /** The role guard lets this user ignore a mailed draft's sender. */
  canIgnoreSender?: boolean
}) {
  const { t, i18n } = useTranslation(['incoming', 'common'])
  const { formatDate } = useDateFormat()
  const { confirm, confirmDialog } = useConfirm()
  const navigate = useNavigate()
  const [doc, setDoc] = useState<IncomingDocument | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [error, setError] = useState('')
  const [rateMissing, setRateMissing] = useState(false)
  const shopCurrency = useShopCurrency(token)
  const shopCurrencies = useShopCurrencies(token)
  const [save, setSave] = useState<SaveState>('idle')
  const [codes, setCodes] = useState<VatCode[]>([])
  const [accounts, setAccounts] = useState<LedgerAccount[]>([])
  const [suppliers, setSuppliers] = useState<Supplier[]>([])
  const [dups, setDups] = useState<IncomingDuplicate[]>([])
  // dupsRead: bump to read the pairs to merge again (the reading changed the document).
  const [dupsRead, setDupsRead] = useState(0)
  const [shownFile, setShownFile] = useState<string | null>(null)
  const [readingBusy, setReadingBusy] = useState(false)
  // Suppliers here with the name of the sender read, for the reading they
  // were asked for (key).
  const [suggested, setSuggested] = useState<{ key: string, list: SupplierSuggestion[] }>({ key: '', list: [] })
  // The lines editor is open in place of the lines as they read; a draft
  // without lines opens with it.
  const [linesOpen, setLinesOpen] = useState<boolean | null>(null)
  // Fields filled in from the supplier's earlier documents as it was picked.
  const [hinted, setHinted] = useState<Set<'due_date' | 'line_categories'>>(new Set())
  const dirty = useRef(false)
  // The form as on screen, for a reading that comes in while it changes.
  const formNow = useRef(form)
  useEffect(() => { formNow.current = form }, [form])
  const fieldId = useId()
  const filePicker = useRef<HTMLInputElement>(null)

  const show = useCallback((d: IncomingDocument) => {
    // A draft opened without lines starts in the lines editor and stays
    // there while lines are added, until Done.
    setLinesOpen(open => open ?? (d.lines.length === 0 ? true : null))
    setDoc(d)
    setForm(formOf(d, i18n.language))
    dirty.current = false
  }, [i18n.language])

  useEffect(() => {
    let live = true
    getIncoming(token, id).then(d => { if (live) show(d) }).catch(e => { if (live) setError(apiErrorText(e) ?? t('doc.loadFailed')) })
    listIncomingDuplicates(token, id).then(l => { if (live) setDups(l) }).catch(showApiError)
    listVatCodes(token).then(l => { if (live) setCodes(l.filter(c => c.kind === 'purchase' && c.active)) }).catch(showApiError)
    listLedgerAccounts(token).then(l => { if (live) setAccounts(l.filter(a => COST_TYPES.has(a.type))) }).catch(showApiError)
    listSuppliers(token).then(l => { if (live) setSuppliers(l) }).catch(showApiError)
    return () => { live = false }
  }, [token, id, show, t])

  // A draft saves itself shortly after the last change.
  useEffect(() => {
    if (!form || !doc || doc.status !== 'draft' || !dirty.current) return
    const input = inputOf(form)
    if (!input) return
    const timer = setTimeout(() => {
      setSave('saving')
      updateIncoming(token, id, input)
        .then(d => { setDoc(d); dirty.current = false; setSave('saved') })
        .catch(e => setSave({ error: apiErrorText(e) ?? '' }))
    }, 600)
    return () => clearTimeout(timer)
  }, [form, doc, token, id])

  const change = (patch: Partial<Form>) => {
    dirty.current = true
    setForm(f => f ? { ...f, ...patch } : f)
  }

  // While the file is being read, ask again now and then; what the
  // reading filled in joins the form, except what the user typed meanwhile.
  useEffect(() => {
    if (!doc || !isReading(doc.reading)) return
    const before = formOf(doc, i18n.language)
    const timer = setTimeout(() => {
      getIncoming(token, id).then(d => {
        if (isReading(d.reading)) { setDoc(cur => cur && { ...cur, reading: d.reading }); return }
        // Lines the reading filled into an empty draft show as read, like
        // a draft opened with lines; lines typed meanwhile keep the editor.
        const typedLines = JSON.stringify(formNow.current?.lines ?? before.lines) !== JSON.stringify(before.lines)
        if (before.lines.length === 0 && d.lines.length > 0 && !typedLines) setLinesOpen(null)
        setDoc(d)
        setForm(f => f ? mergeReading(f, before, formOf(d, i18n.language)) : formOf(d, i18n.language))
        listIncomingDuplicates(token, id).then(setDups).catch(showApiError)
        setDupsRead(n => n + 1)
      }).catch(showApiError)
    }, READING_POLL_MS)
    return () => clearTimeout(timer)
  }, [doc, token, id, i18n.language])

  // A sender read that would become a new supplier may have the name of
  // one here: ask which, while the draft has no supplier.
  const docReading = doc?.reading
  const suggestKey = doc?.status === 'draft' && !form?.supplier_id && docReading?.status === 'done' && docReading.supplier.name
    ? `${docReading.read_at ?? ''}|${docReading.supplier.name}` : ''
  useEffect(() => {
    if (!suggestKey) return
    let live = true
    supplierSuggestions(token, id)
      .then(list => { if (live) setSuggested({ key: suggestKey, list }) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? '') })
    return () => { live = false }
  }, [token, id, suggestKey])
  const suggestions = suggestKey && suggested.key === suggestKey ? suggested.list : []

  // Picking a supplier fills in what its earlier documents and payment
  // term say, where the user left it empty.
  function pickSupplier(supplierId: string | null) {
    change({ supplier_id: supplierId })
    if (!supplierId || !form || form.kind === 'general') return
    supplierHints(token, supplierId, form.kind).then(h => {
      setForm(f => {
        if (!f || f.supplier_id !== supplierId) return f
        const lines = applyHints(f.lines, h)
        const due = f.due_date ? '' : dueFromTerm(f.document_date, h.payment_term_days)
        if (!lines.changed && !due) return f
        dirty.current = true
        setHinted(s => new Set([...s, ...(lines.changed ? ['line_categories' as const] : []), ...(due ? ['due_date' as const] : [])]))
        return { ...f, lines: lines.lines, due_date: due || f.due_date }
      })
    }).catch(showApiError)
  }

  async function readAgain() {
    setReadingBusy(true)
    setError('')
    try {
      const reading = await readIncomingAgain(token, id)
      setDoc(d => d && { ...d, reading })
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    } finally {
      setReadingBusy(false)
    }
  }

  async function makeSupplier() {
    setReadingBusy(true)
    try {
      await act(async () => {
        const d = await supplierFromReading(token, id)
        listSuppliers(token).then(setSuppliers).catch(showApiError)
        return d
      })
    } finally {
      setReadingBusy(false)
    }
  }

  // Takes the supplier here of the sender's name instead of making one.
  async function takeSuggested(supplierId: string) {
    setReadingBusy(true)
    try {
      await act(() => supplierFromReading(token, id, supplierId))
    } finally {
      setReadingBusy(false)
    }
  }

  // Takes a new reading's other lines, or keeps the document's own.
  async function chooseLines(use: 'mine' | 'reading') {
    setReadingBusy(true)
    try {
      await act(() => chooseReadLines(token, id, use))
    } finally {
      setReadingBusy(false)
    }
  }

  const live = useMemo(() => {
    if (!form) return null
    const lines = form.lines.flatMap(l => {
      const q = parseQuantity(l.quantity)
      const p = parseUnitPrice(l.price)
      if (q === null || p === null) return []
      const code = codes.find(c => c.id === l.vat_code_id)
      return [{ quantity_milli: q, unit_price_e4: p, vat_rate_basis_points: code?.rate_basis_points ?? 0, self_assessed: selfAssessed(code?.boxes) }]
    })
    return incomingTotals(lines, form.prices_include_tax)
  }, [form, codes])

  async function act(run: () => Promise<IncomingDocument | void>) {
    setError('')
    setRateMissing(false)
    try {
      const d = await run()
      if (d) show(d)
    } catch (e) {
      if (isRateMissing(e)) setRateMissing(true)
      else setError(apiErrorText(e) ?? '')
    }
  }

  async function book() {
    const input = form && inputOf(form)
    await act(async () => {
      if (input && dirty.current) await updateIncoming(token, id, input)
      return bookIncoming(token, id)
    })
  }

  async function unbook() {
    if (!(await confirm({ title: t('doc.confirmUnbook'), confirmLabel: t('doc.unbook') }))) return
    await act(() => reopenIncoming(token, id))
  }

  async function remove() {
    if (!(await confirm({ title: t('doc.confirmDelete'), confirmLabel: t('doc.delete'), destructive: true }))) return
    try {
      await deleteIncoming(token, id)
      onBack()
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  async function ignoreSender() {
    if (!doc?.email) return
    if (!(await confirm({ title: t('email.confirmIgnore', { from: doc.email.from }), confirmLabel: t('email.ignoreSender'), destructive: true }))) return
    try {
      await ignoreIncomingSender(token, id)
      onBack()
    } catch (e) {
      setError(apiErrorText(e) ?? '')
    }
  }

  if (!doc || !form) {
    return <div className="p-6 text-xs text-ink-4">{error ? <span role="alert" className="text-danger">{error}</span> : t('common:status.loading')}</div>
  }

  const draft = doc.status === 'draft'
  const payable = form.kind !== 'general'
  const files = doc.attachments
  // The shop's currencies, and the document's own when the shop has no rate for it.
  const currencyChoices = [...new Set([...shopCurrencies, form.currency].filter(Boolean))].sort()
  const current = files.find(f => f.id === shownFile) ?? files[0]
  const supplierOptions = [{ id: '', label: t('doc.noSupplier') }, ...suppliers.map(s => ({ id: s.id, label: s.name }))]
  const label = 'block text-2xs font-medium text-ink-4 mb-0.5'
  const base = formOf(doc, i18n.language)
  const mark = (f: FormField): ReadingMark | null => draft ? markOf(doc.reading, readingField(f), same(form[f], base[f])) : null
  const linesUnchanged = same(form.lines, base.lines)
  const linesMark = draft ? markOf(doc.reading, 'lines', linesUnchanged) : null
  const categoriesMark = draft ? (markOf(doc.reading, 'line_categories', linesUnchanged) ?? (hinted.has('line_categories') ? 'memory' : null)) : null
  const lineOrigins = lineOriginsOf(draft ? doc.reading : null, form.lines, base.lines)
  // Each line says where it came from; the marks of all of them together
  // are for a reading that did not keep that.
  const perLine = lineOrigins.some(Boolean)
  const remarks = (f: FormField) => <FieldRemarks reading={doc.reading} field={readingField(f)} mark={f === 'due_date' ? dueMark : mark(f)} />
  const dueMark = mark('due_date') ?? (draft && hinted.has('due_date') ? 'memory' : null)
  // A field reads as its value and shows it is one to change on hover and while typed in.
  const input = 'w-full min-w-0 rounded-md border border-transparent bg-transparent px-2 py-1.5 text-xs text-ink hover:border-line focus:border-line focus:bg-raised disabled:hover:border-transparent disabled:px-0'
  const row = 'grid grid-cols-[8.5rem_minmax(0,1fr)] items-center gap-x-3'
  // A draft's file can be read (again) once it is not being read already.
  const canRead = draft && files.length > 0 && doc.reading?.status !== 'pending'
  const editing = draft && payable && (linesOpen ?? doc.lines.length === 0)
  // The AI connection reads one document a few times at most; past that,
  // reading again (e.g. after adding a file) uses the rules only.
  const aiReads = doc.reading?.ai_reads ?? 0
  const aiReadsMax = doc.reading?.ai_reads_max ?? 0
  const aiUsedUp = aiReadsMax > 0 && aiReads >= aiReadsMax

  return (
    <div className="flex flex-col h-full">
      {confirmDialog}
      <header className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={onBack} className="flex items-center gap-1 text-xs text-ink-3 hover:text-ink">
          <ArrowLeft size={13} /> {t('doc.back')}
        </button>
        <h1 className="text-sm font-semibold text-ink">{doc.reference || t(`kind.${doc.kind}`)}</h1>
        {doc.kind === 'credit_note' && <CreditNoteBadge />}
        <IncomingStateBadge doc={doc} />
        <span className="text-2xs text-ink-4" aria-live="polite">
          {save === 'saving' ? t('doc.saving') : save === 'saved' ? t('doc.saved') : typeof save === 'object' ? <span role="alert" className="text-danger">{t('doc.saveFailed', { error: save.error })}</span> : null}
        </span>
        <div className="ml-auto flex items-center gap-2">
          {canRead && aiReads > 0 && (
            <span id="incoming-ai-reads" className="text-2xs text-ink-4">
              {t(aiUsedUp ? 'reading.aiReadsUsedUp' : 'reading.aiReads', { used: aiReads, max: aiReadsMax })}
            </span>
          )}
          {canRead && (
            <button type="button" onClick={() => { void readAgain() }} disabled={readingBusy} data-testid="incoming-read-again"
              aria-describedby={aiReads > 0 ? 'incoming-ai-reads' : undefined}
              className="flex items-center gap-1 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50">
              <RotateCw size={13} aria-hidden /> {t('reading.again')}
            </button>
          )}
          {draft && (
            <button type="button" onClick={() => { void remove() }}
              className="flex items-center gap-1 px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-danger hover:bg-hover">
              <Trash2 size={13} /> {t('doc.delete')}
            </button>
          )}
          {draft
            ? <button type="button" onClick={() => { void book() }} className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover">{t('doc.book')}</button>
            : <button type="button" onClick={() => { void unbook() }} disabled={doc.payments.length > 0} title={doc.payments.length > 0 ? t('doc.unbookHasPayments') : undefined}
                className="px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50">{t('doc.unbook')}</button>}
        </div>
      </header>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger border-b border-line">{error}</p>}
      {rateMissing && <div className="px-5 py-2 border-b border-line"><ExchangeRateMissing currency={doc.currency} /></div>}
      {doc.email && <ReceivedEmail email={doc.email}
        onIgnore={canIgnoreSender && draft && doc.payments.length === 0 ? () => { void ignoreSender() } : undefined} />}
      {dups.length > 0 && (
        <div role="status" className="px-5 py-2 border-b border-line bg-warning/10 text-xs text-ink-2 flex flex-wrap items-center gap-2" data-testid="incoming-duplicates">
          <Copy size={13} className="text-warning" aria-hidden />
          <span className="font-medium">{t('duplicate.title')}</span>
          {dups.map(d => (
            <button key={d.id} type="button" onClick={() => onOpen(d.id)} className="underline hover:text-ink">
              {d.reference || t(`kind.${d.kind}`)}{d.document_date ? ` · ${formatDate(d.document_date)}` : ''} ({d.reasons.map(r => t(`duplicate.${r}`)).join(', ')})
            </button>
          ))}
        </div>
      )}
      <IncomingDuplicates token={token} only={id} reload={dupsRead} onMerged={(keepId, dropId) => {
        if (dropId === id) { onOpen(keepId); return }
        getIncoming(token, id).then(show).catch(showApiError)
        listIncomingDuplicates(token, id).then(setDups).catch(showApiError)
      }} onNotDuplicate={() => { listIncomingDuplicates(token, id).then(setDups).catch(showApiError) }} />
      {doc.reading && (
        <IncomingReadingPanel reading={doc.reading} hasSupplier={!!form.supplier_id} grossMinor={payable ? live?.gross_minor ?? null : null}
          currency={form.currency} draft={draft} busy={readingBusy} onMakeSupplier={() => { void makeSupplier() }}
          suggestions={suggestions} onUseSupplier={sid => { void takeSuggested(sid) }} />
      )}
      <div className="flex-1 overflow-auto lg:grid lg:grid-cols-2 lg:overflow-hidden">
        <section aria-label={t('files.title')} className="flex flex-col border-b lg:border-b-0 lg:border-r border-line min-h-72 lg:min-h-0">
          <div className="flex flex-wrap items-center gap-2 px-4 py-2 border-b border-line text-xs">
            {files.map(f => (
              <span key={f.id} className="flex items-center gap-1">
                <button type="button" onClick={() => setShownFile(f.id)} aria-pressed={current?.id === f.id}
                  className={current?.id === f.id ? 'font-medium text-ink' : 'text-ink-3 hover:text-ink'}>{f.file_name}</button>
                {f.from_purchase_order && <span className="text-2xs text-ink-4">({t('files.fromOrder')})</span>}
                {draft && !f.from_purchase_order && (
                  <button type="button" aria-label={t('files.remove', { name: f.file_name })} className="text-ink-4 hover:text-danger"
                    onClick={() => { void act(() => deleteIncomingFile(token, id, f.id)) }}><Trash2 size={11} /></button>
                )}
              </span>
            ))}
            {draft && (
              <>
                <input ref={filePicker} type="file" hidden accept="application/pdf,image/png,image/jpeg,.xml,application/xml,text/xml" data-testid="incoming-add-file"
                  onChange={e => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void act(() => addIncomingFile(token, id, f)) }} />
                <button type="button" onClick={() => filePicker.current?.click()} className="ml-auto flex items-center gap-1 text-accent hover:underline">
                  <FileUp size={12} /> {t('files.add')}
                </button>
              </>
            )}
          </div>
          <div className="flex-1 min-h-0">
            {current
              ? <IncomingFilePreview token={token} documentId={id} file={current} />
              : <p className="p-6 text-xs text-ink-4">{t('files.none')}</p>}
          </div>
        </section>
        <div className="lg:overflow-auto p-5 space-y-5">
          {!draft && <p className="text-2xs text-ink-4">{t('doc.fixed')}</p>}
          <div className="space-y-1" data-testid="incoming-fields">
            <div className={row}>
              <FieldLabel htmlFor={`${fieldId}-kind`} text={t('doc.kind')}>{remarks('kind')}</FieldLabel>
              <select id={`${fieldId}-kind`} value={form.kind} disabled={!draft} onChange={e => change({ kind: e.target.value as IncomingKind })} className={input + unsureRing(mark('kind'))}>
                {KINDS.map(k => <option key={k} value={k}>{t(`kind.${k}`)}</option>)}
              </select>
            </div>
            <div className={row}>
              <FieldLabel text={t('doc.supplier')}>{remarks('supplier_id')}</FieldLabel>
              {draft
                ? <SearchSelect value={form.supplier_id ?? ''} options={supplierOptions} onChange={v => pickSupplier(v || null)}
                    label={t('doc.supplier')} searchLabel={t('doc.findSupplier')} noMatches={t('doc.noMatches')}
                    invalid={(form.kind === 'purchase_invoice' || form.kind === 'credit_note') && !form.supplier_id} className={input + unsureRing(mark('supplier_id'))} />
                : <EntityHoverCard type="supplier" id={doc.supplier_id}><span className="text-xs text-ink">{doc.supplier_name || '—'}</span></EntityHoverCard>}
            </div>
            <div className={row}>
              <FieldLabel htmlFor={`${fieldId}-reference`} title={t('doc.referenceHint')} text={t('doc.reference')}>{remarks('reference')}</FieldLabel>
              <input id={`${fieldId}-reference`} value={form.reference} disabled={!draft} onChange={e => change({ reference: e.target.value })} className={input + unsureRing(mark('reference'))} />
            </div>
            {form.kind === 'credit_note' && (
              <div className={row}>
                <FieldLabel htmlFor={`${fieldId}-corrects`} title={t('doc.correctsReferenceHint')} text={t('doc.correctsReference')} />
                <input id={`${fieldId}-corrects`} value={form.corrects_reference} maxLength={100} disabled={!draft} placeholder={draft ? t('doc.correctsReferencePlaceholder') : undefined}
                  onChange={e => change({ corrects_reference: e.target.value })} className={input} />
              </div>
            )}
            <div className={row}>
              <FieldLabel htmlFor={`${fieldId}-date`} text={t('doc.date')}>{remarks('document_date')}</FieldLabel>
              <input id={`${fieldId}-date`} type="date" value={form.document_date} disabled={!draft} onChange={e => change({ document_date: e.target.value })} className={input + unsureRing(mark('document_date'))} />
            </div>
            {payable && (
              <div className={row}>
                <FieldLabel htmlFor={`${fieldId}-due`} text={t('doc.due')}>{remarks('due_date')}</FieldLabel>
                <input id={`${fieldId}-due`} type="date" value={form.due_date} disabled={!draft} onChange={e => { setHinted(s => { const n = new Set(s); n.delete('due_date'); return n }); change({ due_date: e.target.value }) }} className={input + unsureRing(dueMark)} />
              </div>
            )}
            {!payable && (
              <div className={row}>
                <FieldLabel htmlFor={`${fieldId}-currency`} text={t('doc.currency')}>{remarks('currency')}</FieldLabel>
                <select id={`${fieldId}-currency`} value={form.currency} disabled={!draft} onChange={e => change({ currency: e.target.value })} className={input + unsureRing(mark('currency'))}>
                  {currencyChoices.map(c => <option key={c} value={c}>{c}</option>)}
                </select>
              </div>
            )}
            {doc.purchase_order_id && (
              <p className="pt-1 text-xs text-ink-3">
                {t('doc.purchaseOrder')}: <EntityHoverCard type="purchase-order" id={doc.purchase_order_id}>
                  <Link to={`/procurement/${encodeURIComponent(doc.purchase_order_id)}`} className="text-accent hover:underline">{t('files.fromOrder')}</Link>
                </EntityHoverCard>
              </p>
            )}
            {doc.purchase_order_id && doc.kind === 'purchase_invoice' && (
              <IncomingDelivery token={token} doc={doc} draft={draft}
                onChange={deliveryId => setDoc(cur => cur && { ...cur, delivery_id: deliveryId })} />
            )}
          </div>
          <CustomFieldsPanel token={token} entity="incoming_document" entityId={doc.id} fixed={!draft} />
          {payable && (
            <>
              {draft && doc.reading?.line_choice && (
                <IncomingLineChoice mine={doc.lines} mineGross={doc.totals.gross_minor} choice={doc.reading.line_choice} currency={doc.currency}
                  busy={readingBusy} onKeep={() => { void chooseLines('mine') }} onUse={() => { void chooseLines('reading') }} />
              )}
              {((linesMark && !perLine) || (categoriesMark && (!perLine || hinted.has('line_categories')))) && (
                <div className="flex gap-3 -mb-3" data-testid="incoming-lines-marks">
                  {linesMark && !perLine && <FieldLabel text={t('reading.lines')}><FieldRemarks reading={doc.reading} field="lines" mark={linesMark} /></FieldLabel>}
                  {categoriesMark && <FieldLabel text={t('reading.categories')}><FieldRemarks reading={doc.reading} field="line_categories" mark={categoriesMark} /></FieldLabel>}
                </div>
              )}
              {editing
                ? (
                  <section aria-label={t('lines.title')} data-testid="incoming-lines-editor" className="space-y-3 rounded-lg border border-accent/40 p-3">
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-ink-2">
                      <div className="flex items-center gap-2">
                        <FieldLabel htmlFor={`${fieldId}-currency`} text={t('doc.currency')}>{remarks('currency')}</FieldLabel>
                        <select id={`${fieldId}-currency`} value={form.currency} onChange={e => change({ currency: e.target.value })}
                          className={`rounded-md border border-line bg-raised px-2 py-1 text-xs text-ink${unsureRing(mark('currency'))}`}>
                          {currencyChoices.map(c => <option key={c} value={c}>{c}</option>)}
                        </select>
                      </div>
                      <div className="flex items-center gap-2">
                        <input id={`${fieldId}-vat`} type="checkbox" checked={form.prices_include_tax} onChange={e => change({ prices_include_tax: e.target.checked })} />
                        <label htmlFor={`${fieldId}-vat`}>{t('doc.includesVat')}</label>
                        <span className="inline-flex items-center gap-1">{remarks('prices_include_tax')}</span>
                      </div>
                      {form.lines.length > 0 && (
                        <button type="button" onClick={() => setLinesOpen(false)}
                          className="ml-auto px-3 py-1 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover">{t('lines.done')}</button>
                      )}
                    </div>
                    <IncomingLines lines={form.lines} origins={lineOrigins} unsure={doc.reading?.marks.lines === 'unsure'} onChange={lines => change({ lines })} codes={codes} accounts={accounts} currency={form.currency} readOnly={false} />
                    {live && form.lines.length > 0 && <TotalsList totals={live} currency={form.currency} creditNote={form.kind === 'credit_note'} />}
                  </section>
                )
                : (
                  <IncomingDetails lines={form.lines} origins={lineOrigins} unsure={doc.reading?.marks.lines === 'unsure'} codes={codes} accounts={accounts}
                    currency={form.currency} totals={live} creditNote={form.kind === 'credit_note'}
                    prices={<>
                      <span>{form.currency}</span>{remarks('currency')}
                      <span aria-hidden>·</span>
                      <span>{t(form.prices_include_tax ? 'doc.includesVat' : 'doc.excludesVat')}</span>{remarks('prices_include_tax')}
                    </>}
                    onOpen={draft ? () => setLinesOpen(true) : undefined}
                    onMakeAsset={doc.status === 'booked' && doc.kind !== 'credit_note' && canMakeAssets
                      ? i => navigate(makeAssetPath(doc, form.lines[i], i, codes, form.prices_include_tax)) : undefined} />
                )}
              <DocumentExchangeRate shopCurrency={shopCurrency} currency={doc.currency} rate={doc.exchange_rate ?? null}
                grossInShop={doc.gross_in_shop_currency ?? null} action="booked"
                onSave={draft ? async r => { show(await setIncomingExchangeRate(token, id, r)) } : undefined} />
              <IncomingPayments token={token} doc={doc} onChange={show} />
              {doc.status === 'booked' && (
                <BookedAs token={token} sourceType="incoming_document" sourceId={doc.id} currency={doc.currency} date={doc.document_date} version={doc.updated_at} />
              )}
            </>
          )}
          <label className="block">
            <span className={label}>{t('doc.notes')}</span>
            <textarea value={form.notes} disabled={!draft} rows={3} onChange={e => change({ notes: e.target.value })}
              className="w-full rounded-md border border-line bg-raised px-2 py-1.5 text-xs text-ink disabled:bg-transparent disabled:border-transparent disabled:px-0" />
          </label>
        </div>
      </div>
    </div>
  )
}
