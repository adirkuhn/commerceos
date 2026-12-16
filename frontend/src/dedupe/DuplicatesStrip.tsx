import { useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import clsx from 'clsx'
import { Copy, Merge, SplitSquareHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { compareField, swapped } from './pairDiff'
import type { DuplicatePair, PairField } from './types'

const button = 'flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50'

// DuplicatesStrip shows, above a list, the records that look stored
// twice (from two sources, or typed in twice): "Possible duplicates (n)",
// opening to each pair side by side with what differs marked, and a
// Merge that keeps one and folds the other into it, after the shop
// confirms. Nothing shows while there are none. Read-only until the shop
// clicks Merge. The columns stay where they are: each says whether it is
// kept or merged away, and the shop picks the one to keep with "Keep this
// one" (the suggested one, on the left, at first). With notDuplicate, the
// shop can say a pair is two different records: both stay and the pair
// is not suggested again.
export function DuplicatesStrip<T extends { id: string }>({ load, merge, notDuplicate, fields, nameOf, linkTo, reasonLabel, weakLabel, preview, reload, onMerged, onNotDuplicate, title, intro }: {
  load: () => Promise<DuplicatePair<T>[]>
  merge: (keepId: string, dropId: string) => Promise<unknown>
  // notDuplicate keeps a pair apart (both records stay); without it there
  // is no Not a duplicate button.
  notDuplicate?: (keepId: string, dropId: string) => Promise<unknown>
  onNotDuplicate?: () => void
  fields: PairField<T>[]
  nameOf: (record: T) => string
  linkTo: (id: string) => string
  reasonLabel: (reason: string) => string
  // weakLabel says what a weak pair shares, to check before merging; the
  // default speaks of a name and postcode (customers, suppliers).
  weakLabel?: string
  // preview, when given, draws a small picture of each record above its
  // column (a document's first page, say).
  preview?: (record: T) => ReactNode
  // reload: bump to read the pairs again (after the list changed).
  reload?: number
  onMerged: () => void
  // title and intro, when given, replace "Possible duplicates" and its
  // line (a list of something other than records stored twice, such as
  // payments recorded twice); the count follows the title.
  title?: string
  intro?: string
}) {
  const { t } = useTranslation('dedupe')
  const { confirm, confirmDialog } = useConfirm()
  const [pairs, setPairs] = useState<DuplicatePair<T>[]>([])
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [turned, setTurned] = useState<Record<string, boolean>>({})
  const [reads, setReads] = useState(0)

  useEffect(() => {
    let live = true
    load()
      .then(p => { if (live) { setPairs(p); setError('') } })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('failed')) })
    return () => { live = false }
  }, [load, reload, reads, t])

  if (pairs.length === 0 && !error) return null

  // A record's name in the confirm; two of one name are told apart by
  // their column.
  function named(p: DuplicatePair<T>, r: T, left: boolean) {
    const name = nameOf(r)
    return nameOf(p.keep) === nameOf(p.drop) ? `${name} (${t(left ? 'left' : 'right')})` : name
  }

  async function doNotDuplicate(p: DuplicatePair<T>) {
    if (!notDuplicate) return
    setBusy(true)
    setError('')
    try {
      await notDuplicate(p.keep.id, p.drop.id)
      setReads(n => n + 1)
      onNotDuplicate?.()
    } catch (e) {
      setError(apiErrorText(e) ?? t('failed'))
    } finally {
      setBusy(false)
    }
  }

  async function doMerge(p: DuplicatePair<T>, keptLeft: boolean) {
    if (!(await confirm({
      title: t('confirmTitle'),
      message: t('confirmText', { keep: named(p, p.keep, keptLeft), drop: named(p, p.drop, !keptLeft) }),
      confirmLabel: t('merge'), destructive: true,
    }))) return
    setBusy(true)
    setError('')
    try {
      await merge(p.keep.id, p.drop.id)
      setReads(n => n + 1)
      onMerged()
    } catch (e) {
      setError(apiErrorText(e) ?? t('failed'))
    } finally {
      setBusy(false)
    }
  }

  const pairKey = (p: DuplicatePair<T>) => [p.keep.id, p.drop.id].sort().join(':')

  return (
    <section className="border-b border-line bg-warning/5 px-5 py-2 text-xs shrink-0" aria-label={title ?? t('title')}>
      {confirmDialog}
      <div className="flex flex-wrap items-center gap-2">
        <Copy size={13} className="text-warning" />
        <span className="font-medium text-ink">{title ? `${title} (${pairs.length})` : t('titleCount', { count: pairs.length })}</span>
        <span className="text-ink-4">{intro ?? t('intro')}</span>
        {pairs.length > 0 && (
          <button type="button" onClick={() => setOpen(o => !o)} aria-expanded={open} className="ml-auto text-accent hover:underline">
            {open ? t('hide') : t('show')}
          </button>
        )}
      </div>
      {error && <p role="alert" className="mt-1 text-danger">{error}</p>}
      {open && (
        <ul className="mt-2 space-y-2 max-h-[50vh] overflow-auto">
          {pairs.map(original => {
            const k = pairKey(original)
            const p = turned[k] ? swapped(original) : original
            return (
              <li key={k} className="rounded-md border border-line bg-raised p-2" data-testid="duplicate-pair">
                <div className="mb-1.5 flex flex-wrap items-center gap-1">
                  {p.reasons.map(r => (
                    <span key={r} className={clsx('rounded-sm px-1.5 py-0.5 text-2xs font-semibold',
                      original.strong ? 'bg-warning/15 text-warning' : 'bg-fill text-ink-4')}>
                      {reasonLabel(r)}
                    </span>
                  ))}
                  {!original.strong && <span className="text-2xs text-ink-4">{weakLabel ?? t('weak')}</span>}
                </div>
                <PairTable pair={p} left={original.keep} fields={fields} nameOf={nameOf} linkTo={linkTo} preview={preview}
                  group={k} busy={busy} onKeep={id => setTurned(s => ({ ...s, [k]: id !== original.keep.id }))} />
                <div className="mt-1.5 flex justify-end gap-2">
                  {notDuplicate && (
                    <button type="button" className={button} disabled={busy} title={t('notDuplicateTitle')}
                      onClick={() => { void doNotDuplicate(original) }}>
                      <SplitSquareHorizontal size={12} /> {t('notDuplicate')}
                    </button>
                  )}
                  <button type="button" className={button} disabled={busy} onClick={() => { void doMerge(p, !turned[k]) }}>
                    <Merge size={12} /> {t('merge')}
                  </button>
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

// PairTable shows a pair in two fixed columns, left first: each column
// says whether its record is kept or merged away, with a radio to keep it.
function PairTable<T extends { id: string }>({ pair, left, fields, nameOf, linkTo, preview, group, busy, onKeep }: {
  pair: DuplicatePair<T>
  left: T
  fields: PairField<T>[]
  nameOf: (record: T) => string
  linkTo: (id: string) => string
  preview?: (record: T) => ReactNode
  group: string
  busy: boolean
  onKeep: (id: string) => void
}) {
  const { t } = useTranslation('dedupe')
  const columns = left.id === pair.keep.id ? [pair.keep, pair.drop] : [pair.drop, pair.keep]
  const kept = (r: T) => r.id === pair.keep.id
  return (
    <table className="w-full table-fixed text-xs">
      <thead>
        <tr className="text-left align-top">
          <th className="w-28" />
          {columns.map(r => (
            <th key={r.id} className={clsx('px-2 py-1 font-medium', kept(r) ? 'bg-success/5' : '')}>
              <span className={clsx('caps-label', kept(r) ? 'text-success' : 'text-ink-4')}>{kept(r) ? t('keep') : t('drop')}</span>
              {' '}<Link to={linkTo(r.id)} className="text-ink hover:underline">{nameOf(r)}</Link>
              <label className="mt-0.5 flex items-center gap-1 font-normal text-ink-3">
                <input type="radio" name={`keep-${group}`} checked={kept(r)} disabled={busy} onChange={() => onKeep(r.id)} />
                {t('keepThis')}
              </label>
              {!kept(r) && <span className="block text-2xs font-normal text-ink-4">{t('dropNote')}</span>}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {preview && (
          <tr>
            <td />
            {columns.map(r => <td key={r.id} className="px-2 py-1">{preview(r)}</td>)}
          </tr>
        )}
        {fields.map(f => {
          const state = compareField(f, pair.keep, pair.drop)
          if (state === 'empty') return null
          return (
            <tr key={f.key} data-state={state} className={clsx(state === 'differs' && 'bg-warning/10')}>
              <td className="px-2 py-0.5 text-2xs text-ink-4">{f.label}</td>
              {columns.map(r => kept(r) ? (
                <td key={r.id} className="truncate px-2 py-0.5 text-ink-2">
                  {f.value(r) || (state === 'dropOnly'
                    ? <span className="text-2xs italic text-ink-4">{t('filledFromOther')}</span> : '—')}
                </td>
              ) : (
                <td key={r.id} className={clsx('truncate px-2 py-0.5', state === 'differs' ? 'text-ink-2 line-through decoration-ink-4/50' : 'text-ink-3')}>
                  {f.value(r) || '—'}
                </td>
              ))}
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}
