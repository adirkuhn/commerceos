import { Fragment, useCallback, useEffect, useState } from 'react'
import clsx from 'clsx'
import { AlertTriangle, ChevronDown, ChevronRight, Download, Lock, LockOpen } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { Dialog } from '../../components/common/Dialog'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { backdrop, errorCodeText, input, overlay, panel, primary, secondary } from '../../bank/ui'
import { BooksHeader, type BooksTab } from '../BooksHeader'
import { sourcePath } from '../posting'
import type { PostingSourceType } from '../types'
import { exportIcp, exportVatReturn, fileVatCorrection, fileVatReturn, fileVatReturnsElsewhere, getIcp, getVatReturn, listBoxLines, listVatReturns } from './api'
import { OssView } from './OssView'
import { useLookupAvailability } from '../../lookups/useLookupAvailability'
import { TURNOVER_ONLY, VAT_ONLY, type IcpLine, type IcpListing, type VatBoxes, type VatBoxLine, type VatBoxName, type VatPeriodRef, type VatReturn, type VatReturnStatus, type VatReturnSummary } from './types'

const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label text-left'
const DOC_LANGS = ['nl', 'en', 'pt-BR'] as const

// Whole euros of a box, shown like any amount.
function Euros({ n }: { n: number }) {
  return <Money minor={n * 100} currency="EUR" />
}

// StatusBadge: elsewhere marks a filed return filed outside CommerceOS.
export function StatusBadge({ status, elsewhere = false }: { status: VatReturnStatus; elsewhere?: boolean }) {
  const { t } = useTranslation('journal')
  return (
    <span className={clsx('inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-2xs font-medium whitespace-nowrap',
      status === 'filed' ? 'bg-hover text-ink-3' : status === 'due' ? 'bg-warning/10 text-warning' : 'bg-success/10 text-success')}>
      {status === 'filed' ? <Lock size={11} /> : <LockOpen size={11} />} {status === 'filed' && elsewhere ? t('vat.status.filedElsewhere') : t(`vat.status.${status}`)}
    </span>
  )
}

export type VatSub = 'returns' | 'oss'

function SubNav({ sub, onSub }: { sub: VatSub; onSub: (s: VatSub) => void }) {
  const { t } = useTranslation('journal')
  return (
    <div className="flex gap-2 px-5 py-2 border-b border-line">
      {(['returns', 'oss'] as const).map(s => (
        <button key={s} type="button" aria-current={s === sub ? 'page' : undefined} onClick={() => onSub(s)}
          className={clsx('px-2.5 py-1 rounded-md text-xs font-medium', s === sub ? 'bg-hover text-ink' : 'text-ink-4 hover:text-ink-2')}>
          {t(`vat.sub.${s}`)}
        </button>
      ))}
    </div>
  )
}

// VAT (/bookkeeping/vat): the VAT returns per period, newest first, and
// the one-stop shop (/bookkeeping/vat/oss); a period's return at
// /bookkeeping/vat/<id>. Owners and admins file; everyone reads. Only the
// owner marks the returns filed before CommerceOS.
export function VatView({ token, canPost, isOwner, path, onTab, navigate }: {
  token: string
  canPost: boolean
  isOwner: boolean
  // path is what follows /bookkeeping/vat: '', 'oss' or a period id.
  path: string
  onTab: (tab: BooksTab) => void
  navigate: (to: string) => void
}) {
  const sub: VatSub = path === 'oss' ? 'oss' : 'returns'
  const onSub = (s: VatSub) => navigate(s === 'oss' ? '/bookkeeping/vat/oss' : '/bookkeeping/vat')
  return (
    <div className="flex flex-col h-full overflow-auto">
      <BooksHeader tab="vat" onTab={onTab} />
      <SubNav sub={sub} onSub={onSub} />
      {sub === 'oss' && <OssView token={token} canPost={canPost} />}
      {sub === 'returns' && path === '' && (
        <ReturnsList token={token} isOwner={isOwner} onOpen={id => navigate(`/bookkeeping/vat/${encodeURIComponent(id)}`)} />
      )}
      {sub === 'returns' && path !== '' && (
        <ReturnPage key={path} token={token} id={path} canPost={canPost} onBack={() => navigate('/bookkeeping/vat')} navigate={navigate} />
      )}
    </div>
  )
}

