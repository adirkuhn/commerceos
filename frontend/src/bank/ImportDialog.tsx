import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../components/common/Dialog'
import { apiErrorText } from '../api/apiErrorText'
import { importPayouts, importStatement, previewStatement, saveMapping } from './api'
import {
  COLUMN_ROLES, DATE_FORMATS, DELIMITERS, PAYOUT_COLUMN_ROLES,
  type BankAccount, type BankImport, type ColumnRole, type CsvMapping, type DateFormat, type Delimiter, type ImportPreview,
  type PayoutImportResult,
} from './types'
import { backdrop, input, label, overlay, panel, primary, secondary } from './ui'

type Roles = Record<number, ColumnRole>

// mappingOf turns the role picked per column into the account's mapping;
// null while it lacks a date or an amount (or debit and credit). A payout
// report's mapping (payouts) needs a date, an amount and the payout.
export function mappingOf(roles: Roles, delimiter: Delimiter, decimalComma: boolean, dateFormat: DateFormat, skipRows: number,
  payouts = false): CsvMapping | null {
  const col = (role: ColumnRole): number | null => {
    const hit = Object.entries(roles).find(([, r]) => r === role)
    return hit ? Number(hit[0]) : null
  }
  const date = col('date')
  const amount = col('amount')
  const debit = col('debit')
  const credit = col('credit')
  const payout = col('payout')
  if (payouts && (date === null || amount === null || payout === null)) return null
  if (date === null || (amount === null) === (debit === null || credit === null)) return null
  if (amount !== null && (debit !== null || credit !== null)) return null
  return {
    delimiter, decimal_comma: decimalComma, date_format: dateFormat, skip_rows: skipRows, date_column: date,
    amount_column: amount, debit_column: debit, credit_column: credit, counterparty_column: col('counterparty'),
    iban_column: col('iban'), description_column: col('description'), reference_column: col('reference'),
    payout_column: payout, fee_column: col('fee'), type_column: payouts ? col('type') : null,
  }
}

