import { codedRequest } from '../settings/codedRequest'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'
import type {
  AccountLinesPage, BooksStartPreview, ClosingPreview, EntryFilter, EntryInput, EntryPage, FinancialYear, JournalEntry, LedgerRoleStatus, OpeningLineInput, Period, PeriodLock,
  Periods, TrialBalance, VATFrequency,
} from './types'

const api = () => appEnv().VITE_API_BASE_URL
const entry = (id: string) => `${api()}/journal-entries/${encodeURIComponent(id)}`

function query(params: object): string {
  const out = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '' && v !== null) out.set(k, String(v))
  const s = out.toString()
  return s ? `?${s}` : ''
}

// A list envelope keeps its meta next to the data.
async function page<T>(url: string, token: string): Promise<T> {
  const res = await fetch(url, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta } as T
}

/** A page of the journal, newest first. */
export function listEntries(token: string, filter: EntryFilter): Promise<EntryPage> {
  return page<EntryPage>(`${api()}/journal-entries${query(filter)}`, token)
}

export function getEntry(token: string, id: string): Promise<JournalEntry> {
  return codedRequest<JournalEntry>('GET', entry(id), token)
}

/** Posts an entry typed in by hand. 422 UNBALANCED_ENTRY and friends. */
export function createEntry(token: string, input: EntryInput): Promise<JournalEntry> {
  return codedRequest<JournalEntry>('POST', `${api()}/journal-entries`, token, input)
}

/** Cancels an entry typed in by hand; returns the reversal. */
export function reverseEntry(token: string, id: string, entryDate: string): Promise<JournalEntry> {
  return codedRequest<JournalEntry>('POST', `${entry(id)}/reverse`, token, { entry_date: entryDate })
}

export function getOpening(token: string): Promise<JournalEntry | null> {
  return codedRequest<JournalEntry | null>('GET', `${api()}/opening-balance`, token)
}

/** Replaces the opening balance; no lines clears it (null back). */
export function setOpening(token: string, entryDate: string, lines: OpeningLineInput[]): Promise<JournalEntry | null> {
  return codedRequest<JournalEntry | null>('PUT', `${api()}/opening-balance`, token, { entry_date: entryDate, lines })
}

export function accountLines(token: string, accountId: string, period: Partial<Period> & { page?: number; per_page?: number }): Promise<AccountLinesPage> {
  return page<AccountLinesPage>(`${api()}/ledger-accounts/${encodeURIComponent(accountId)}/lines${query(period)}`, token)
}

export function trialBalance(token: string, period: Partial<Period>): Promise<TrialBalance> {
  return codedRequest<TrialBalance>('GET', `${api()}/trial-balance${query(period)}`, token)
}

/** The financial years and VAT periods, laid out through today, and the lock. */
export function getPeriods(token: string): Promise<Periods> {
  return codedRequest<Periods>('GET', `${api()}/periods`, token)
}

export function getPeriodLock(token: string): Promise<PeriodLock> {
  return codedRequest<PeriodLock>('GET', `${api()}/period-lock`, token)
}

export function setVATFrequency(token: string, frequency: VATFrequency): Promise<Periods> {
  return codedRequest<Periods>('PUT', `${api()}/vat-frequency`, token, { frequency })
}

/** Lays the open financial years out again from month (1 to 12). */
export function setFiscalYearStart(token: string, month: number): Promise<Periods> {
  return codedRequest<Periods>('PUT', `${api()}/fiscal-year-start`, token, { month })
}

/** What starting the books on from (null: no start date) would remove; changes nothing. */
export function previewBooksStart(token: string, from: string | null): Promise<BooksStartPreview> {
  return codedRequest<BooksStartPreview>('GET', `${api()}/books-start/preview${query({ from })}`, token)
}

/** Owner only: removes the entries of older documents for good, or books them again when moved back. */
export function setBooksStart(token: string, from: string | null): Promise<Periods> {
  return codedRequest<Periods>('PUT', `${api()}/books-start`, token, { from })
}

/** Every use the books rely on and the account that has it; empty before the chart is set up. */
export function listLedgerRoles(token: string): Promise<LedgerRoleStatus[]> {
  return codedRequest<LedgerRoleStatus[]>('GET', `${api()}/ledger-roles`, token)
}

export function assignLedgerRole(token: string, role: string, accountId: string): Promise<LedgerRoleStatus> {
  return codedRequest<LedgerRoleStatus>('PUT', `${api()}/ledger-roles/${encodeURIComponent(role)}`, token, { account_id: accountId })
}

const year = (id: string) => `${api()}/financial-years/${encodeURIComponent(id)}`

export function closingPreview(token: string, id: string): Promise<ClosingPreview> {
  return codedRequest<ClosingPreview>('GET', `${year(id)}/closing-preview`, token)
}

/** Posts the closing entry and locks the year. */
export function closeYear(token: string, id: string): Promise<FinancialYear> {
  return codedRequest<FinancialYear>('POST', `${year(id)}/close`, token)
}

/** Owner only: reverses the closing entry and unlocks the year. */
export function reopenYear(token: string, id: string): Promise<FinancialYear> {
  return codedRequest<FinancialYear>('POST', `${year(id)}/reopen`, token)
}