function ReturnsList({ token, isOwner, onOpen }: { token: string; isOwner: boolean; onOpen: (id: string) => void }) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [list, setList] = useState<VatReturnSummary[] | null>(null)
  const [error, setError] = useState('')
  const [elsewhere, setElsewhere] = useState(false)
  // due: the ended, unfiled periods, newest first -- what can be marked.
  const due = list?.filter(r => r.status === 'due') ?? []
  useEffect(() => {
    let live = true
    listVatReturns(token)
      .then(l => { if (live) setList(l) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('loadFailed')) })
    return () => { live = false }
  }, [token, t])

  return (
    <div className="p-5 space-y-3">
      <div className="flex flex-wrap items-start gap-3">
        <p className="text-xs text-ink-4 flex-1 min-w-0">{t('vat.intro')}</p>
        {isOwner && due.length > 0 && (
          <button type="button" className={secondary} onClick={() => setElsewhere(true)}>{t('vat.elsewhere.action')}</button>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {list && list.length === 0 && <p className="py-8 text-center text-xs text-ink-3">{t('vat.none')}</p>}
      {list && list.length > 0 && (
        <div className="rounded-xl border border-line bg-raised overflow-hidden">
          <table className="w-full text-xs">
            <thead className="border-b border-line bg-sunken">
              <tr>
                <th className={TH}>{t('periods.period')}</th>
                <th className={TH}>{t('periods.status')}</th>
                <th className={`${TH} text-right`}>{t('vat.payable')}</th>
                <th className={TH}><span className="sr-only">{t('vat.correction')}</span></th>
              </tr>
            </thead>
            <tbody>
              {list.map(r => (
                <tr key={r.period.id} className="border-b border-line/60 last:border-0 hover:bg-hover cursor-pointer" onClick={() => onOpen(r.period.id)}>
                  <td className="px-3 py-2 whitespace-nowrap">
                    <button type="button" className="text-ink hover:underline" onClick={e => { e.stopPropagation(); onOpen(r.period.id) }}>
                      {formatDate(r.period.start_date)} – {formatDate(r.period.end_date)}
                    </button>
                  </td>
                  <td className="px-3 py-2"><StatusBadge status={r.status} elsewhere={r.filed_elsewhere} /></td>
                  <td className="px-3 py-2 text-right tabular-nums">
                    {r.filed_elsewhere
                      ? <span className="text-ink-4" title={t('vat.elsewhere.notPayable')}>—<span className="sr-only">{t('vat.elsewhere.notPayable')}</span></span>
                      : <Euros n={r.boxes.payable} />}
                  </td>
                  <td className="px-3 py-2">
                    {r.correction && (
                      <span className={clsx('inline-flex items-center gap-1 text-2xs', r.correction.needs_suppletie ? 'text-warning' : 'text-ink-4')}>
                        <AlertTriangle size={11} /> {r.correction.needs_suppletie ? t('vat.suppletieNeeded') : t('vat.correctionPending')}
                      </span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {elsewhere && due.length > 0 && (
        <FiledElsewhereDialog due={due} onClose={() => setElsewhere(false)}
          onConfirm={async through => {
            setList(await fileVatReturnsElsewhere(token, through))
            setElsewhere(false)
          }} />
      )}
    </div>
  )
}

// FiledElsewhereDialog asks for the last return the shop filed with its
// previous bookkeeping app; that period and every earlier one in due
// (newest first) are marked filed elsewhere and locked.
function FiledElsewhereDialog({ due, onClose, onConfirm }: {
  due: VatReturnSummary[]
  onClose: () => void
  onConfirm: (throughPeriodId: string) => Promise<void>
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [through, setThrough] = useState(due[0].period.id)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const at = Math.max(0, due.findIndex(r => r.period.id === through))
  const marked = due.slice(at)
  const chosen = marked[0].period
  const oldest = marked[marked.length - 1].period
  const range = (p: VatPeriodRef) => `${formatDate(p.start_date)} – ${formatDate(p.end_date)}`
  async function go() {
    setSaving(true)
    setError('')
    try {
      await onConfirm(through)
    } catch (e) {
      setError(apiErrorText(e) ?? t('vat.elsewhere.failed'))
      setSaving(false)
    }
  }
  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={t('vat.elsewhere.title')}>
      <div className={backdrop} onClick={onClose} />
      <div className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{t('vat.elsewhere.title')}</h3>
        <p className="text-xs text-ink-3">{t('vat.elsewhere.intro')}</p>
        <label className="block space-y-1 text-xs text-ink-3">
          <span>{t('vat.elsewhere.through')}</span>
          <select value={through} onChange={e => setThrough(e.target.value)} className={`${input} w-full`} disabled={saving}>
            {due.map(r => <option key={r.period.id} value={r.period.id}>{range(r.period)}</option>)}
          </select>
        </label>
        <p className="text-xs text-ink">
          {t('vat.elsewhere.count', { count: marked.length, from: formatDate(oldest.start_date), to: formatDate(chosen.end_date) })}
        </p>
        <p className="flex gap-1.5 rounded-lg border border-warning/50 bg-warning/5 p-2 text-xs text-ink-2">
          <Lock size={13} className="mt-0.5 shrink-0 text-warning" /> {t('vat.elsewhere.lock', { date: formatDate(chosen.end_date) })}
        </p>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('periods.cancel')}</button>
          <button type="button" onClick={go} disabled={saving} className={primary}><Lock size={13} /> {t('vat.elsewhere.confirm')}</button>
        </div>
      </div>
    </Dialog>
  )
}

function ReturnPage({ token, id, canPost, onBack, navigate }: {
  token: string
  id: string
  canPost: boolean
  onBack: () => void
  navigate: (to: string) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [ret, setRet] = useState<VatReturn | null>(null)
  const [icp, setIcp] = useState<IcpListing | null>(null)
  const [error, setError] = useState('')
  const [confirm, setConfirm] = useState<'file' | 'correction' | null>(null)
  const [lang, setLang] = useState<string>('nl')

  const load = useCallback(() => {
    getVatReturn(token, id).then(r => { setRet(r); setError('') }).catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
    getIcp(token, id).then(setIcp).catch(() => setIcp(null))
  }, [token, id, t])
  useEffect(load, [load])

  async function run(fn: () => Promise<unknown>) {
    try {
      await fn()
      setError('')
    } catch (e) {
      setError(apiErrorText(e) ?? t('vat.exportFailed'))
    }
  }

  if (!ret) {
    return error ? <p role="alert" className="px-5 py-3 text-xs text-danger">{error}</p> : null
  }
  const title = `${formatDate(ret.period.start_date)} – ${formatDate(ret.period.end_date)}`
  return (
    <div className="p-5 space-y-5">
      <div className="flex flex-wrap items-center gap-3">
        <button type="button" onClick={onBack} className="text-xs text-accent hover:underline">← {t('vat.back')}</button>
        <h2 className="text-sm font-semibold text-ink">{t('vat.returnTitle', { period: title })}</h2>
        <StatusBadge status={ret.status} elsewhere={ret.filed_elsewhere} />
        {ret.filed_at && (
          <span className="text-2xs text-ink-4">
            {t(ret.filed_elsewhere ? 'vat.elsewhere.markedOn' : 'vat.filedOn', { date: formatDate(ret.filed_at.slice(0, 10)) })}
          </span>
        )}
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <label className="text-2xs text-ink-4 flex items-center gap-1 whitespace-nowrap">{t('vat.docLang')}
            <select value={lang} onChange={e => setLang(e.target.value)} className={`${input} w-24`}>
              {DOC_LANGS.map(l => <option key={l} value={l}>{t(`vat.lang.${l}`)}</option>)}
            </select>
          </label>
          <button type="button" className={secondary} onClick={() => run(() => exportVatReturn(token, id, 'pdf', lang))}><Download size={13} /> PDF</button>
          <button type="button" className={secondary} onClick={() => run(() => exportVatReturn(token, id, 'csv', lang))}><Download size={13} /> CSV</button>
          {canPost && ret.status !== 'filed' && (
            <button type="button" className={primary} disabled={!ret.can_file} onClick={() => setConfirm('file')}><Lock size={13} /> {t('vat.file')}</button>
          )}
        </div>
      </div>
      {ret.blocked_code && ret.status !== 'filed' && <p className="text-xs text-ink-4">{errorCodeText(ret.blocked_code)}</p>}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      <p className="text-xs text-ink-4">
        {ret.filed_elsewhere ? t('vat.elsewhere.hint') : ret.status === 'filed' ? t('vat.filedHint') : t('vat.fileHint')}
      </p>

      <BoxesTable token={token} id={id} boxes={ret.boxes} payable={!ret.filed_elsewhere} navigate={navigate} />

      {ret.correction && (
        <section className={clsx('rounded-xl border p-3 space-y-2', ret.correction.needs_suppletie ? 'border-warning/50 bg-warning/5' : 'border-line bg-raised')}>
          <h3 className="flex items-center gap-1.5 text-xs font-semibold text-ink"><AlertTriangle size={13} /> {t('vat.correctionTitle')}</h3>
          <p className="text-xs text-ink-3">
            {t('vat.correctionIntro', { count: ret.correction.entries })}{' '}
            {ret.correction.needs_suppletie ? t('vat.suppletieHint') : t('vat.nextReturnHint')}
          </p>
          <BoxesTable token={token} id={id} boxes={ret.correction.boxes} correction navigate={navigate} />
          {canPost && <button type="button" className={primary} onClick={() => setConfirm('correction')}>{t('vat.fileCorrection')}</button>}
        </section>
      )}

      {ret.corrections.length > 0 && (
        <section className="space-y-2">
          <h3 className="text-xs font-semibold text-ink">{t('vat.filedCorrections')}</h3>
          <ul className="text-xs text-ink-3 space-y-1">
            {ret.corrections.map(c => (
              <li key={c.id}>{t('vat.filedOn', { date: formatDate(c.filed_at.slice(0, 10)) })} · {t('vat.payable')}: <Euros n={c.boxes.payable} /></li>
            ))}
          </ul>
        </section>
      )}

      {icp && <IcpSection token={token} id={id} icp={icp} navigate={navigate} />}

      {confirm && (
        <ConfirmDialog
          title={confirm === 'file' ? t('vat.fileTitle', { period: title }) : t('vat.correctionTitle')}
          body={confirm === 'file' ? t('vat.fileIntro') : t('vat.fileCorrectionIntro')}
          amount={confirm === 'file' ? ret.now.payable : ret.correction?.boxes.payable ?? 0}
          confirmText={confirm === 'file' ? t('vat.fileConfirm') : t('vat.fileCorrection')}
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            const r = confirm === 'file' ? await fileVatReturn(token, id) : await fileVatCorrection(token, id)
            setRet(r)
            setConfirm(null)
          }} />
      )}
    </div>
  )
}

function boxCells(box: VatBoxName) {
  return { turnover: !VAT_ONLY.includes(box), vat: !TURNOVER_ONLY.includes(box) }
}

// BoxesTable: payable off leaves out the total to pay (5g), for a return
// filed elsewhere, whose amounts were not paid from here.
function BoxesTable({ token, id, boxes, correction = false, payable = true, navigate }: {
  token: string
  id: string
  boxes: VatBoxes
  correction?: boolean
  payable?: boolean
  navigate: (to: string) => void
}) {
  const { t } = useTranslation('journal')
  const [open, setOpen] = useState<VatBoxName | null>(null)
  const [lines, setLines] = useState<VatBoxLine[] | null>(null)

  function toggle(box: VatBoxName) {
    if (open === box) {
      setOpen(null)
      return
    }
    setOpen(box)
    setLines(null)
    listBoxLines(token, id, box, correction).then(setLines).catch(() => setLines([]))
  }

  const total = (label: string, code: string, n: number, strong = false) => (
    <tr className={clsx('border-t border-line', strong && 'font-semibold text-ink')}>
      <td className="px-3 py-2 font-mono text-ink-3">{code}</td>
      <td className="px-3 py-2">{label}</td>
      <td />
      <td className="px-3 py-2 text-right tabular-nums"><Euros n={n} /></td>
    </tr>
  )
  return (
    <div className="rounded-xl border border-line bg-raised overflow-hidden">
      <table className="w-full text-xs">
        <thead className="border-b border-line bg-sunken">
          <tr>
            <th className={`${TH} w-14`}>{t('vat.box')}</th>
            <th className={TH}><span className="sr-only">{t('vat.boxLabel')}</span></th>
            <th className={`${TH} text-right`}>{t('vat.turnover')}</th>
            <th className={`${TH} text-right`}>{t('vat.vat')}</th>
          </tr>
        </thead>
        <tbody>
          {boxes.boxes.map(b => {
            const cells = boxCells(b.box)
            return (
              <Fragment key={b.box}>
                {b.box === '5b' && total(t('vat.box5a'), '5a', boxes.owed)}
                <tr className="border-b border-line/60">
                  <td className="px-3 py-1.5 font-mono text-ink-3">{b.box}</td>
                  <td className="px-3 py-1.5">
                    <button type="button" aria-expanded={open === b.box} onClick={() => toggle(b.box)} className="inline-flex items-center gap-1 text-left text-ink hover:underline">
                      {open === b.box ? <ChevronDown size={12} /> : <ChevronRight size={12} />} {t(`vat.boxes.${b.box}`)}
                    </button>
                  </td>
                  <td className="px-3 py-1.5 text-right tabular-nums">{cells.turnover ? <Euros n={b.turnover} /> : null}</td>
                  <td className="px-3 py-1.5 text-right tabular-nums">{cells.vat ? <Euros n={b.vat} /> : null}</td>
                </tr>
                {open === b.box && (
                  <tr className="bg-sunken">
                    <td colSpan={4} className="px-3 py-2">
                      {lines === null && <p className="text-2xs text-ink-4">{t('vat.loadingLines')}</p>}
                      {lines && lines.length === 0 && <p className="text-2xs text-ink-4">{t('vat.noLines')}</p>}
                      {lines && lines.length > 0 && <BoxLines lines={lines} navigate={navigate} />}
                    </td>
                  </tr>
                )}
              </Fragment>
            )
          })}
          {payable && total(t('vat.box5g'), '5g', boxes.payable, true)}
        </tbody>
      </table>
    </div>
  )
}

function BoxLines({ lines, navigate }: { lines: VatBoxLine[]; navigate: (to: string) => void }) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  return (
    <table className="w-full text-2xs">
      <tbody>
        {lines.map((l, i) => {
          const doc = l.source_type && l.source_id ? sourcePath(l.source_type as PostingSourceType, l.source_id) : null
          return (
            <tr key={`${l.entry_id}-${i}`}>
              <td className="py-1 pr-3 whitespace-nowrap text-ink-3">{formatDate(l.entry_date)}</td>
              <td className="py-1 pr-3">
                <button type="button" className="text-accent hover:underline" onClick={() => navigate(doc ?? `/bookkeeping/entries/${encodeURIComponent(l.entry_id)}`)}>
                  {l.description || t('vat.entry')}
                </button>
              </td>
              <td className="py-1 pr-3 text-ink-3"><span className="font-mono">{l.account_code}</span> {l.account_name}</td>
              <td className="py-1 pr-3 text-ink-3">{l.vat_code_name}</td>
              <td className="py-1 text-right tabular-nums"><Money minor={l.amount_minor} currency="EUR" /></td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

// IcpVatCheck shows whether a listed customer's VAT number was checked
// with VIES: the answer kept, or -- while checks are on -- that it wasn't.
function IcpVatCheck({ check, viesOn }: { check: IcpLine['vat_check']; viesOn: boolean }) {
  const { t } = useTranslation('lookups')
  const { formatDate } = useDateFormat()
  if (!check) {
    if (!viesOn) return null
    return <span className="ml-2 text-2xs text-warning">{t('icp.unchecked')}</span>
  }
  const when = t('icp.checkedOn', { date: formatDate(check.checked_at) })
  return check.valid
    ? <span className="ml-2 text-2xs text-success" title={when}>{t('icp.checked')}</span>
    : <span className="ml-2 text-2xs text-danger" title={when}>{t('icp.invalid')}</span>
}

function IcpSection({ token, id, icp, navigate }: { token: string; id: string; icp: IcpListing; navigate: (to: string) => void }) {
  const { t } = useTranslation('journal')
  const [error, setError] = useState('')
  const { vies } = useLookupAvailability()
  return (
    <section aria-labelledby="icp-heading" className="space-y-2">
      <div className="flex items-center gap-3">
        <h3 id="icp-heading" className="text-xs font-semibold text-ink mr-auto">{t('vat.icpTitle')}</h3>
        {icp.lines.length > 0 && (
          <button type="button" className={secondary} onClick={() => exportIcp(token, id).catch(e => setError(apiErrorText(e) ?? t('vat.exportFailed')))}>
            <Download size={13} /> CSV
          </button>
        )}
      </div>
      <p className="text-xs text-ink-4">{t('vat.icpIntro')}</p>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {icp.lines.length === 0 && icp.missing.length === 0 && <p className="text-xs text-ink-3">{t('vat.icpNone')}</p>}
      {icp.lines.length > 0 && (
        <div className="rounded-xl border border-line bg-raised overflow-hidden">
          <table className="w-full text-xs">
            <thead className="border-b border-line bg-sunken">
              <tr>
                <th className={TH}>{t('vat.country')}</th>
                <th className={TH}>{t('vat.vatNumber')}</th>
                <th className={`${TH} text-right`}>{t('vat.goods')}</th>
                <th className={`${TH} text-right`}>{t('vat.services')}</th>
              </tr>
            </thead>
            <tbody>
              {icp.lines.map(l => (
                <tr key={`${l.country}-${l.vat_number}`} className="border-b border-line/60 last:border-0">
                  <td className="px-3 py-1.5">{l.country}</td>
                  <td className="px-3 py-1.5">
                    <span className="font-mono">{l.vat_number}</span>
                    <IcpVatCheck check={l.vat_check} viesOn={vies} />
                  </td>
                  <td className="px-3 py-1.5 text-right tabular-nums"><Euros n={l.goods} /></td>
                  <td className="px-3 py-1.5 text-right tabular-nums"><Euros n={l.services} /></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {icp.missing.length > 0 && (
        <div role="alert" className="rounded-lg border border-warning/50 bg-warning/5 p-3 space-y-1">
          <p className="flex items-center gap-1.5 text-xs font-medium text-warning"><AlertTriangle size={13} /> {t('vat.icpMissing')}</p>
          <ul className="text-2xs space-y-0.5">
            {icp.missing.map(m => (
              <li key={m.entry_id}>
                <button type="button" className="text-accent hover:underline" onClick={() => navigate(`/bookkeeping/entries/${encodeURIComponent(m.entry_id)}`)}>
                  {m.description || t('vat.entry')}
                </button>{' '}
                <Money minor={m.amount_minor} currency="EUR" />
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

export function ConfirmDialog({ title, body, amount, confirmText, onClose, onConfirm }: {
  title: string
  body: string
  amount?: number
  confirmText: string
  onClose: () => void
  onConfirm: () => Promise<void>
}) {
  const { t } = useTranslation('journal')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  async function go() {
    setSaving(true)
    setError('')
    try {
      await onConfirm()
    } catch (e) {
      setError(apiErrorText(e) ?? t('vat.fileFailed'))
      setSaving(false)
    }
  }
  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving} label={title}>
      <div className={backdrop} onClick={onClose} />
      <div className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{title}</h3>
        <p className="text-xs text-ink-3">{body}</p>
        {amount !== undefined && <p className="text-xs text-ink">{t('vat.payable')}: <Euros n={amount} /></p>}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} className={secondary}>{t('periods.cancel')}</button>
          <button type="button" onClick={go} disabled={saving} className={primary}><Lock size={13} /> {confirmText}</button>
        </div>
      </div>
    </Dialog>
  )
}