// Reads a statement file into an account. Known formats go straight in;
// any other CSV is mapped once per account, then read the same way after.
// With payouts it reads a payment provider's payout report into the
// provider account accountId instead: Stripe's as it is, another
// provider's CSV with the columns mapped (the payout and fee among them).
export function ImportDialog({ token, accounts, accountId: fixedAccount, payouts = false, onImported, onClose }: {
  token: string
  accounts: BankAccount[]
  accountId?: string
  payouts?: boolean
  onImported: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('bank')
  const [file, setFile] = useState<File | null>(null)
  const [accountId, setAccountId] = useState(fixedAccount ?? '')
  const [preview, setPreview] = useState<ImportPreview | null>(null)
  const [busy, setBusy] = useState<'' | 'reading' | 'importing'>('')
  const [error, setError] = useState('')
  const [results, setResults] = useState<BankImport[] | null>(null)
  const [payoutResult, setPayoutResult] = useState<PayoutImportResult | null>(null)
  const [remap, setRemap] = useState(false)
  const [roles, setRoles] = useState<Roles>({})
  const [delimiter, setDelimiter] = useState<Delimiter>('comma')
  const [decimalComma, setDecimalComma] = useState(false)
  const [dateFormat, setDateFormat] = useState<DateFormat>('dd-mm-yyyy')
  const [skipRows, setSkipRows] = useState(1)

  useEffect(() => {
    if (!file) return
    let live = true
    setBusy('reading')
    setError('')
    previewStatement(token, file, accountId)
      .then(p => {
        if (!live) return
        setPreview(p)
        if (p.delimiter) setDelimiter(p.delimiter)
        setRemap(false)
      })
      .catch(e => { if (live) { setPreview(null); setError(apiErrorText(e) ?? t('import.failed')) } })
      .finally(() => { if (live) setBusy('') })
    return () => { live = false }
  }, [token, file, accountId, t])

  const csv = preview?.format === 'csv'
  const mapping = mappingOf(roles, delimiter, decimalComma, dateFormat, skipRows, payouts)
  const roleChoices = payouts ? PAYOUT_COLUMN_ROLES : COLUMN_ROLES
  const mapping_needed = csv && (!preview?.mapped || remap)
  const columns = Math.max(0, ...(preview?.rows ?? []).map(r => r.length))
  const nameOf = (id: string) => accounts.find(a => a.id === id)?.name ?? ''
  const canImport = !!file && !!preview && busy === '' && (!csv || (!!accountId && (!mapping_needed || mapping !== null)))

  async function run() {
    if (!file || !canImport) return
    setBusy('importing')
    setError('')
    try {
      const newMapping = mapping_needed && mapping ? mapping : undefined
      if (payouts) {
        if (newMapping) await saveMapping(token, accountId, newMapping)
        setPayoutResult(await importPayouts(token, file, accountId))
      } else {
        // The mapping goes with the import and is saved with it (#231).
        setResults(await importStatement(token, file, accountId, newMapping))
      }
      onImported()
    } catch (e) {
      setError(apiErrorText(e) ?? t('import.failed'))
    } finally {
      setBusy('')
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={busy === ''}>
      <div className={backdrop} onClick={busy === '' ? onClose : undefined} />
      <div className={`${panel} max-w-3xl space-y-4`}>
        <h3 className="text-sm font-semibold text-ink">{payouts ? t('payouts.importTitle') : t('import.title')}</h3>
        {payoutResult ? (
          <div className="space-y-3">
            <PayoutImportSummary result={payoutResult} />
            <div className="flex justify-end"><button type="button" onClick={onClose} className={primary}>{t('import.close')}</button></div>
          </div>
        ) : results ? (
          <div className="space-y-3">
            <ul className="text-xs text-ink-2 space-y-1" aria-live="polite">
              {results.map(r => <li key={r.id}>{r.adopted > 0
                ? t('import.resultAdopted', { account: nameOf(r.account_id), added: r.added, skipped: r.skipped, adopted: r.adopted })
                : t('import.result', { account: nameOf(r.account_id), added: r.added, skipped: r.skipped })}</li>)}
            </ul>
            <div className="flex justify-end"><button type="button" onClick={onClose} className={primary}>{t('import.close')}</button></div>
          </div>
        ) : (
          <>
            <p className="text-xs text-ink-3">{payouts ? t('payouts.importIntro') : t('import.intro')}</p>
            <div className="grid sm:grid-cols-2 gap-3">
              <div>
                <label htmlFor="import-file" className={label}>{t('import.file')}</label>
                <input id="import-file" type="file" accept={payouts ? '.csv,text/csv' : '.xml,.sta,.mt940,.940,.txt,.csv,text/csv,text/plain,application/xml,text/xml'}
                  onChange={e => setFile(e.target.files?.[0] ?? null)} className="text-xs text-ink-2" />
              </div>
              <div>
                <label htmlFor="import-account" className={label}>{t('import.account')}</label>
                <select id="import-account" value={accountId} disabled={!!fixedAccount} onChange={e => setAccountId(e.target.value)} className={input}>
                  <option value="">{t('import.accountAuto')}</option>
                  {accounts.filter(a => a.active || a.id === accountId).map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
                </select>
              </div>
            </div>
            {busy === 'reading' && <p className="text-xs text-ink-3">{t('import.reading')}</p>}
            {preview && <p className="text-xs text-ink-2">{t('import.detected', { format: t(`format.${preview.format}`) })}</p>}
            {csv && !accountId && <p className="text-xs text-warning">{t('import.chooseAccount')}</p>}
            {csv && accountId && preview?.mapped && !remap && (
              <p className="text-xs text-ink-3 flex items-center gap-2">
                {t('import.mapped')}
                <button type="button" onClick={() => setRemap(true)} className="text-accent hover:underline">{t('import.remap')}</button>
              </p>
            )}
            {csv && accountId && mapping_needed && preview && (
              <section className="space-y-3 rounded-lg border border-line p-3" aria-label={t('import.mapTitle')}>
                <div>
                  <h4 className="text-xs font-semibold text-ink">{t('import.mapTitle')}</h4>
                  <p className="text-2xs text-ink-4">{t('import.mapIntro')}</p>
                </div>
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                  <div>
                    <label htmlFor="map-delimiter" className={label}>{t('import.delimiter')}</label>
                    <select id="map-delimiter" value={delimiter} onChange={e => setDelimiter(e.target.value as Delimiter)} className={input}>
                      {DELIMITERS.map(d => <option key={d} value={d}>{t(`import.delimiterName.${d}`)}</option>)}
                    </select>
                  </div>
                  <div>
                    <label htmlFor="map-date" className={label}>{t('import.dateFormat')}</label>
                    <select id="map-date" value={dateFormat} onChange={e => setDateFormat(e.target.value as DateFormat)} className={input}>
                      {DATE_FORMATS.map(f => <option key={f} value={f}>{f}</option>)}
                    </select>
                  </div>
                  <div>
                    <label htmlFor="map-skip" className={label}>{t('import.skipRows')}</label>
                    <input id="map-skip" type="number" min={0} max={20} value={skipRows} onChange={e => setSkipRows(Math.max(0, Math.min(20, Number(e.target.value) || 0)))} className={input} />
                  </div>
                  <label className="flex items-end gap-2 text-xs text-ink-2 pb-1.5">
                    <input type="checkbox" checked={decimalComma} onChange={e => setDecimalComma(e.target.checked)} /> {t('import.decimalComma')}
                  </label>
                </div>
                <div className="overflow-auto">
                  <table className="text-2xs border-collapse">
                    <thead>
                      <tr>
                        {Array.from({ length: columns }, (_, i) => (
                          <th key={i} className="p-1 text-left align-bottom">
                            <select aria-label={t('import.column', { n: i + 1 })} value={roles[i] ?? 'none'}
                              onChange={e => setRoles(prev => {
                                const next = { ...prev }
                                const role = e.target.value as ColumnRole | 'none'
                                for (const [k, r] of Object.entries(next)) if (r === role) delete next[Number(k)]
                                if (role === 'none') delete next[i]
                                else next[i] = role
                                return next
                              })}
                              className="rounded border border-line bg-raised px-1 py-0.5 text-2xs">
                              <option value="none">{t('import.role.none')}</option>
                              {roleChoices.map(r => <option key={r} value={r}>{t(`import.role.${r}`)}</option>)}
                            </select>
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {preview.rows.map((row, r) => (
                        <tr key={r} className={r < skipRows ? 'text-ink-4 line-through' : 'text-ink-2'}>
                          {Array.from({ length: columns }, (_, c) => <td key={c} className="border-t border-line p-1 whitespace-nowrap max-w-48 truncate">{row[c] ?? ''}</td>)}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            )}
            {error && <p role="alert" className="text-xs text-danger">{error}</p>}
            <div className="flex justify-end gap-2">
              <button type="button" onClick={onClose} disabled={busy !== ''} className={secondary}>{t('form.cancel')}</button>
              <button type="button" onClick={() => { void run() }} disabled={!canImport} className={primary}>
                {busy === 'importing' ? t('import.importing') : mapping_needed ? t('import.saveAndImport') : t('import.import')}
              </button>
            </div>
          </>
        )}
      </div>
    </Dialog>
  )
}

// What reading a payout report did: the payouts added and already known,
// and what booking them did.
function PayoutImportSummary({ result }: { result: PayoutImportResult }) {
  const { t } = useTranslation('bank')
  const b = result.booking
  return (
    <ul className="text-xs text-ink-2 space-y-1" aria-live="polite">
      <li>{t('payouts.result', { added: result.added, known: result.known })}</li>
      {b && <li>{t('payouts.booked', { fees: b.fees_booked, matched: b.rows_matched + b.rows_adopted, linked: b.lines_linked })}</li>}
      {b && b.unlinked > 0 && <li className="text-warning">{t('payouts.unlinkedCount', { count: b.unlinked })}</li>}
      {b && b.rows_added > 0 && <li>{t('payouts.rowsAdded', { count: b.rows_added })}</li>}
      {b && b.locked.length > 0 && <li className="text-warning">{t('payouts.locked', { payouts: b.locked.join(', ') })}</li>}
      {result.skipped.some(s => s.reason !== 'incomplete') && (
        <li className="text-warning">
          {t('payouts.skippedCurrency', { payouts: result.skipped.filter(s => s.reason !== 'incomplete').map(s => `${s.external_id} (${s.currency})`).join(', ') })}
        </li>
      )}
      {result.skipped.some(s => s.reason === 'incomplete') && (
        <li className="text-warning">
          {t('payouts.skippedIncomplete', { payouts: result.skipped.filter(s => s.reason === 'incomplete').map(s => s.external_id).join(', ') })}
        </li>
      )}
    </ul>
  )
}
